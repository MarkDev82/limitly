package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // Windows has no IANA database; Claude prints zones like Europe/Madrid

	"github.com/MarkDev82/clean_usage/internal/config"
	"github.com/MarkDev82/clean_usage/internal/proc"
	"github.com/MarkDev82/clean_usage/internal/usage"
)

// Claude reads Claude Code's plan limits by running `claude -p "/usage"`.
// `/usage` is a local command: it does not call the model, spends no tokens
// and Claude Code itself handles authentication, so we never touch a token.
type Claude struct {
	mu     sync.Mutex
	plan   string
	planAt time.Time
}

func (*Claude) ID() string     { return "claude" }
func (*Claude) Name() string   { return "Claude Code" }
func (*Claude) Accent() string { return "#D97757" }

func (*Claude) Detect() (string, bool) {
	h := homeDir()
	return findBinary("CLEANUSAGE_CLAUDE", []string{"claude"}, []string{
		filepath.Join(h, ".local", "bin", exeName("claude")),
		filepath.Join(h, ".claude", "local", exeName("claude")),
		filepath.Join(os.Getenv("APPDATA"), "npm", "claude.cmd"),
	})
}

type claudeAuth struct {
	LoggedIn         bool   `json:"loggedIn"`
	AuthMethod       string `json:"authMethod"`
	SubscriptionType string `json:"subscriptionType"`
	PlanTier         string `json:"planTier"`
}

func (c *Claude) needPlan() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.plan == "" || time.Since(c.planAt) > 6*time.Hour
}

func (c *Claude) Fetch(ctx context.Context, bin string) (usage.Snapshot, error) {
	now := time.Now()
	snap := usage.Snapshot{Provider: c.ID(), FetchedAt: now, Source: "claude -p /usage"}

	cfgPath, err := emptyMCPConfig()
	if err != nil {
		return snap, err
	}
	dir := workDir()

	type authResult struct {
		a   claudeAuth
		err error
	}
	authCh := make(chan authResult, 1)
	wantAuth := c.needPlan()
	if wantAuth {
		go func() {
			a, err := claudeAuthStatus(ctx, bin, dir)
			authCh <- authResult{a, err}
		}()
	}

	res, err := proc.Run(ctx, 45*time.Second, proc.Cmd{
		Name: bin,
		Args: []string{"-p", "/usage", "--output-format", "json", "--no-session-persistence",
			"--strict-mcp-config", "--mcp-config", cfgPath},
		Dir: dir,
	})
	if err != nil {
		return snap, fmt.Errorf("claude /usage: %w", err)
	}

	var auth *claudeAuth
	if wantAuth {
		if r := <-authCh; r.err == nil {
			auth = &r.a
			c.mu.Lock()
			c.plan = claudePlanName(r.a)
			c.planAt = time.Now()
			c.mu.Unlock()
		}
	}
	c.mu.Lock()
	snap.Plan = c.plan
	c.mu.Unlock()

	text := claudeResultText(res.Stdout)
	meters := parseClaudeUsage(text, now)
	if len(meters) > 0 {
		snap.Status = usage.StatusOK
		snap.Meters = meters
		return snap, nil
	}

	// No limit lines: figure out why.
	switch {
	case auth != nil && !auth.LoggedIn, claudeLoggedOutText(text):
		snap.Status = usage.StatusLoggedOut
		snap.Message = "Not signed in. Run `claude` and use /login."
	case auth != nil && auth.AuthMethod != "" && auth.AuthMethod != "claude.ai":
		snap.Status = usage.StatusNoLimits
		snap.Message = "Signed in with an API key: no subscription limits to show."
	case res.ExitCode != 0:
		return snap, fmt.Errorf("claude exited with code %d: %s", res.ExitCode, firstLine(string(res.Stderr), text))
	default:
		return snap, fmt.Errorf("unrecognised /usage output: %q", firstLine(text))
	}
	return snap, nil
}

func claudeAuthStatus(ctx context.Context, bin, dir string) (claudeAuth, error) {
	res, err := proc.Run(ctx, 30*time.Second, proc.Cmd{Name: bin, Args: []string{"auth", "status"}, Dir: dir})
	if err != nil {
		return claudeAuth{}, err
	}
	var a claudeAuth
	// Only the four fields above are decoded; the rest of the document
	// (account e-mail, org ids...) is deliberately ignored and never stored.
	if err := json.Unmarshal(res.Stdout, &a); err != nil {
		return claudeAuth{}, err
	}
	return a, nil
}

func claudePlanName(a claudeAuth) string {
	t := strings.ToLower(strings.TrimSpace(a.PlanTier))
	if t == "" {
		t = strings.ToLower(strings.TrimSpace(a.SubscriptionType))
	}
	switch {
	case t == "":
		return ""
	case strings.HasPrefix(t, "max"):
		suffix := strings.TrimPrefix(strings.TrimPrefix(t, "max"), "_")
		if suffix != "" {
			return "Max " + strings.ReplaceAll(suffix, "_", "")
		}
		return "Max"
	default:
		return titleCase(strings.ReplaceAll(t, "_", " "))
	}
}

