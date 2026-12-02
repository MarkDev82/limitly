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

// claude reads ~/.claude/projects/**/*.jsonl. A message is logged once per content block with
// the same message.id, and a resumed session copies earlier messages into a new file keeping
// their timestamps, so requests are merged by message.id across all files: the earliest time
// and the largest value of every counter.
type claude struct {
	root string
	mu   sync.Mutex
	st   map[string]*fileState
	recs merger
}

// NewClaude reads the Claude Code transcripts under root.
func NewClaude(root string) Source {
	return &claude{root: root, st: map[string]*fileState{}, recs: merger{}}
}

func (c *claude) ID() string { return "claude" }

func (c *claude) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.st, c.recs = map[string]*fileState{}, merger{}
}

var claudeKey = []byte(`"type":"assistant"`)

type claudeLine struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Message   struct {
		ID    string `json:"id"`
		Model string `json:"model"`
		Usage struct {
			In  int64 `json:"input_tokens"`
			Out int64 `json:"output_tokens"`
			CR  int64 `json:"cache_read_input_tokens"`
			CW  int64 `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

func (c *claude) Scan(ctx context.Context, since time.Time) ([]Event, ScanInfo, error) {
	started := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	info := ScanInfo{Root: c.root}
	paths, found := listFiles(c.root, 6, func(rel string, d fs.DirEntry) bool { return strings.HasSuffix(d.Name(), ".jsonl") })
	info.Found = found
	if !found {
		return nil, info, nil
	}
	tail(ctx, paths, since, c.st, &info, nil, func(_ string, _ *fileState, b []byte) {
		if !bytes.Contains(b, claudeKey) {
			return
		}
		var l claudeLine
		if json.Unmarshal(b, &l) != nil || l.Type != "assistant" {
			info.Skipped++
			return
		}
		if l.Message.ID == "" || l.Message.Model == "<synthetic>" {
			return
		}
		t, ok := parseTime(l.Timestamp)
		if !ok {
			info.Skipped++
			return
		}
		if !since.IsZero() && t.Before(since) {
			return
		}
		model, ok := cleanModel(l.Message.Model)
		if !ok {
			info.Skipped++
		}
		u := l.Message.Usage
		c.recs.add(l.Message.ID, t, model, Counts{In: u.In, Out: u.Out, CR: u.CR, CW: u.CW, N: 1})
	})
	c.recs.prune(since)
	ev := c.recs.events(since)
	finishInfo(&info, ev, started)
	return ev, info, ctx.Err()
}
