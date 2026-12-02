package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MarkDev82/clean_usage/internal/config"
)

// panel opens a second "window": a model whose settings were loaded from disk,
// exactly as `cleanusage` does at startup.
func panel(t *testing.T) *model {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	m := newModel("test", cfg, fixtureDets())
	for id, s := range fixtureSnaps() {
		m.snaps[id] = s
	}
	m.now = fixedNow
	m.w, m.h = 110, 44
	m.clamp()
	return m
}

func isolated(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("CLEANUSAGE_HOME", home)
	return home
}

func settingsFile(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(config.Path())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSettingsSurviveClosingTheTerminal(t *testing.T) {
	home := isolated(t)
	w := panel(t)
	selectRow(t, w, "Plan badge", 1)            // Claude
	press(w, "space")                           // off
	selectRow(t, w, "Meter: Weekly", 1)         // Claude
	press(w, "space")                           // hidden
	selectRow(t, w, "Show on the dashboard", 3) // Antigravity
	press(w, "space")                           // off
	selectRow(t, w, "Show values as", 1)
	press(w, "right") // left
	// the terminal is closed here: no quit, no flush, the process just disappears

	reopened := panel(t)
	if reopened.cfg.Provider("claude").ShowPlan {
		t.Error("plan badge came back")
	}
	if !reopened.cfg.MeterHidden("claude", "seven_day") {
		t.Error("hidden meter came back")
	}
	if reopened.cfg.Provider("agy").Enabled {
		t.Error("hidden provider came back")
	}
	if reopened.cfg.Display != config.DisplayRemaining {
		t.Error("display mode was not remembered")
	}
	out := plain(reopened)
	if strings.Contains(out, "Antigravity") || strings.Contains(out, "92%") || !strings.Contains(out, "⇅ left") {
		t.Errorf("the reopened panel does not look like the saved settings:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(home, "config", "config.json")); err != nil {
		t.Fatal("no settings file on disk")
	}
}

// The user keeps several terminals open: a change made in one window must not
// be erased when another, older window saves something else.
func TestTwoOpenPanelsKeepEachOthersChanges(t *testing.T) {
	isolated(t)
	a := panel(t)
	b := panel(t) // opened with the same (default) settings

	selectRow(t, a, "Plan badge", 1) // window A hides Claude's plan badge
	press(a, "space")
	selectRow(t, b, "Reset timers", 2) // window B (still showing the old settings) switches off Codex's reset timers
	press(b, "space")

	disk := settingsFile(t)
	if !strings.Contains(disk, `"showPlan": false`) || !strings.Contains(disk, `"showReset": false`) {
		t.Fatalf("both changes must be on disk:\n%s", disk)
	}
	if b.cfg.Provider("claude").ShowPlan {
		t.Error("window B should already show A's change")
	}
	// window A notices B's change by itself, within a couple of ticks
	for i := 0; i < 2; i++ {
		a.Update(tickMsg(time.Now()))
	}
	if a.cfg.Provider("codex").ShowReset {
		t.Error("window A did not pick up B's change")
	}
	if !strings.Contains(a.toast, "another window") {
		t.Errorf("A should say where the change came from, toast = %q", a.toast)
	}
	// and a later click in A on a different setting still keeps B's change
	selectRow(t, a, "Reset timers", 1)
	press(a, "space")
	if disk := settingsFile(t); !strings.Contains(disk, `"codex"`) || strings.Count(disk, `"showReset": false`) != 2 {
		t.Fatalf("settings lost along the way:\n%s", disk)
	}
}

func TestClickingTheSameOffSwitchInTwoWindowsEndsOff(t *testing.T) {
	isolated(t)
	a, b := panel(t), panel(t)
	for _, w := range []*model{a, b} {
		selectRow(t, w, "Plan badge", 1)
		press(w, "space") // both users see "on" and click it off
	}
	if panel(t).cfg.Provider("claude").ShowPlan {
		t.Fatal("two clicks on an 'on' switch must end with it off, not flipped back on")
	}
}

func TestSavedConfirmationAndAutosaveHintAreVisible(t *testing.T) {
	isolated(t)
	m := panel(t)
	selectRow(t, m, "Plan badge", 1)
	if out := plain(m); !strings.Contains(out, "changes are saved automatically") {
		t.Errorf("Settings should say its changes are saved automatically:\n%s", out)
	}
	press(m, "space")
	if out := plain(m); !strings.Contains(out, "✓ saved") {
		t.Errorf("a change should be confirmed:\n%s", out)
	}
	m.toast = ""
	m.w = 260
	m.clamp()
	if out := plain(m); !strings.Contains(out, "config.json") {
		t.Errorf("a very wide Settings footer should show where the file lives:\n%s", out)
	}
	m.w = 60
	m.clamp()
	if out := plain(m); !strings.Contains(out, "changes are saved") {
		t.Errorf("even a narrow window keeps the reassurance in the section title:\n%s", out)
	}
}

func TestSavingFailureIsRetriedAndFlushedOnQuit(t *testing.T) {
	// settings dir that cannot be created: its parent is a regular file
	base := t.TempDir()
	home := filepath.Join(base, "blocked")
	if err := os.WriteFile(home, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLEANUSAGE_HOME", home)
	cfg, _ := config.Load()
	m := newModel("test", cfg, fixtureDets())
	m.now = fixedNow
	m.w, m.h = 110, 44
	for id, s := range fixtureSnaps() {
		m.snaps[id] = s
	}

	selectRow(t, m, "Plan badge", 1)
	press(m, "space")
	if len(m.pending) != 1 || !strings.Contains(m.toast, "couldn't save") {
		t.Fatalf("a failed save must be remembered and reported: pending=%d toast=%q", len(m.pending), m.toast)
	}
	if m.cfg.Provider("claude").ShowPlan {
		t.Fatal("the UI must keep showing the change the user asked for")
	}

	// the obstacle goes away; the next retry tick writes the setting
	os.Remove(home)
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5 && len(m.pending) > 0; i++ {
		m.Update(tickMsg(time.Now()))
	}
	if len(m.pending) != 0 {
		t.Fatal("the failed save was never retried")
	}
	if disk := settingsFile(t); !strings.Contains(disk, `"showPlan": false`) {
		t.Fatalf("retry did not reach the disk:\n%s", disk)
	}

	// and a change that is still pending when the user quits is flushed
	os.RemoveAll(home)
	os.WriteFile(home, []byte("x"), 0o644)
	selectRow(t, m, "Reset timers", 1)
	press(m, "space")
	if len(m.pending) != 1 {
		t.Fatal("setup: expected a pending change")
	}
	os.Remove(home)
	os.MkdirAll(home, 0o755)
	press(m, "q")
	if disk := settingsFile(t); !strings.Contains(disk, `"showReset": false`) {
		t.Fatalf("quitting must flush pending settings:\n%s", disk)
	}
}

func TestUnreadableSettingsFileIsKeptAndTheUserIsTold(t *testing.T) {
	home := isolated(t)
	if err := os.MkdirAll(filepath.Join(home, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	bad := []byte("{ definitely not json")
	os.WriteFile(filepath.Join(home, "config", "config.json"), bad, 0o644)
	_, err := config.Load()
	if err == nil || !strings.Contains(err.Error(), "unreadable") {
		t.Fatalf("Load must report the problem, got %v", err)
	}
	if b, rerr := os.ReadFile(filepath.Join(home, "config", "config.json.bad")); rerr != nil || string(b) != string(bad) {
		t.Fatal("the unreadable file must be kept, not overwritten")
	}
}
