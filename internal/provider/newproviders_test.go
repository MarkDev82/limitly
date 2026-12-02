package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestEveryProviderHasADistinctValidAccent(t *testing.T) {
	re := regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
	seen := map[string]string{}
	for _, p := range All() {
		a := p.Accent()
		if !re.MatchString(a) {
			t.Errorf("%s: accent %q is not #RRGGBB", p.ID(), a)
		}
		if other, dup := seen[strings.ToLower(a)]; dup {
			t.Errorf("%s and %s share the colour %s", p.ID(), other, a)
		}
		seen[strings.ToLower(a)] = p.ID()
	}
	want := map[string]string{"grok": "#FACC15", "copilot": "#F0489E"}
	for _, p := range All() {
		if w, ok := want[p.ID()]; ok && !strings.EqualFold(p.Accent(), w) {
			t.Errorf("%s accent = %s, want %s", p.ID(), p.Accent(), w)
		}
	}
	ids := []string{}
	for _, p := range All() {
		ids = append(ids, p.ID())
	}
	if strings.Join(ids, ",") != "claude,codex,agy,grok,copilot" {
		t.Errorf("provider order = %v", ids)
	}
}

func TestExpensiveProvidersDeclareAMinimumInterval(t *testing.T) {
	for _, id := range []string{"grok", "copilot"} {
		th, ok := ByID(id).(Throttled)
		if !ok || th.MinInterval() < 10*time.Minute {
			t.Errorf("%s must ask to be refreshed at most every 10 minutes", id)
		}
	}
	for _, id := range []string{"claude", "codex", "agy"} {
		if _, ok := ByID(id).(Throttled); ok {
			t.Errorf("%s is cheap and should follow the user's interval", id)
		}
	}
}

// ---- Grok -------------------------------------------------------------------

func TestParseGrokUsageFreeWeekly(t *testing.T) {
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	s, err := parseGrokUsage([]byte(`{"status":"ok","plan":"Free","period":null,"usedPercent":0.0,"resetsAt":"2026-12-08T19:49:37Z","payAsYouGo":{"mode":"disabled"},"partialFailure":null}`), now)
	if err != nil {
		t.Fatal(err)
	}
	if s.Plan != "Free" || len(s.Meters) != 1 || s.Meters[0].Label != "Plan limit" || s.Meters[0].UsedPct != 0 {
		t.Fatalf("snapshot = %+v", s)
	}
	if s.Meters[0].ResetsAt == nil || !s.Meters[0].ResetsAt.Equal(time.Date(2026, 12, 8, 19, 49, 37, 0, time.UTC)) {
		t.Errorf("reset = %v", s.Meters[0].ResetsAt)
	}
	if len(s.Details) != 0 || s.Warning != "" {
		t.Errorf("a disabled pay-as-you-go must add nothing: %+v %q", s.Details, s.Warning)
	}
}

func TestParseGrokUsagePeriodsSpendAndPartialFailure(t *testing.T) {
	now := time.Now()
	s, err := parseGrokUsage([]byte(`{"status":"ok","plan":"SuperGrok","period":"monthly","usedPercent":42.5,"resetsAt":"2027-01-01T00:00:00Z","payAsYouGo":{"mode":"onDemand","usedCents":1234,"limitCents":5000},"partialFailure":{"x":1}}`), now)
	if err != nil {
		t.Fatal(err)
	}
	m := s.Meters[0]
	if m.Label != "Monthly" || m.WindowMins != 43200 || m.UsedPct != 42.5 {
		t.Errorf("meter = %+v", m)
	}
	if len(s.Details) != 1 || s.Details[0].Value != "$12.34 / $50.00" {
		t.Errorf("details = %+v", s.Details)
	}
	if s.Warning == "" {
		t.Error("a partial failure should surface as a warning")
	}
	w, _ := parseGrokUsage([]byte(`{"status":"ok","plan":"X","period":"weekly","usedPercent":5,"resetsAt":null}`), now)
	if w.Meters[0].Label != "Weekly" || w.Meters[0].WindowMins != 10080 || w.Meters[0].ResetsAt != nil {
		t.Errorf("weekly meter = %+v", w.Meters[0])
	}
}

func TestParseGrokUsageRejectsNonData(t *testing.T) {
	for _, in := range []string{``, `not json`, `{"status":"error"}`, `{"status":"ok"}`} {
		if _, err := parseGrokUsage([]byte(in), time.Now()); err == nil {
			t.Errorf("%q should be rejected", in)
		}
	}
}

// ---- Copilot ----------------------------------------------------------------

const copilotScreenFree = `
 [Current]  Sessions   Issues   Pull requests   Gists
 ● Local CLI activity · this device
   Activity · last 180 days · 0 messages
   Active account (credentials & quota) someone (GitHub)
   Current session · all accounts used
   Changes    +0 -0
   AI Credits 0 (9s)
   Active account/provider usage
   Plan       ■■■■■■■■■■■■■■■■■■■■ 0% used • resets in 29 days
              0 / 200 AIC
 ~\work   Run on: This computer
`

const copilotScreenLimits = `
   Active account/provider usage
   Plan       ■■■■■■■■■■■■■■■■■■■■ 37% used • resets in 12 days
              74 / 200 AIC
   Session    ■■■■■■■■■■■■■■■■■■■■ 12% used • resets in 3h 20m
   Weekly     ■■■■■■■■■■■■■■■■■■■■ 64% used • resets in 5 days
`

