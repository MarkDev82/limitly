package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/MarkDev82/clean_usage/internal/proc"
	"github.com/MarkDev82/clean_usage/internal/usage"
)

// Codex asks the Codex app-server (`codex app-server`, JSON-RPC over stdio)
// for the account's rate limits. If that fails it falls back to the latest
// rate-limit snapshot Codex wrote into its own session logs.
type Codex struct{}

func (*Codex) ID() string     { return "codex" }
func (*Codex) Name() string   { return "Codex" }
func (*Codex) Accent() string { return "#10A37F" }

func (*Codex) Detect() (string, bool) {
	h := homeDir()
	return findBinary("CLEANUSAGE_CODEX", []string{"codex"}, []string{
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "OpenAI", "Codex", "bin", exeName("codex")),
		filepath.Join(os.Getenv("APPDATA"), "npm", "codex.cmd"),
		filepath.Join(h, ".local", "bin", exeName("codex")),
		"/opt/homebrew/bin/codex",
		"/usr/local/bin/codex",
	})
}

func (c *Codex) Fetch(ctx context.Context, bin string) (usage.Snapshot, error) {
	snap, err := fetchCodexAppServer(ctx, bin)
	if err == nil {
		return snap, nil
	}
	if fb, ok := codexFromRollouts(time.Now()); ok {
		fb.Warning = "live query failed (" + shorten(err.Error(), 80) + "); showing last local snapshot"
		return fb, nil
	}
	return usage.Snapshot{Provider: c.ID(), FetchedAt: time.Now()}, err
}

// ---- app-server JSON-RPC ---------------------------------------------------