// emptyMCPConfig returns the path of an empty MCP config so each refresh does
// not boot the user's MCP servers (faster, and no side effects).
func emptyMCPConfig() (string, error) {
	p := filepath.Join(config.CacheDir(), "empty-mcp.json")
	if fileExists(p) {
		return p, nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	return p, os.WriteFile(p, []byte(`{"mcpServers":{}}`), 0o644)
}

// claudeResultText extracts the human text from the --output-format json
// envelope, falling back to treating stdout as the text itself.
func claudeResultText(stdout []byte) string {
	var env struct {
		Result string `json:"result"`
	}
	if err := json.Unmarshal(stdout, &env); err == nil && env.Result != "" {
		return env.Result
	}
	return string(stdout)
}

var (
	reClaudeLoggedOut = regexp.MustCompile(`(?i)not logged in|please run /login|not signed in|/login`)
	reClaudeMeter     = regexp.MustCompile(`^\s*(.+?):\s*(\d+(?:\.\d+)?)%\s+used\b(.*)$`)
	reClaudeResets    = regexp.MustCompile(`(?i)\bresets?\s+(.+?)\s*$`)
)

func claudeLoggedOutText(t string) bool { return reClaudeLoggedOut.MatchString(t) }

// parseClaudeUsage turns lines such as
//
//	Current session: 19% used · resets Dec 1, 6:30pm (Europe/Madrid)
//	Current week (all models): 36% used · resets Dec 4, 11pm (Europe/Madrid)
//
// into meters. Any "X: N% used" line is accepted so other plans (Sonnet-only,
// Opus-only weekly bars...) work without code changes.
func parseClaudeUsage(text string, now time.Time) []usage.Meter {
	var out []usage.Meter
	for _, line := range strings.Split(text, "\n") {
		m := reClaudeMeter.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		pct, err := strconv.ParseFloat(m[2], 64)
		if err != nil {
			continue
		}
		id, label, win := claudeMeterIdentity(m[1])
		mt := usage.Meter{ID: id, Label: label, UsedPct: pct, WindowMins: win}
		if r := reClaudeResets.FindStringSubmatch(m[3]); r != nil {
			if t, ok := parseClaudeReset(r[1], now); ok {
				mt.ResetsAt = &t
			} else {
				mt.Note = "resets " + r[1]
			}
		}
		out = append(out, mt)
	}
	return out
}

func claudeMeterIdentity(title string) (id, label string, windowMins int) {
	t := strings.ToLower(strings.TrimSpace(title))
	switch {
	case strings.HasPrefix(t, "current session"):
		return "five_hour", "Session (5h)", 300
	case strings.HasPrefix(t, "current week"):
		rest := strings.TrimSpace(strings.TrimPrefix(t, "current week"))
		rest = strings.Trim(rest, "() ")
		switch {
		case rest == "" || strings.HasPrefix(rest, "all models"):
			return "seven_day", "Weekly", 10080
		default:
			name := strings.TrimSpace(strings.TrimSuffix(rest, "only"))
			return "seven_day_" + usage.Slug(name), "Weekly · " + titleCase(name), 10080
		}
	default:
		return usage.Slug(title), strings.TrimSpace(title), 0
	}
}

var reClaudeTime = regexp.MustCompile(`(?i)^(?:(?:mon|tue|wed|thu|fri|sat|sun)[a-z]*,?\s+)?` +
	`(?:([a-z]{3,9})\.?\s+(\d{1,2})(?:st|nd|rd|th)?,?\s+)?` +
	`(\d{1,2})(?::(\d{2}))?\s*([ap]\.?m\.?)?\s*(?:\(([^)]+)\))?\s*$`)

// parseClaudeReset understands "Dec 1, 6:30pm (Europe/Madrid)", "6:30pm
// (Europe/Madrid)", "Dec 4, 11pm", "18:30"...
func parseClaudeReset(s string, now time.Time) (time.Time, bool) {
	m := reClaudeTime.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return time.Time{}, false
	}
	loc := time.Local
	if tz := strings.TrimSpace(m[6]); tz != "" {
		if l, err := time.LoadLocation(tz); err == nil {
			loc = l
		}
	}
	hour, _ := strconv.Atoi(m[3])
	min := 0
	if m[4] != "" {
		min, _ = strconv.Atoi(m[4])
	}
	switch ap := strings.ToLower(strings.ReplaceAll(m[5], ".", "")); ap {
	case "pm":
		if hour < 12 {
			hour += 12
		}
	case "am":
		if hour == 12 {
			hour = 0
		}
	}
	if hour > 23 || min > 59 {
		return time.Time{}, false
	}
	n := now.In(loc)
	if m[1] != "" {
		mon, ok := parseMonth(m[1])
		if !ok {
			return time.Time{}, false
		}
		day, _ := strconv.Atoi(m[2])
		t := time.Date(n.Year(), mon, day, hour, min, 0, 0, loc)
		// "Jan 2" seen on Dec 30 means next year; tolerate a short past.
		if t.Before(now.Add(-36 * time.Hour)) {
			t = t.AddDate(1, 0, 0)
		}
		return t, true
	}
	t := time.Date(n.Year(), n.Month(), n.Day(), hour, min, 0, 0, loc)
	if t.Before(now.Add(-time.Minute)) {
		t = t.AddDate(0, 0, 1)
	}
	return t, true
}

func parseMonth(s string) (time.Month, bool) {
	s = strings.ToLower(s)
	if len(s) < 3 {
		return 0, false
	}
	for i := time.January; i <= time.December; i++ {
		if strings.HasPrefix(strings.ToLower(i.String()), s[:3]) {
			return i, true
		}
	}
	return 0, false
}

func firstLine(parts ...string) string {
	for _, p := range parts {
		for _, l := range strings.Split(p, "\n") {
			if l = strings.TrimSpace(l); l != "" {
				if len(l) > 160 {
					l = l[:160] + "…"
				}
				return l
			}
		}
	}
	return "(no output)"
}