func TestParseCopilotUsageFreePlan(t *testing.T) {
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	ms, ds, err := parseCopilotUsage(copilotScreenFree, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 1 || ms[0].Label != "Plan (AI credits)" || ms[0].UsedPct != 0 {
		t.Fatalf("meters = %+v", ms)
	}
	if ms[0].ResetsAt == nil || !ms[0].ResetsAt.Equal(now.Add(29*24*time.Hour)) {
		t.Errorf("reset = %v", ms[0].ResetsAt)
	}
	if len(ds) != 1 || ds[0].Label != "AI credits" || ds[0].Value != "0 / 200" {
		t.Errorf("details = %+v", ds)
	}
}

func TestParseCopilotUsageWithSessionAndWeeklyLimits(t *testing.T) {
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	ms, ds, err := parseCopilotUsage(copilotScreenLimits, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 3 || ms[1].Label != "Session" || ms[2].Label != "Weekly" || ms[2].WindowMins != 10080 {
		t.Fatalf("meters = %+v", ms)
	}
	if ms[0].UsedPct != 37 || ms[1].UsedPct != 12 || ms[2].UsedPct != 64 {
		t.Errorf("percentages = %v %v %v", ms[0].UsedPct, ms[1].UsedPct, ms[2].UsedPct)
	}
	if !ms[1].ResetsAt.Equal(now.Add(3*time.Hour + 20*time.Minute)) {
		t.Errorf("session reset = %v", ms[1].ResetsAt)
	}
	if len(ds) != 1 || ds[0].Value != "74 / 200" {
		t.Errorf("details = %+v", ds)
	}
}

func TestParseCopilotUsageErrors(t *testing.T) {
	if _, _, err := parseCopilotUsage("nothing useful here", time.Now()); err == nil {
		t.Error("a screen without the plan section must be an error")
	}
	if _, _, err := parseCopilotUsage("Active account/provider usage\n   (loading)", time.Now()); err == nil {
		t.Error("a plan section without rows must be an error")
	}
}

func TestParseCopilotReset(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	cases := map[string]time.Duration{
		"resets in 29 days": 29 * 24 * time.Hour,
		"in 5 hours":        5 * time.Hour,
		"3h 20m":            3*time.Hour + 20*time.Minute,
		"resets in 45 min":  45 * time.Minute,
		"in 1 day 2 hours":  26 * time.Hour,
	}
	for in, want := range cases {
		got, ok := parseCopilotReset(in, now)
		if !ok || !got.Equal(now.Add(want)) {
			t.Errorf("parseCopilotReset(%q) = %v,%v want +%v", in, got, ok, want)
		}
	}
	if _, ok := parseCopilotReset("whenever", now); ok {
		t.Error("garbage must not parse")
	}
}

// The private COPILOT_HOME gets the login names and nothing else: never a token.
func TestCopilotPrivateHomeCopiesOnlyLoginNames(t *testing.T) {
	real := t.TempDir()
	t.Setenv("COPILOT_HOME", real)
	t.Setenv("CLEANUSAGE_HOME", t.TempDir())
	cfg := "// User settings belong in settings.json.\n// This file is managed automatically.\n" +
		`{"firstLaunchAt":"2026-04-06T19:38:00Z","copilotTokens":{"github.com:someone":"SECRET-TOKEN-VALUE"},` +
		`"loggedInUsers":[{"host":"https://github.com","login":"someone"}],"lastLoggedInUser":{"host":"https://github.com","login":"someone"}}`
	if err := os.WriteFile(filepath.Join(real, "config.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	// leftovers from earlier runs must be swept
	priv := filepath.Join(os.Getenv("CLEANUSAGE_HOME"), "cache", "copilot-home")
	os.MkdirAll(filepath.Join(priv, "session-state", "old"), 0o755)
	os.MkdirAll(filepath.Join(priv, "logs"), 0o755)
	os.WriteFile(filepath.Join(priv, "logs", "old.log"), []byte("x"), 0o644)

	home, err := copilotPrivateHome()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(home, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "SECRET") || strings.Contains(string(b), "copilotTokens") || strings.Contains(string(b), "firstLaunchAt") {
		t.Fatalf("the private config leaked more than login names: %s", b)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil || got["loggedInUsers"] == nil || got["lastLoggedInUser"] == nil {
		t.Fatalf("login names missing: %s (%v)", b, err)
	}
	for _, gone := range []string{"session-state", "logs"} {
		if _, err := os.Stat(filepath.Join(home, gone)); err == nil {
			t.Errorf("%s from an earlier run was not swept", gone)
		}
	}
	// and the real home is untouched
	if after, _ := os.ReadFile(filepath.Join(real, "config.json")); string(after) != cfg {
		t.Error("the user's own Copilot config was modified")
	}
}

func TestCopilotPrivateHomeWithoutARealConfig(t *testing.T) {
	t.Setenv("COPILOT_HOME", t.TempDir())
	t.Setenv("CLEANUSAGE_HOME", t.TempDir())
	home, err := copilotPrivateHome()
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "config.json")); strings.TrimSpace(string(b)) != "{}" {
		t.Errorf("expected an empty config, got %s", b)
	}
}
