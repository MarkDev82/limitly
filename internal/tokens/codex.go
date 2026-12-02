package tokens

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"strings"
	"sync"
	"time"
)

// codex reads ~/.codex/sessions/**/rollout-*.jsonl. A rollout logs a running total of tokens
// for the session on every token_count event (some repeated), so the tokens of a request are
// the DIFFERENCE between consecutive totals. Compressed rollouts (.zst) are not read.
type codex struct {
	root string
	mu   sync.Mutex
	st   map[string]*fileState
}

// NewCodex reads the Codex session logs under root.
func NewCodex(root string) Source { return &codex{root: root, st: map[string]*fileState{}} }

func (c *codex) ID() string { return "codex" }

func (c *codex) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.st = map[string]*fileState{}
}

type codexTotals struct {
	In, Cached, CW, Out int64
}

// codexFile is what is remembered between scans of one rollout.
type codexFile struct {
	model  string
	last   codexTotals
	events []Event
	n      int
}

type codexLine struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Payload   struct {
		Type  string `json:"type"`
		Model string `json:"model"`
		Info  *struct {
			Total struct {
				In     int64 `json:"input_tokens"`
				Cached int64 `json:"cached_input_tokens"`
				CW     int64 `json:"cache_write_input_tokens"`
				Out    int64 `json:"output_tokens"`
			} `json:"total_token_usage"`
		} `json:"info"`
	} `json:"payload"`
}

var (
	codexTokenKey = []byte(`"token_count"`)
	codexCtxKey   = []byte(`"turn_context"`)
)

func (c *codex) Scan(ctx context.Context, since time.Time) ([]Event, ScanInfo, error) {
	started := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	info := ScanInfo{Root: c.root}
	paths, found := listFiles(c.root, 6, func(rel string, d fs.DirEntry) bool {
		return strings.HasPrefix(d.Name(), "rollout-") && strings.HasSuffix(d.Name(), ".jsonl")
	})
	info.Found = found
	if !found {
		return nil, info, nil
	}
	tail(ctx, paths, since, c.st, &info, func() any { return &codexFile{model: "other"} }, func(p string, st *fileState, b []byte) {
		f := st.x.(*codexFile)
		isCtx, isTok := bytes.Contains(b, codexCtxKey), bytes.Contains(b, codexTokenKey)
		if !isCtx && !isTok {
			return
		}
		var l codexLine
		if json.Unmarshal(b, &l) != nil {
			info.Skipped++
			return
		}
		switch {
		case l.Type == "turn_context" && l.Payload.Model != "":
			m, ok := cleanModel(l.Payload.Model)
			if !ok {
				info.Skipped++
			}
			f.model = m
		case l.Type == "event_msg" && l.Payload.Type == "token_count" && l.Payload.Info != nil:
			t, ok := parseTime(l.Timestamp)
			if !ok {
				info.Skipped++
				return
			}
			cur := codexTotals{l.Payload.Info.Total.In, l.Payload.Info.Total.Cached, l.Payload.Info.Total.CW, l.Payload.Info.Total.Out}
			d := cur
			if cur.In >= f.last.In && cur.Cached >= f.last.Cached && cur.CW >= f.last.CW && cur.Out >= f.last.Out {
				d = codexTotals{cur.In - f.last.In, cur.Cached - f.last.Cached, cur.CW - f.last.CW, cur.Out - f.last.Out}
			} // else the counter restarted: the new value is all new
			f.last = cur
			if d == (codexTotals{}) {
				return // a repeated event
			}
			f.n++
			if !since.IsZero() && t.Before(since) {
				return
			}
			f.events = append(f.events, Event{Time: t, Model: f.model, Key: baseName(p) + "#" + itoa(f.n),
				C: Counts{In: max(0, d.In-d.Cached), CR: d.Cached, CW: d.CW, Out: d.Out, N: 1}})
		}
	})
	var ev []Event
	for _, st := range c.st {
		f := st.x.(*codexFile)
		kept := f.events[:0]
		for _, e := range f.events {
			if since.IsZero() || !e.Time.Before(since) {
				kept = append(kept, e)
			}
		}
		f.events = kept
		ev = append(ev, kept...)
	}
	sortEvents(ev)
	finishInfo(&info, ev, started)
	return ev, info, ctx.Err()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
