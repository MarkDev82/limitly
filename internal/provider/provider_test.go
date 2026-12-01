package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/MarkDev82/clean_usage/internal/usage"
)

func mustLoc(t *testing.T, name string) *time.Location {
	t.Helper()
	l, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

const claudeSample = `You are currently using your subscription to power your Claude Code usage

Current session: 19% used · resets Dec 1, 6:30pm (Europe/Madrid)
Current week (all models): 36% used · resets Dec 4, 11pm (Europe/Madrid)
Current week (Sonnet only): 4.5% used · resets Dec 4, 11pm (Europe/Madrid)

What's contributing to your usage?
Approximate · sessions on this machine only · shares overlap

Last 24h · 944 requests · 3 sessions
  97%  Check which models your subagents use
  80%  Start fresh when you switch tasks · run /clear
`

func TestParseClaudeUsage(t *testing.T) {
	now := time.Date(2026, 12, 1, 13, 0, 0, 0, time.UTC)
	ms := parseClaudeUsage(claudeSample, now)
	if len(ms) != 3 {
		t.Fatalf("want 3 meters, got %d: %+v", len(ms), ms)
	}
	want := []struct {
		id, label string
		pct       float64
		mins      int
	}{
		{"five_hour", "Session (5h)", 19, 300},
		{"seven_day", "Weekly", 36, 10080},
		{"seven_day_sonnet", "Weekly · Sonnet", 4.5, 10080},
	}
	for i, w := range want {
		m := ms[i]
		if m.ID != w.id || m.Label != w.label || m.UsedPct != w.pct || m.WindowMins != w.mins {
			t.Errorf("meter %d = %+v, want %+v", i, m, w)
		}
		if m.ResetsAt == nil {
			t.Errorf("meter %d has no reset time", i)
		}
	}
	// 6:30pm in Madrid (UTC+1 in December) is 17:30 UTC.
	if got := ms[0].ResetsAt.UTC(); !got.Equal(time.Date(2026, 12, 1, 17, 30, 0, 0, time.UTC)) {
		t.Errorf("session reset = %v", got)
	}
	if got := ms[1].ResetsAt.UTC(); !got.Equal(time.Date(2026, 12, 4, 22, 0, 0, 0, time.UTC)) {
		t.Errorf("weekly reset = %v", got)
	}
}

func TestParseClaudeUsageIgnoresNoise(t *testing.T) {
	if ms := parseClaudeUsage("Not logged in · Please run /login\n  97%  Some tip", time.Now()); len(ms) != 0 {
		t.Fatalf("expected no meters, got %+v", ms)
	}
	if !claudeLoggedOutText("Not logged in · Please run /login") {
		t.Fatal("logged-out text not recognised")
	}
}

func TestParseClaudeReset(t *testing.T) {
	utc := time.UTC
	cases := []struct {
		in   string
		now  time.Time
		want time.Time
		ok   bool
	}{
		{"Dec 1, 6:30pm (UTC)", time.Date(2026, 12, 1, 9, 0, 0, 0, utc), time.Date(2026, 12, 1, 18, 30, 0, 0, utc), true},
		{"6:30pm (UTC)", time.Date(2026, 12, 1, 9, 0, 0, 0, utc), time.Date(2026, 12, 1, 18, 30, 0, 0, utc), true},
		{"6:30pm (UTC)", time.Date(2026, 12, 1, 20, 0, 0, 0, utc), time.Date(2026, 12, 2, 18, 30, 0, 0, utc), true},    // already passed today -> tomorrow
		{"Jan 2, 11pm (UTC)", time.Date(2026, 12, 30, 9, 0, 0, 0, utc), time.Date(2027, 1, 2, 23, 0, 0, 0, utc), true}, // year rollover
		{"12am (UTC)", time.Date(2026, 12, 1, 9, 0, 0, 0, utc), time.Date(2026, 12, 2, 0, 0, 0, 0, utc), true},
		{"12pm (UTC)", time.Date(2026, 12, 1, 9, 0, 0, 0, utc), time.Date(2026, 12, 1, 12, 0, 0, 0, utc), true},
		{"18:30 (UTC)", time.Date(2026, 12, 1, 9, 0, 0, 0, utc), time.Date(2026, 12, 1, 18, 30, 0, 0, utc), true},
		{"Mon, Dec 7, 9am (UTC)", time.Date(2026, 12, 1, 9, 0, 0, 0, utc), time.Date(2026, 12, 7, 9, 0, 0, 0, utc), true},
		{"whenever", time.Now(), time.Time{}, false},
		{"Foo 3, 4pm", time.Now(), time.Time{}, false},
	}
	for _, c := range cases {
		got, ok := parseClaudeReset(c.in, c.now)
		if ok != c.ok || (ok && !got.Equal(c.want)) {
			t.Errorf("parseClaudeReset(%q) = %v,%v want %v,%v", c.in, got, ok, c.want, c.ok)
		}
	}
	// zone names resolve through the embedded database
	if got, ok := parseClaudeReset("Dec 1, 6:30pm (Europe/Madrid)", time.Date(2026, 12, 1, 9, 0, 0, 0, utc)); !ok ||
		got.In(mustLoc(t, "Europe/Madrid")).Hour() != 18 {
		t.Errorf("Europe/Madrid zone not honoured: %v %v", got, ok)
	}
}

func TestClaudePlanName(t *testing.T) {
	cases := map[[2]string]string{
		{"pro", "pro"}:       "Pro",
		{"max", "max_5x"}:    "Max 5x",
		{"max", "max_20x"}:   "Max 20x",
		{"max", ""}:          "Max",
		{"team", ""}:         "Team",
		{"", ""}:             "",
		{"enterprise", "x"}:  "X",
		{"pro", "free_tier"}: "Free tier",
	}
	for in, want := range cases {
		if got := claudePlanName(claudeAuth{SubscriptionType: in[0], PlanTier: in[1]}); got != want {
			t.Errorf("plan(%v) = %q want %q", in, got, want)
		}
	}
}

const agySample = `{"conversation_id":"","status":"SUCCESS","response":"x","command":{"name":"usage","data":{"groups":[
 {"name":"Gemini Models","buckets":[
   {"id":"gemini-weekly","name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":0.95,"reset_time":"2026-12-08T11:28:01Z"},
   {"id":"gemini-5h","name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":0.80,"reset_time":"2026-12-01T16:28:01Z"}]},
 {"name":"Claude and GPT models","buckets":[
   {"id":"3p-weekly","name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":1,"reset_time":"1970-01-01T00:00:00Z"},
   {"id":"3p-5h","name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":1,"reset_time":"1970-01-01T00:00:00Z"}]}]}}}`

func TestParseAgyUsage(t *testing.T) {
	ms, err := parseAgyUsage([]byte(agySample))
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 4 {
		t.Fatalf("want 4 meters, got %d", len(ms))
	}
	order := []string{"Gemini · 5h", "Gemini · Weekly", "Claude & GPT · 5h", "Claude & GPT · Weekly"}
	for i, l := range order {
		if ms[i].Label != l {
			t.Errorf("meter %d label = %q want %q", i, ms[i].Label, l)
		}
	}
	if ms[0].UsedPct < 19.99 || ms[0].UsedPct > 20.01 {
		t.Errorf("used = %v, want 20 (remaining 0.80)", ms[0].UsedPct)
	}
	if ms[0].ResetsAt == nil || ms[2].ResetsAt != nil {
		t.Errorf("reset handling wrong: active=%v idle=%v", ms[0].ResetsAt, ms[2].ResetsAt)
	}
	if ms[0].WindowMins != 300 || ms[1].WindowMins != 10080 {
		t.Errorf("window minutes wrong: %d %d", ms[0].WindowMins, ms[1].WindowMins)
	}
}

const codexMonthly = `{"ordinaryUsageAllowed":true,"rateLimits":{"limitId":"codex","primary":{"usedPercent":35,"windowDurationMins":43200,"resetsAt":1798708770},"secondary":null,"credits":{"hasCredits":false,"unlimited":false,"balance":null},"planType":"go","rateLimitReachedType":null},"rateLimitsByLimitId":{"codex":{"limitId":"codex","primary":{"usedPercent":35,"windowDurationMins":43200,"resetsAt":1798708770},"secondary":null,"planType":"go"}},"rateLimitResetCredits":{"availableCount":3,"credits":[]}}`

const codexTwoWindows = `{"rateLimits":{"limitId":"codex","primary":{"usedPercent":12.5,"windowDurationMins":300,"resetsAt":1798000000},"secondary":{"usedPercent":60,"windowDurationMins":10080,"resetsAt":1798500000},"planType":"plus"}}`

func TestParseCodexRateLimits(t *testing.T) {
	now := time.Unix(1796131500, 0)
	s, err := parseCodexRateLimits(json.RawMessage(codexMonthly), now, "test")
	if err != nil {
		t.Fatal(err)
	}
	if s.Plan != "Go" || len(s.Meters) != 1 {
		t.Fatalf("plan=%q meters=%d", s.Plan, len(s.Meters))
	}
	m := s.Meters[0]
	if m.Label != "Monthly" || m.UsedPct != 35 || m.WindowMins != 43200 || m.ResetsAt == nil || m.ResetsAt.Unix() != 1798708770 {
		t.Errorf("meter = %+v", m)
	}
	if len(s.Details) != 1 || s.Details[0].Label != "Reset credits" || s.Details[0].Value != "3 available" {
		t.Errorf("details = %+v", s.Details)
	}

	s, err = parseCodexRateLimits(json.RawMessage(codexTwoWindows), now, "test")
	if err != nil {
		t.Fatal(err)
	}
	if s.Plan != "Plus" || len(s.Meters) != 2 || s.Meters[0].Label != "Session (5h)" || s.Meters[1].Label != "Weekly" {
		t.Fatalf("two-window parse wrong: %+v", s)
	}

	if _, err := parseCodexRateLimits(json.RawMessage(`{}`), now, "test"); err == nil {
		t.Error("empty response should be an error")
	}
}

func TestRolloutFallback(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	day := filepath.Join(dir, "sessions", "2026", "12", "01")
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	lines := `{"timestamp":"2026-12-01T10:00:00.000Z","type":"session_meta","payload":{"id":"x"}}
{"timestamp":"2026-12-01T10:05:00.000Z","type":"event_msg","payload":{"type":"token_count","info":null,"rate_limits":null}}
{"timestamp":"2026-12-01T10:06:00.000Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"limit_id":"codex","primary":{"used_percent":31.0,"window_minutes":43200,"resets_at":1798708770},"secondary":null,"plan_type":"go"}}}
{"timestamp":"2026-12-01T10:07:00.000Z","type":"event_msg","payload":{"type":"agent_message"}}
`
	if err := os.WriteFile(filepath.Join(day, "rollout-2026-12-01T10-00-00-abc.jsonl"), []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	s, ok := codexFromRollouts(time.Now())
	if !ok {
		t.Fatal("expected a snapshot from the rollout")
	}
	if s.Plan != "Go" || len(s.Meters) != 1 || s.Meters[0].UsedPct != 31 || s.Meters[0].Label != "Monthly" {
		t.Fatalf("snapshot = %+v", s)
	}
	if s.Source != "codex session log" {
		t.Errorf("source = %q", s.Source)
	}
	if want := time.Date(2026, 12, 1, 10, 6, 0, 0, time.UTC); !s.FetchedAt.Equal(want) {
		t.Errorf("FetchedAt = %v want the log timestamp %v", s.FetchedAt, want)
	}
}

func TestWindowLabel(t *testing.T) {
	cases := map[int]string{300: "Session (5h)", 1440: "Daily", 10080: "Weekly", 43200: "Monthly", 60: "1h limit", 2880: "2d limit", 90: "90m limit", 0: "Limit"}
	for mins, want := range cases {
		if got := usage.WindowLabel(mins); got != want {
			t.Errorf("WindowLabel(%d) = %q want %q", mins, got, want)
		}
	}
}
