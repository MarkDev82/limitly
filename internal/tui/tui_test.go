package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkDev82/clean_usage/internal/config"
	"github.com/MarkDev82/clean_usage/internal/engine"
	"github.com/MarkDev82/clean_usage/internal/usage"
)

type fakeProv struct{ id, name string }

// testAccents are the identity colours of the fake providers.
var testAccents = map[string]string{"claude": "#D97757", "codex": "#10A37F", "agy": "#60A5FA"}

func (f fakeProv) ID() string             { return f.id }
func (f fakeProv) Name() string           { return f.name }
func (f fakeProv) Accent() string         { return testAccents[f.id] }
func (f fakeProv) Detect() (string, bool) { return "/fake/" + f.id, true }
func (f fakeProv) Fetch(context.Context, string) (usage.Snapshot, error) {
	return usage.Snapshot{}, nil
}

var fixedNow = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func at(d time.Duration) *time.Time { t := fixedNow.Add(d); return &t }

func fixtureDets() []engine.Detected {
	return []engine.Detected{
		{Provider: fakeProv{"claude", "Claude Code"}, Bin: "/fake/claude", Found: true},
		{Provider: fakeProv{"codex", "Codex"}, Bin: "/fake/codex", Found: true},
		{Provider: fakeProv{"agy", "Antigravity"}, Bin: "/fake/agy", Found: true},
	}
}

// fixtureSnaps builds fresh snapshots on every call (tests mutate them).
func fixtureSnaps() map[string]usage.Snapshot {
	return map[string]usage.Snapshot{
		"claude": {Provider: "claude", Plan: "Pro", Status: usage.StatusOK, FetchedAt: fixedNow.Add(-time.Minute),
			Meters: []usage.Meter{
				{ID: "five_hour", Label: "Session (5h)", UsedPct: 19, ResetsAt: at(3 * time.Hour), WindowMins: 300},
				{ID: "seven_day", Label: "Weekly", UsedPct: 92, ResetsAt: at(60 * time.Hour), WindowMins: 10080},
			}},
		"codex": {Provider: "codex", Plan: "Go", Status: usage.StatusOK, FetchedAt: fixedNow.Add(-2 * time.Minute),
			Meters:  []usage.Meter{{ID: "codex:primary", Label: "Monthly", UsedPct: 35, ResetsAt: at(700 * time.Hour), WindowMins: 43200}},
			Details: []usage.Detail{{Label: "Reset credits", Value: "3 available"}}},
		"agy": {Provider: "agy", Status: usage.StatusOK, FetchedAt: fixedNow.Add(-3 * time.Minute),
			Meters: []usage.Meter{
				{ID: "g5", Label: "Gemini · 5h", Group: "Gemini", UsedPct: 20, ResetsAt: at(2 * time.Hour)},
				{ID: "gw", Label: "Gemini · Weekly", Group: "Gemini", UsedPct: 5, ResetsAt: at(150 * time.Hour)},
				{ID: "t5", Label: "Claude & GPT · 5h", Group: "Claude & GPT", UsedPct: 0},
				{ID: "tw", Label: "Claude & GPT · Weekly", Group: "Claude & GPT", UsedPct: 0},
			}},
	}
}

func fixture(t *testing.T) *model {
	t.Helper()
	t.Setenv("CLEANUSAGE_HOME", t.TempDir())
	m := newModel("test", config.Default(), fixtureDets())
	m.now = fixedNow
	for id, s := range fixtureSnaps() {
		m.snaps[id] = s
	}
	m.w, m.h = 100, 30
	m.clamp()
	return m
}

func plain(m *model) string {
	lines, _ := m.screen()
	return ansi.Strip(strings.Join(lines, "\n"))
}

func key(name string) tea.KeyPressMsg {
	switch name {
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "end":
		return tea.KeyPressMsg{Code: tea.KeyEnd}
	default:
		r := []rune(name)[0]
		return tea.KeyPressMsg{Code: r, Text: name}
	}
}

func press(m *model, names ...string) {
	for _, n := range names {
		m.Update(key(n))
	}
}

func click(m *model, x, y int) {
	m.Update(tea.MouseClickMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}))
}

func TestFramesFitEverySize(t *testing.T) {
	m := fixture(t)
	for _, settings := range []bool{false, true} {
		m.tab = tabUsage
		if settings {
			m.tab = tabSettings
		}
		for w := 20; w <= 150; w += 7 {
			for h := 4; h <= 44; h += 5 {
				m.w, m.h = w, h
				m.clamp()
				lines, hits := m.screen()
				if w >= minW && h >= minH && len(lines) != h {
					t.Fatalf("tab=%d %dx%d: %d lines, want %d", m.tab, w, h, len(lines), h)
				}
				for i, l := range lines {
					if got := width(l); got > w {
						t.Fatalf("tab=%d %dx%d line %d is %d cols wide: %q", m.tab, w, h, i, got, ansi.Strip(l))
					}
				}
				for _, ht := range hits {
					if ht.y < 0 || ht.y >= h || ht.x0 < 0 || ht.x1 > w+1 {
						t.Fatalf("tab=%d %dx%d hit out of bounds: %+v", m.tab, w, h, ht)
					}
				}
			}
		}
	}
}

