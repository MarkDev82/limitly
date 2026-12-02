// Package tokens counts the tokens each AI tool has used, from the logs the tools keep on this
// computer. It reads only numbers, model names and times: never what anyone typed or got back.
//
// Every source returns the COMPLETE set of de-duplicated events since a moment (what it
// remembers plus what is new), and the index turns events into hourly buckets that it merges
// with what is stored by taking the maximum per field. Repeating a pass therefore changes
// nothing, and a log the tool has deleted never subtracts anything.
package tokens

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Algo is the version of the counting rules. Raising it makes every panel recount from the
// logs that still exist (hours whose logs are gone keep their numbers); a panel that finds a
// higher number than its own on disk leaves the files alone.
const Algo = 1

// algo is Algo, as a variable so tests can play a newer or older binary.
var algo = Algo

// maxLine is the longest log line read (Claude Code writes lines of several MB).
const maxLine = 16 << 20

// Counts are token counters. In is fresh input, CR cache reads, CW cache writes, Out output
// (reasoning included); N is the number of requests.
type Counts struct {
	In, Out, CR, CW int64
	N               int32
}

// New is what limitly calls "new tokens": fresh input, cache writes and output. Cache reads
// are shown on their own because they would drown everything else.
func (c Counts) New() int64 { return c.In + c.CW + c.Out }

// Add returns the field-wise sum.
func (c Counts) Add(o Counts) Counts {
	return Counts{c.In + o.In, c.Out + o.Out, c.CR + o.CR, c.CW + o.CW, c.N + o.N}
}

func maxCounts(a, b Counts) Counts {
	return Counts{max(a.In, b.In), max(a.Out, b.Out), max(a.CR, b.CR), max(a.CW, b.CW), max(a.N, b.N)}
}

// IsZero reports whether nothing was counted.
func (c Counts) IsZero() bool { return c == Counts{} }

// Event is one request of one tool.
type Event struct {
	Time  time.Time
	Model string
	Key   string // de-duplication key; lives in memory only and is never saved
	C     Counts
}

// ScanInfo describes one scan (for `limitly doctor`).
type ScanInfo struct {
	Root                          string
	Found                         bool
	Files, Lines, Skipped, Events int
	First, Last                   time.Time
	Took                          time.Duration
	Errors                        []string // file names only: project folders can hold personal paths
}

// Source reads the logs of one tool.
type Source interface {
	ID() string // "claude" | "codex" | "copilot" | "grok" | "agy"
	// Scan returns ALWAYS the complete set of de-duplicated events with Time >= since (what is
	// cached plus what is new), never only what changed: the buckets of a pass are totals.
	Scan(ctx context.Context, since time.Time) ([]Event, ScanInfo, error)
	// Reset forgets what the source cached in memory (the next Scan reads the logs again).
	Reset()
}

// Sources returns the five sources with their default folders.
func Sources() []Source {
	return []Source{
		NewClaude(claudeRoot()), NewCodex(codexRoot()), NewCopilot(copilotRoot()),
		NewGrok(grokRoot()), NewAgy(agyRoot()),
	}
}

func home() string {
	h, _ := os.UserHomeDir()
	return h
}

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func claudeRoot() string {
	return filepath.Join(envOr("CLAUDE_CONFIG_DIR", filepath.Join(home(), ".claude")), "projects")
}
func codexRoot() string {
	return filepath.Join(envOr("CODEX_HOME", filepath.Join(home(), ".codex")), "sessions")
}

// copilotRoot is the Copilot CLI's own folder, never the private COPILOT_HOME limitly creates
// to read its usage screen.
func copilotRoot() string {
	return filepath.Join(envOr("COPILOT_HOME", filepath.Join(home(), ".copilot")), "session-state")
}
func grokRoot() string { return filepath.Join(home(), ".grok", "agent-host", "sessions") }
func agyRoot() string  { return filepath.Join(home(), ".gemini", "antigravity-cli", "brain") }

var modelRe = regexp.MustCompile(`^[A-Za-z0-9._:/-]{1,64}$`)

// cleanModel accepts a model name only if it looks like one: the name becomes a key in files
// and a label on screen, so it must not be able to carry text.
func cleanModel(s string) (string, bool) {
	if modelRe.MatchString(s) {
		return s, true
	}
	return "other", false
}

// rec is a de-duplicated request.
type rec struct {
	t     time.Time
	model string
	c     Counts
}

// merger de-duplicates requests by key: the earliest time and the largest value of every
// counter win (a streamed answer is logged several times while its output grows).
type merger map[string]*rec

func (m merger) add(key string, t time.Time, model string, c Counts) {
	r := m[key]
	if r == nil {
		m[key] = &rec{t: t, model: model, c: c}
		return
	}
	if t.Before(r.t) {
		r.t = t
	}
	r.c = maxCounts(r.c, c)
	if r.model == "" || r.model == "other" {
		r.model = model
	}
}

func (m merger) prune(since time.Time) {
	if since.IsZero() {
		return
	}
	for k, r := range m {
		if r.t.Before(since) {
			delete(m, k)
		}
	}
}

func (m merger) events(since time.Time) []Event {
	out := make([]Event, 0, len(m))
	for k, r := range m {
		if since.IsZero() || !r.t.Before(since) {
			out = append(out, Event{Time: r.t, Model: r.model, Key: k, C: r.c})
		}
	}
	sortEvents(out)
	return out
}

func sortEvents(ev []Event) {
	sort.Slice(ev, func(i, j int) bool {
		if !ev[i].Time.Equal(ev[j].Time) {
			return ev[i].Time.Before(ev[j].Time)
		}
		return ev[i].Key < ev[j].Key
	})
}

func finishInfo(info *ScanInfo, ev []Event, started time.Time) {
	info.Events = len(ev)
	for _, e := range ev {
		if info.First.IsZero() || e.Time.Before(info.First) {
			info.First = e.Time
		}
		if e.Time.After(info.Last) {
			info.Last = e.Time
		}
	}
	info.Took = time.Since(started)
}

func parseTime(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC(), true
	}
	return time.Time{}, false
}

func isCancelled(ctx context.Context) bool { return ctx != nil && ctx.Err() != nil }

func baseName(p string) string { return strings.TrimSpace(filepath.Base(p)) }

// HasSource reports whether limitly knows how to read the local logs of a tool.
func HasSource(id string) bool {
	switch id {
	case "claude", "codex", "copilot", "grok", "agy":
		return true
	}
	return false
}
