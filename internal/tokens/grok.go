package tokens

import (
	"context"
	"encoding/json"
	"io/fs"
	"sync"
	"time"
)

// grok reads ~/.grok/agent-host/sessions/<session>/usage.json: one document per session with
// the counters of each finished turn (per turn, not running totals). Input includes the cached
// tokens. The file is small and rewritten, so it is read whole whenever it changes.
type grok struct {
	root string
	mu   sync.Mutex
	st   map[string]*fileState
}

// NewGrok reads the Grok CLI session usage files under root.
func NewGrok(root string) Source { return &grok{root: root, st: map[string]*fileState{}} }

func (g *grok) ID() string { return "grok" }

func (g *grok) Reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.st = map[string]*fileState{}
}

type grokDoc struct {
	SessionID string `json:"sessionId"`
	Session   struct {
		Model string `json:"primaryModelId"`
	} `json:"session"`
	Turns []struct {
		TurnID  string `json:"turnId"`
		EndedAt string `json:"endedAt"`
		Model   string `json:"primaryModelId"`
		In      int64  `json:"inputTokens"`
		CR      int64  `json:"cachedReadTokens"`
		CW      int64  `json:"cacheCreationTokens"`
		Out     int64  `json:"outputTokens"`
	} `json:"turns"`
}

const grokMaxFile = 16 << 20

func (g *grok) Scan(ctx context.Context, since time.Time) ([]Event, ScanInfo, error) {
	started := time.Now()
	g.mu.Lock()
	defer g.mu.Unlock()
	info := ScanInfo{Root: g.root}
	paths, found := listFiles(g.root, 2, func(rel string, d fs.DirEntry) bool { return d.Name() == "usage.json" })
	info.Found = found
	if !found {
		return nil, info, nil
	}
	for _, st := range g.st {
		st.seen = false
	}
	for _, p := range paths {
		if isCancelled(ctx) {
			break
		}
		fi, err := statRegular(p)
		if err != nil || (!since.IsZero() && fi.ModTime().Before(since.Add(-recent))) {
			continue
		}
		info.Files++
		st := g.st[p]
		if st == nil {
			st = &fileState{x: []Event(nil)}
			g.st[p] = st
		}
		st.seen = true
		if fi.Size() == st.size && fi.ModTime().Equal(st.mod) {
			continue
		}
		b, err := readSmall(p, grokMaxFile)
		if err != nil {
			info.Errors = append(info.Errors, baseName(p)+": "+shortErr(err))
			continue
		}
		var doc grokDoc
		if json.Unmarshal(b, &doc) != nil {
			info.Skipped++
			continue // possibly mid-write: try again when it changes
		}
		var evs []Event
		for _, t := range doc.Turns {
			end, ok := parseTime(t.EndedAt)
			if t.EndedAt == "" || t.TurnID == "" {
				continue // still running
			}
			if !ok {
				info.Skipped++
				continue
			}
			name := t.Model
			if name == "" {
				name = doc.Session.Model
			}
			model, okm := cleanModel(name)
			if !okm {
				info.Skipped++
			}
			info.Lines++
			evs = append(evs, Event{Time: end, Model: model, Key: doc.SessionID + ":" + t.TurnID,
				C: Counts{In: max(0, t.In-t.CR-t.CW), CR: t.CR, CW: t.CW, Out: t.Out, N: 1}})
		}
		st.x, st.size, st.mod = evs, fi.Size(), fi.ModTime()
	}
	var ev []Event
	for p, st := range g.st {
		if !st.seen {
			delete(g.st, p)
			continue
		}
		for _, e := range st.x.([]Event) {
			if since.IsZero() || !e.Time.Before(since) {
				ev = append(ev, e)
			}
		}
	}
	sortEvents(ev)
	finishInfo(&info, ev, started)
	return ev, info, ctx.Err()
}
