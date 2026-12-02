package tokens

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// agy reads the Antigravity CLI transcripts: brain/<conversation>/.system_generated/logs/
// transcript_full.jsonl. (transcript.jsonl is a subset and chunks/ arrives late: ignored.)
type agy struct {
	root string
	mu   sync.Mutex
	st   map[string]*fileState
	recs merger
}

// NewAgy reads the Antigravity transcripts under root.
func NewAgy(root string) Source { return &agy{root: root, st: map[string]*fileState{}, recs: merger{}} }

func (a *agy) ID() string { return "agy" }

func (a *agy) Reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.st, a.recs = map[string]*fileState{}, merger{}
}

var agyKey = []byte(`"input_tokens"`)

type agyLine struct {
	Step    *int            `json:"step_index"`
	Created json.RawMessage `json:"created_at"`
	Model   string          `json:"model"`
	In      int64           `json:"input_tokens"`
	CR      int64           `json:"cache_read_tokens"`
	Out     int64           `json:"output_tokens"`
}

// agyTime understands an RFC 3339 string or a number of milliseconds since 1970.
func agyTime(raw json.RawMessage) (time.Time, bool) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return time.Time{}, false
	}
	if strings.HasPrefix(s, `"`) {
		var str string
		if json.Unmarshal(raw, &str) != nil {
			return time.Time{}, false
		}
		return parseTime(str)
	}
	if ms, err := strconv.ParseInt(s, 10, 64); err == nil && ms > 1e11 {
		return time.UnixMilli(ms).UTC(), true
	}
	return time.Time{}, false
}

func (a *agy) Scan(ctx context.Context, since time.Time) ([]Event, ScanInfo, error) {
	started := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	info := ScanInfo{Root: a.root}
	paths, found := listFiles(a.root, 5, func(rel string, d fs.DirEntry) bool { return d.Name() == "transcript_full.jsonl" })
	info.Found = found
	if !found {
		return nil, info, nil
	}
	tail(ctx, paths, since, a.st, &info, nil, func(p string, _ *fileState, b []byte) {
		if !bytes.Contains(b, agyKey) {
			return
		}
		var l agyLine
		if json.Unmarshal(b, &l) != nil || l.Step == nil {
			info.Skipped++
			return
		}
		if l.In == 0 && l.Out == 0 {
			return
		}
		t, ok := agyTime(l.Created)
		if !ok {
			info.Skipped++
			return
		}
		if !since.IsZero() && t.Before(since) {
			return
		}
		model, okm := cleanModel(l.Model)
		if !okm {
			info.Skipped++
		}
		conv := filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(p)))) // brain/<conv>/.system_generated/logs/file
		a.recs.add(conv+":"+strconv.Itoa(*l.Step), t, model, Counts{In: l.In, Out: l.Out, CR: l.CR, N: 1})
	})
	a.recs.prune(since)
	ev := a.recs.events(since)
	finishInfo(&info, ev, started)
	return ev, info, ctx.Err()
}