type rpcEnvelope struct {
	ID     *int64          `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func fetchCodexAppServer(ctx context.Context, bin string) (usage.Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	p, err := proc.Start(proc.Cmd{Name: bin, Args: []string{"app-server"}, Dir: workDir()})
	if err != nil {
		return usage.Snapshot{}, err
	}
	defer p.Close()

	lines := make(chan []byte, 16)
	go func() {
		defer close(lines)
		r := bufio.NewReaderSize(p.Stdout, 1<<20)
		for {
			l, err := r.ReadBytes('\n')
			if len(l) > 0 {
				select {
				case lines <- l:
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()

	send := func(v any) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		_, err = p.Stdin.Write(append(b, '\n'))
		return err
	}
	// wait returns the result of the request with the given id.
	wait := func(id int64) (json.RawMessage, error) {
		for {
			select {
			case <-ctx.Done():
				if errors.Is(ctx.Err(), context.DeadlineExceeded) {
					return nil, proc.ErrTimeout
				}
				return nil, ctx.Err()
			case l, ok := <-lines:
				if !ok {
					return nil, fmt.Errorf("codex app-server closed early: %s", shorten(p.Stderr(), 120))
				}
				var env rpcEnvelope
				if json.Unmarshal(l, &env) != nil || env.ID == nil || *env.ID != id {
					continue // notification or unrelated line
				}
				if env.Error != nil {
					return nil, fmt.Errorf("codex: %s", env.Error.Message)
				}
				return env.Result, nil
			}
		}
	}

	if err := send(map[string]any{"method": "initialize", "id": 1, "params": map[string]any{
		"clientInfo": map[string]any{"name": "cleanusage", "title": "cleanusage", "version": "1"},
	}}); err != nil {
		return usage.Snapshot{}, err
	}
	if _, err := wait(1); err != nil {
		return usage.Snapshot{}, err
	}
	if err := send(map[string]any{"method": "initialized"}); err != nil {
		return usage.Snapshot{}, err
	}
	if err := send(map[string]any{"method": "account/rateLimits/read", "id": 2}); err != nil {
		return usage.Snapshot{}, err
	}
	raw, err := wait(2)
	if err != nil {
		return usage.Snapshot{}, err
	}
	return parseCodexRateLimits(raw, time.Now(), "codex app-server")
}

type codexWindow struct {
	UsedPercent        float64 `json:"usedPercent"`
	WindowDurationMins *int    `json:"windowDurationMins"`
	ResetsAt           *int64  `json:"resetsAt"`
}

type codexBucket struct {
	LimitID   string       `json:"limitId"`
	LimitName *string      `json:"limitName"`
	Primary   *codexWindow `json:"primary"`
	Secondary *codexWindow `json:"secondary"`
	Credits   *struct {
		HasCredits bool    `json:"hasCredits"`
		Unlimited  bool    `json:"unlimited"`
		Balance    *string `json:"balance"`
	} `json:"credits"`
	PlanType             *string `json:"planType"`
	RateLimitReachedType *string `json:"rateLimitReachedType"`
}

type codexRateLimitsResp struct {
	RateLimits          *codexBucket           `json:"rateLimits"`
	RateLimitsByLimitID map[string]codexBucket `json:"rateLimitsByLimitId"`
	ResetCredits        *struct {
		AvailableCount int `json:"availableCount"`
	} `json:"rateLimitResetCredits"`
}

func parseCodexRateLimits(raw json.RawMessage, now time.Time, source string) (usage.Snapshot, error) {
	var r codexRateLimitsResp
	if err := json.Unmarshal(raw, &r); err != nil {
		return usage.Snapshot{}, err
	}
	snap := usage.Snapshot{Provider: "codex", FetchedAt: now, Source: source, Status: usage.StatusOK}

	buckets := map[string]codexBucket{}
	for k, b := range r.RateLimitsByLimitID {
		if b.LimitID == "" {
			b.LimitID = k
		}
		buckets[b.LimitID] = b
	}
	if len(buckets) == 0 && r.RateLimits != nil {
		b := *r.RateLimits
		if b.LimitID == "" {
			b.LimitID = "codex"
		}
		buckets[b.LimitID] = b
	}
	if len(buckets) == 0 {
		return snap, errors.New("no rate-limit buckets in response")
	}
	ids := make([]string, 0, len(buckets))
	for id := range buckets {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if (ids[i] == "codex") != (ids[j] == "codex") {
			return ids[i] == "codex"
		}
		return ids[i] < ids[j]
	})

	for _, id := range ids {
		b := buckets[id]
		if snap.Plan == "" && b.PlanType != nil && *b.PlanType != "" {
			snap.Plan = titleCase(*b.PlanType)
		}
		prefix := ""
		if id != "codex" {
			name := id
			if b.LimitName != nil && *b.LimitName != "" {
				name = *b.LimitName
			}
			prefix = name + " · "
		}
		for _, w := range []struct {
			slot string
			win  *codexWindow
		}{{"primary", b.Primary}, {"secondary", b.Secondary}} {
			if w.win == nil {
				continue
			}
			mins := 0
			if w.win.WindowDurationMins != nil {
				mins = *w.win.WindowDurationMins
			}
			m := usage.Meter{
				ID:         id + ":" + w.slot,
				Label:      prefix + usage.WindowLabel(mins),
				Group:      strings.TrimSuffix(prefix, " · "),
				UsedPct:    w.win.UsedPercent,
				WindowMins: mins,
			}
			if w.win.ResetsAt != nil && *w.win.ResetsAt > 0 {
				t := time.Unix(*w.win.ResetsAt, 0)
				m.ResetsAt = &t
			}
			if b.RateLimitReachedType != nil && *b.RateLimitReachedType != "" {
				m.Note = "limit reached"
			}
			snap.Meters = append(snap.Meters, m)
		}
		if b.Credits != nil && id == "codex" {
			switch {
			case b.Credits.Unlimited:
				snap.Details = append(snap.Details, usage.Detail{Label: "Credits", Value: "unlimited"})
			case b.Credits.HasCredits && b.Credits.Balance != nil:
				snap.Details = append(snap.Details, usage.Detail{Label: "Credits", Value: *b.Credits.Balance})
			}
		}
	}
	if r.ResetCredits != nil && r.ResetCredits.AvailableCount > 0 {
		snap.Details = append(snap.Details, usage.Detail{
			Label: "Reset credits", Value: fmt.Sprintf("%d available", r.ResetCredits.AvailableCount)})
	}
	if len(snap.Meters) == 0 {
		return snap, errors.New("rate-limit buckets without windows")
	}
	return snap, nil
}

// ---- rollout fallback ------------------------------------------------------

func codexHome() string {
	if v := os.Getenv("CODEX_HOME"); v != "" {
		return v
	}
	return filepath.Join(homeDir(), ".codex")
}

type rolloutFile struct {
	path string
	mod  time.Time
}

// codexFromRollouts returns the newest rate-limit snapshot Codex stored in its
// session logs (event_msg/token_count payloads carry `rate_limits`).
func codexFromRollouts(now time.Time) (usage.Snapshot, bool) {
	root := filepath.Join(codexHome(), "sessions")
	var files []rolloutFile
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasPrefix(d.Name(), "rollout-") || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			files = append(files, rolloutFile{p, fi.ModTime()})
		}
		return nil
	})
	sort.Slice(files, func(i, j int) bool { return files[i].mod.After(files[j].mod) })
	if len(files) > 6 {
		files = files[:6]
	}
	for _, f := range files {
		if raw, ts, ok := lastRateLimitsLine(f.path); ok {
			if snap, err := parseRolloutRateLimits(raw, ts, now); err == nil {
				return snap, true
			}
		}
	}
	return usage.Snapshot{}, false
}

// lastRateLimitsLine scans the tail of a rollout for the last line holding a
// non-null rate_limits object.
func lastRateLimitsLine(path string) (json.RawMessage, time.Time, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, time.Time{}, false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, time.Time{}, false
	}
	const tail = 768 << 10
	start := int64(0)
	if fi.Size() > tail {
		start = fi.Size() - tail
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil, time.Time{}, false
	}
	buf, err := io.ReadAll(f)
	if err != nil {
		return nil, time.Time{}, false
	}
	lines := strings.Split(string(buf), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := lines[i]
		if !strings.Contains(l, `"rate_limits"`) {
			continue
		}
		var line struct {
			Timestamp string `json:"timestamp"`
			Payload   struct {
				RateLimits json.RawMessage `json:"rate_limits"`
			} `json:"payload"`
		}
		if json.Unmarshal([]byte(l), &line) != nil || len(line.Payload.RateLimits) == 0 || string(line.Payload.RateLimits) == "null" {
			continue
		}
		ts, _ := time.Parse(time.RFC3339Nano, line.Timestamp)
		return line.Payload.RateLimits, ts, true
	}
	return nil, time.Time{}, false
}

type rolloutWindow struct {
	UsedPercent   float64 `json:"used_percent"`
	WindowMinutes *int    `json:"window_minutes"`
	ResetsAt      *int64  `json:"resets_at"`
}

func parseRolloutRateLimits(raw json.RawMessage, ts, now time.Time) (usage.Snapshot, error) {
	var r struct {
		Primary   *rolloutWindow `json:"primary"`
		Secondary *rolloutWindow `json:"secondary"`
		PlanType  *string        `json:"plan_type"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return usage.Snapshot{}, err
	}
	if ts.IsZero() {
		ts = now
	}
	snap := usage.Snapshot{Provider: "codex", FetchedAt: ts, Source: "codex session log", Status: usage.StatusOK}
	if r.PlanType != nil {
		snap.Plan = titleCase(*r.PlanType)
	}
	for _, w := range []struct {
		slot string
		win  *rolloutWindow
	}{{"primary", r.Primary}, {"secondary", r.Secondary}} {
		if w.win == nil {
			continue
		}
		mins := 0
		if w.win.WindowMinutes != nil {
			mins = *w.win.WindowMinutes
		}
		m := usage.Meter{ID: "codex:" + w.slot, Label: usage.WindowLabel(mins), UsedPct: w.win.UsedPercent, WindowMins: mins}
		if w.win.ResetsAt != nil && *w.win.ResetsAt > 0 {
			t := time.Unix(*w.win.ResetsAt, 0)
			m.ResetsAt = &t
		}
		snap.Meters = append(snap.Meters, m)
	}
	if len(snap.Meters) == 0 {
		return snap, errors.New("no windows in rate_limits")
	}
	return snap, nil
}

func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
