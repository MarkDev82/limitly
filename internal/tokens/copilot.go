package tokens

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"sync"
	"time"
)

// copilot reads ~/.copilot/session-state/<session>/events.jsonl. Its input counter INCLUDES the
// cached tokens, so fresh input is input - cache reads - cache writes.
type copilot struct {
	root string
	mu   sync.Mutex
	st   map[string]*fileState
	recs merger
}

// NewCopilot reads the Copilot CLI session logs under root.
func NewCopilot(root string) Source {
	return &copilot{root: root, st: map[string]*fileState{}, recs: merger{}}
}

func (c *copilot) ID() string { return "copilot" }

func (c *copilot) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.st, c.recs = map[string]*fileState{}, merger{}
}

var copilotKey = []byte(`"session.usage_record"`)

type copilotLine struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Data      struct {
		Usage struct {
			In         int64  `json:"inputTokens"`
			Out        int64  `json:"outputTokens"`
			CR         int64  `json:"cacheReadTokens"`
			CW         int64  `json:"cacheWriteTokens"`
			Model      string `json:"model"`
			Accounting struct {
				UsageID string `json:"usageId"`
			} `json:"accounting"`
		} `json:"usage"`
	} `json:"data"`
}

func (c *copilot) Scan(ctx context.Context, since time.Time) ([]Event, ScanInfo, error) {
	started := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	info := ScanInfo{Root: c.root}
	paths, found := listFiles(c.root, 2, func(rel string, d fs.DirEntry) bool { return d.Name() == "events.jsonl" })
	info.Found = found
	if !found {
		return nil, info, nil
	}
	tail(ctx, paths, since, c.st, &info, nil, func(_ string, _ *fileState, b []byte) {
		if !bytes.Contains(b, copilotKey) {
			return
		}
		var l copilotLine
		if json.Unmarshal(b, &l) != nil || l.Type != "session.usage_record" {
			info.Skipped++
			return
		}
		key := l.Data.Usage.Accounting.UsageID
		if key == "" {
			key = l.ID
		}
		t, ok := parseTime(l.Timestamp)
		if key == "" || !ok {
			info.Skipped++
			return
		}
		if !since.IsZero() && t.Before(since) {
			return
		}
		model, ok := cleanModel(l.Data.Usage.Model)
		if !ok {
			info.Skipped++
		}
		u := l.Data.Usage
		c.recs.add(key, t, model, Counts{In: max(0, u.In-u.CR-u.CW), Out: u.Out, CR: u.CR, CW: u.CW, N: 1})
	})
	c.recs.prune(since)
	ev := c.recs.events(since)
	finishInfo(&info, ev, started)
	return ev, info, ctx.Err()
}