func TestUsageShowsDataAndPlan(t *testing.T) {
	out := plain(fixture(t))
	for _, want := range []string{"Claude Code", "Pro", "Session (5h)", "19%", "92%", "↻ 3h 00m", "Monthly", "35%", "Reset credits", "3 available",
		"Gemini · 5h", "Claude & GPT · Weekly", "idle", "updated 1m ago"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestDisplayRemainingAndKey(t *testing.T) {
	m := fixture(t)
	press(m, "v")
	if m.cfg.Display != config.DisplayRemaining {
		t.Fatalf("display = %q", m.cfg.Display)
	}
	out := plain(m)
	if !strings.Contains(out, "81%") || !strings.Contains(out, "⇅ left") {
		t.Errorf("remaining mode not rendered:\n%s", out)
	}
}

func TestTabsByKeyAndMouse(t *testing.T) {
	m := fixture(t)
	press(m, "tab")
	if m.tab != tabSettings {
		t.Fatal("tab key should open settings")
	}
	press(m, "tab")
	if m.tab != tabUsage {
		t.Fatal("tab key should return to usage")
	}
	_, hits := m.screen()
	var settingsHit *hit
	for i := range hits {
		if hits[i].kind == hitTabSettings {
			settingsHit = &hits[i]
		}
	}
	if settingsHit == nil {
		t.Fatal("no settings tab hit")
	}
	click(m, settingsHit.x0+1, settingsHit.y)
	if m.tab != tabSettings {
		t.Fatal("clicking the Settings tab should open it")
	}
	_, hits = m.screen()
	for _, h := range hits {
		if h.kind == hitTabUsage {
			click(m, h.x0, h.y)
		}
	}
	if m.tab != tabUsage {
		t.Fatal("clicking the Usage tab should return")
	}
}

func TestQuit(t *testing.T) {
	m := fixture(t)
	_, cmd := m.Update(key("q"))
	if cmd == nil {
		t.Fatal("q should quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("q produced %T, want tea.QuitMsg", cmd())
	}
}

// selectRow walks the settings selection to the row with the given label.
func selectRow(t *testing.T, m *model, label string, occurrence int) {
	t.Helper()
	m.tab = tabSettings
	rows := m.settingsRows()
	seen := 0
	for i, r := range rows {
		if r.label == label && r.selectable() {
			seen++
			if seen == occurrence {
				m.sel = i
				m.ensureVisible()
				return
			}
		}
	}
	t.Fatalf("settings row %q (#%d) not found", label, occurrence)
}

func TestSettingsToggleProviderByKeyboardAndPersist(t *testing.T) {
	m := fixture(t)
	selectRow(t, m, "Show on the dashboard", 1) // Claude Code
	press(m, "space")
	if m.cfg.Provider("claude").Enabled {
		t.Fatal("space should have disabled Claude")
	}
	m.tab = tabUsage
	if out := plain(m); strings.Contains(out, "Claude Code") {
		t.Errorf("hidden provider still drawn:\n%s", out)
	}
	// persisted?
	again, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if again.Provider("claude").Enabled {
		t.Error("setting was not saved to disk")
	}
	// ←/→ set the toggle explicitly
	selectRow(t, m, "Show on the dashboard", 1)
	press(m, "right")
	if !m.cfg.Provider("claude").Enabled {
		t.Error("→ should switch the toggle on")
	}
	press(m, "left")
	if m.cfg.Provider("claude").Enabled {
		t.Error("← should switch the toggle off")
	}
}

func TestSettingsMouseClickToggle(t *testing.T) {
	m := fixture(t)
	m.tab = tabSettings
	selectRow(t, m, "Plan badge", 1)
	_, hits := m.screen()
	var target *hit
	for i := range hits {
		if hits[i].kind == hitRow && hits[i].arg == m.sel {
			target = &hits[i]
		}
	}
	if target == nil {
		t.Fatal("selected row has no hit region")
	}
	before := m.cfg.Provider("claude").ShowPlan
	click(m, target.x0+3, target.y)
	if m.cfg.Provider("claude").ShowPlan == before {
		t.Error("clicking a toggle row should flip it")
	}
}

func TestSettingsChoiceCycles(t *testing.T) {
	m := fixture(t)
	selectRow(t, m, "Refresh every", 1)
	if m.cfg.RefreshSecs != 180 {
		t.Fatalf("default refresh = %d", m.cfg.RefreshSecs)
	}
	press(m, "right")
	if m.cfg.RefreshSecs != 300 {
		t.Errorf("→ should step to 300s, got %d", m.cfg.RefreshSecs)
	}
	press(m, "left", "left")
	if m.cfg.RefreshSecs != 120 {
		t.Errorf("← ← should step back to 120s, got %d", m.cfg.RefreshSecs)
	}
	selectRow(t, m, "Reset time", 1)
	press(m, "enter")
	if m.cfg.TimeFormat != config.TimeAbsolute {
		t.Errorf("enter should cycle reset time format, got %q", m.cfg.TimeFormat)
	}
	m.tab = tabUsage
	if out := plain(m); !strings.Contains(out, "↻ 15:00") && !strings.Contains(out, "↻ ") {
		t.Errorf("absolute reset time not rendered:\n%s", out)
	}
}

func TestHideMeter(t *testing.T) {
	m := fixture(t)
	selectRow(t, m, "Meter: Weekly", 1)
	press(m, "space")
	m.tab = tabUsage
	out := plain(m)
	if strings.Contains(out, "92%") {
		t.Errorf("hidden meter still drawn:\n%s", out)
	}
	if !strings.Contains(out, "19%") {
		t.Errorf("the other meter disappeared:\n%s", out)
	}
}

func TestScrollingSmallWindow(t *testing.T) {
	m := fixture(t)
	m.w, m.h = 60, 12
	m.clamp()
	first := plain(m)
	press(m, "down", "down", "down", "down")
	if m.scroll == 0 {
		t.Fatal("down should scroll")
	}
	if plain(m) == first {
		t.Fatal("scrolling did not change the frame")
	}
	press(m, "end")
	last := plain(m)
	if !strings.Contains(last, "Claude & GPT · Weekly") {
		t.Errorf("end should reveal the last card:\n%s", last)
	}
	m.Update(tea.MouseWheelMsg(tea.Mouse{Button: tea.MouseWheelUp}))
	if m.scroll >= 1<<19 {
		t.Error("wheel up did not move")
	}
}

func TestRolledOverWindowShowsZero(t *testing.T) {
	m := fixture(t)
	s := m.snaps["claude"]
	s.Meters[0].ResetsAt = at(-time.Minute)
	m.snaps["claude"] = s
	out := plain(m)
	if !strings.Contains(out, "window reset") {
		t.Errorf("rolled-over window not flagged:\n%s", out)
	}
}

func TestStatesWithoutData(t *testing.T) {
	m := fixture(t)
	m.snaps["claude"] = usage.Snapshot{Provider: "claude", Status: usage.StatusLoggedOut, Message: "Not signed in. Run `claude` and use /login."}
	m.snaps["codex"] = usage.Snapshot{Provider: "codex", Status: usage.StatusError, Message: "codex: boom"}
	delete(m.snaps, "agy")
	m.inflight["agy"] = true
	out := plain(m)
	for _, want := range []string{"Not signed in", "codex: boom", "press r to retry", "reading limits"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestNotInstalledOnlyWhenAsked(t *testing.T) {
	m := fixture(t)
	m.dets[2].Found = false
	m.snaps["agy"] = usage.Snapshot{Provider: "agy", Status: usage.StatusNotInstalled}
	if out := plain(m); strings.Contains(out, "Antigravity") {
		t.Errorf("uninstalled tool should be hidden by default:\n%s", out)
	}
	m.cfg.ShowMissing = true
	if out := plain(m); !strings.Contains(out, "Not installed") {
		t.Errorf("ShowMissing should draw a placeholder card:\n%s", out)
	}
}

func TestEmptyStateWhenNothingDetected(t *testing.T) {
	m := fixture(t)
	for i := range m.dets {
		m.dets[i].Found = false
	}
	if out := plain(m); !strings.Contains(out, "No supported CLI") {
		t.Errorf("no empty state:\n%s", out)
	}
}

func TestBarPrecision(t *testing.T) {
	cases := []struct {
		pct  float64
		w    int
		want string
	}{
		{0, 10, "░░░░░░░░░░"},
		{100, 10, "██████████"},
		{50, 10, "█████░░░░░"},
		{25, 8, "██░░░░░░"},
		{0.2, 10, "▏░░░░░░░░░"}, // never invisible
		{12.5, 8, "█░░░░░░░"},
		{6.25, 8, "▌░░░░░░░"},
	}
	for _, c := range cases {
		if got := ansi.Strip(bar(c.w, c.pct, nil)); got != c.want {
			t.Errorf("bar(%d, %v) = %q want %q", c.w, c.pct, got, c.want)
		}
	}
}
