package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("LIMITLY_HOME", t.TempDir())
}

func TestMissingFileGivesDefaults(t *testing.T) {
	isolate(t)
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.RefreshSecs != 180 || c.Display != DisplayUsed || c.TimeFormat != TimeRelative || !c.ShowUpdated || c.ShowMissing {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if p := c.Provider("claude"); !p.Enabled || !p.ShowPlan || !p.ShowReset {
		t.Fatalf("unknown provider should default to everything on: %+v", p)
	}
}

func TestUpdateSavesAndLoadsBack(t *testing.T) {
	isolate(t)
	c, _ := Load()
	err := c.Update(func(c *Config) {
		c.RefreshSecs = 600
		c.Display = DisplayRemaining
		c.TimeFormat = TimeBoth
		c.ShowMissing = true
		p := c.Provider("codex")
		p.Enabled = false
		c.SetProvider("codex", p)
		c.SetMeterHidden("claude", "seven_day", true)
	})
	if err != nil {
		t.Fatal(err)
	}
	d, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if d.RefreshSecs != 600 || d.Display != DisplayRemaining || d.TimeFormat != TimeBoth || !d.ShowMissing {
		t.Fatalf("round trip lost data: %+v", d)
	}
	if d.Provider("codex").Enabled || !d.MeterHidden("claude", "seven_day") || d.MeterHidden("claude", "five_hour") {
		t.Fatalf("provider/meter state lost: %+v", d)
	}
	d.Update(func(c *Config) {
		c.SetMeterHidden("claude", "seven_day", false)
		c.SetMeterHidden("claude", "seven_day", false)
	})
	if d.MeterHidden("claude", "seven_day") {
		t.Fatal("SetMeterHidden(false) should un-hide, and be idempotent")
	}
}

// The bug the user could hit: two panels open, each holding the settings it
// loaded at startup. The second save used to overwrite the first window's change.
func TestTwoWindowsDoNotOverwriteEachOther(t *testing.T) {
	isolate(t)
	w1, _ := Load()
	w2, _ := Load() // both opened with the same (default) settings

	if err := w1.Update(func(c *Config) { p := c.Provider("claude"); p.ShowPlan = false; c.SetProvider("claude", p) }); err != nil {
		t.Fatal(err)
	}
	if err := w2.Update(func(c *Config) { p := c.Provider("codex"); p.ShowReset = false; c.SetProvider("codex", p) }); err != nil {
		t.Fatal(err)
	}

	final, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if final.Provider("claude").ShowPlan {
		t.Error("window 1's change was overwritten by window 2's stale copy")
	}
	if final.Provider("codex").ShowReset {
		t.Error("window 2's change is missing")
	}
	// and window 2's in-memory view now includes window 1's change too
	if w2.Provider("claude").ShowPlan {
		t.Error("window 2 should have merged window 1's change into its own state")
	}
	// window 1 learns about window 2's change on its next Reload
	changed, err := w1.Reload()
	if err != nil || !changed || w1.Provider("codex").ShowReset {
		t.Errorf("Reload: changed=%v err=%v codex.ShowReset=%v", changed, err, w1.Provider("codex").ShowReset)
	}
	if changed, _ := w1.Reload(); changed {
		t.Error("a second Reload with nothing new must report no change")
	}
}

func TestSettersAssignExplicitValues(t *testing.T) {
	isolate(t)
	w1, _ := Load()
	w2, _ := Load()
	// both windows show "plan badge: on" and both users click it off
	off := func(c *Config) { p := c.Provider("claude"); p.ShowPlan = false; c.SetProvider("claude", p) }
	w1.Update(off)
	w2.Update(off)
	if f, _ := Load(); f.Provider("claude").ShowPlan {
		t.Fatal("two 'turn it off' clicks must end with it off, not flip back on")
	}
}

func TestCorruptFileIsKeptAndDefaultsUsed(t *testing.T) {
	isolate(t)
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte("{ not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if !errors.Is(err, ErrCorrupt) {
		t.Fatalf("err = %v, want ErrCorrupt", err)
	}
	if !strings.Contains(err.Error(), "config.json.bad") {
		t.Errorf("the message should say where the old file went: %v", err)
	}
	if c.RefreshSecs != 180 {
		t.Fatal("corrupt file should still give usable defaults")
	}
	if b, rerr := os.ReadFile(Path() + ".bad"); rerr != nil || string(b) != "{ not json" {
		t.Fatalf("the unreadable file was not kept: %q %v", b, rerr)
	}
	if err := c.Update(func(c *Config) { c.RefreshSecs = 60 }); err != nil {
		t.Fatal(err)
	}
	if d, err := Load(); err != nil || d.RefreshSecs != 60 {
		t.Fatalf("file not repaired: %+v %v", d, err)
	}
}

func TestFileDamagedWhileRunningFallsBackToMemory(t *testing.T) {
	isolate(t)
	c, _ := Load()
	c.Update(func(c *Config) { c.RefreshSecs = 300 })
	os.WriteFile(Path(), []byte("garbage"), 0o644) // someone breaks it behind our back
	if err := c.Update(func(c *Config) { c.ShowMissing = true }); err != nil {
		t.Fatal(err)
	}
	d, err := Load()
	if err != nil || d.RefreshSecs != 300 || !d.ShowMissing {
		t.Fatalf("this window's state should have been written back: %+v %v", d, err)
	}
	if _, err := os.Stat(Path() + ".bad"); err != nil {
		t.Error("the damaged file should have been kept")
	}
}

func TestInvalidValuesAreNormalised(t *testing.T) {
	isolate(t)
	os.MkdirAll(Dir(), 0o755)
	os.WriteFile(Path(), []byte(`{"refreshSeconds":7,"display":"weird","timeFormat":"x","providers":null}`), 0o644)
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.RefreshSecs != 180 || c.Display != DisplayUsed || c.TimeFormat != TimeRelative || c.Providers == nil {
		t.Fatalf("not normalised: %+v", c)
	}
}

func TestPartialProviderEntryKeepsOtherDefaults(t *testing.T) {
	isolate(t)
	os.MkdirAll(Dir(), 0o755)
	os.WriteFile(Path(), []byte(`{"providers":{"claude":{"enabled":false}}}`), 0o644)
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	p := c.Provider("claude")
	if p.Enabled || !p.ShowPlan || !p.ShowReset {
		t.Fatalf("hand-written partial entry should only change what it names: %+v", p)
	}
}

func TestByteOrderMarkIsTolerated(t *testing.T) {
	isolate(t)
	os.MkdirAll(Dir(), 0o755)
	os.WriteFile(Path(), append([]byte("\xef\xbb\xbf"), []byte(`{"refreshSeconds":600}`)...), 0o644)
	c, err := Load()
	if err != nil || c.RefreshSecs != 600 {
		t.Fatalf("BOM broke loading: %+v %v", c, err)
	}
}

// The tool used to be called cleanusage: its settings come along, once.
func TestSettingsOfTheOldNameAreMigratedOnce(t *testing.T) {
	isolate(t)
	old := legacyPath()
	os.MkdirAll(filepath.Dir(old), 0o755)
	os.WriteFile(old, []byte(`{"refreshSeconds":60,"showMissing":true,"providers":{"agy":{"enabled":false}}}`), 0o644)

	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.RefreshSecs != 60 || !c.ShowMissing || c.Provider("agy").Enabled {
		t.Fatalf("the old settings were not carried over: %+v", c)
	}
	if _, err := os.Stat(Path()); err != nil {
		t.Fatal("the migrated settings were not written under the new name")
	}
	if _, err := os.Stat(old); err != nil {
		t.Error("the old file must be left alone")
	}
	// later changes live under the new name; the old file never overrides them
	c.Update(func(c *Config) { c.RefreshSecs = 300 })
	os.WriteFile(old, []byte(`{"refreshSeconds":900}`), 0o644)
	if d, _ := Load(); d.RefreshSecs != 300 {
		t.Fatalf("the old file overrode the new one: %d", d.RefreshSecs)
	}
}

func TestBrokenOldSettingsAreNotMigrated(t *testing.T) {
	isolate(t)
	old := legacyPath()
	os.MkdirAll(filepath.Dir(old), 0o755)
	os.WriteFile(old, []byte("{ nope"), 0o644)
	c, err := Load()
	if err != nil || c.RefreshSecs != 180 {
		t.Fatalf("expected clean defaults, got %+v %v", c, err)
	}
	if _, err := os.Stat(Path()); err == nil {
		t.Error("a broken file must not be copied over")
	}
}

func TestResetKeepsPath(t *testing.T) {
	isolate(t)
	c, _ := Load()
	c.Update(func(c *Config) { c.RefreshSecs = 60 })
	if err := c.Update(func(c *Config) { c.Reset() }); err != nil {
		t.Fatal(err)
	}
	if c.RefreshSecs != 180 {
		t.Fatal("Reset did not restore defaults")
	}
	if _, err := os.Stat(filepath.Join(Dir(), "config.json")); err != nil {
		t.Fatal("Reset lost the target path")
	}
	if d, _ := Load(); d.RefreshSecs != 180 {
		t.Fatal("the reset was not written")
	}
}

func TestUpdateReportsAFailedSaveButKeepsTheChangeInMemory(t *testing.T) {
	isolate(t)
	c, _ := Load()
	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, []byte("x"), 0o644)
	c.path = filepath.Join(blocker, "config.json") // a path that can never be written
	err := c.Update(func(c *Config) { c.RefreshSecs = 600 })
	if err == nil {
		t.Fatal("expected the save to fail")
	}
	if c.RefreshSecs != 600 {
		t.Fatal("the UI must keep showing what the user asked for")
	}
}

func TestUpdateModeDefaultsAndNormalises(t *testing.T) {
	isolate(t)
	if c, _ := Load(); c.UpdateMode != UpdateAuto {
		t.Fatalf("default %q", c.UpdateMode)
	}
	for in, want := range map[string]string{`"bogus"`: UpdateAuto, `"off"`: UpdateOff, `"notify"`: UpdateNotify} {
		c, err := readFileBytes([]byte(`{"update":` + in + `}`))
		if err != nil || c.UpdateMode != want {
			t.Errorf("%s -> %q (%v)", in, c.UpdateMode, err)
		}
	}
}

func TestUnknownKeysSurviveSave(t *testing.T) {
	isolate(t)
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	src := `{"future":{"a":1},"refreshSeconds":120,"providers":{"claude":{"enabled":true,"tokens":false,"zzz":[1,2]}}}`
	if err := os.WriteFile(Path(), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Update(func(c *Config) {
		p := c.Provider("claude")
		p.ShowPlan = false
		c.SetProvider("claude", p)
	}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(Path())
	got := string(b)
	for _, want := range []string{`"future"`, `"tokens": false`, `"zzz"`, `"showPlan": false`} {
		if !strings.Contains(got, want) {
			t.Errorf("saved file lost %s:\n%s", want, got)
		}
	}
	c.Reset()
	if c.extra == nil {
		t.Error("Reset must keep unknown top-level keys")
	}
}

func TestFreshInstallDefaults(t *testing.T) {
	t.Setenv("LIMITLY_HOME", t.TempDir())
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !c.RecordHistory || !c.TrackTokens || c.HistoryDays != 365 {
		t.Fatalf("defaults: record=%v tokens=%v days=%d", c.RecordHistory, c.TrackTokens, c.HistoryDays)
	}
	if !c.Provider("claude").Tokens {
		t.Fatal("a provider counts tokens by default")
	}
}

func TestHistoryDaysNormalises(t *testing.T) {
	for _, tc := range []struct{ in, want int }{{30, 30}, {90, 90}, {365, 365}, {0, 0}, {7, 365}, {-1, 365}, {1000, 365}} {
		c := Default()
		c.HistoryDays = tc.in
		c.normalise()
		if c.HistoryDays != tc.want {
			t.Errorf("historyDays %d → %d, want %d", tc.in, c.HistoryDays, tc.want)
		}
	}
}

func TestOldConfigWithoutNewKeysKeepsTheDefaults(t *testing.T) {
	c, err := readFileBytes([]byte(`{"display":"remaining","providers":{"claude":{"enabled":false}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !c.RecordHistory || !c.TrackTokens || c.HistoryDays != 365 || !c.Provider("claude").Tokens {
		t.Fatalf("missing keys must read as the defaults: %+v", c)
	}
	if c.Provider("claude").Enabled {
		t.Fatal("explicit values still win")
	}
}

func TestDataDirPerPlatform(t *testing.T) {
	t.Setenv("LIMITLY_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	if got := dataDirFor("linux"); !strings.HasSuffix(filepath.ToSlash(got), ".local/state/limitly") {
		t.Errorf("linux: %s", got)
	}
	if got := dataDirFor("darwin"); !strings.HasSuffix(filepath.ToSlash(got), "Library/Application Support/limitly") {
		t.Errorf("darwin: %s", got)
	}
	if got := dataDirFor("windows"); !strings.HasSuffix(filepath.ToSlash(got), "limitly/data") {
		t.Errorf("windows: %s", got)
	}
	t.Setenv("XDG_STATE_HOME", filepath.Join(t.TempDir(), "state"))
	if got := dataDirFor("linux"); filepath.Base(got) != "limitly" || !strings.Contains(got, "state") {
		t.Errorf("xdg: %s", got)
	}
	t.Setenv("LIMITLY_HOME", filepath.Join(t.TempDir(), "h"))
	if got := DataDir(); filepath.Base(got) != "data" {
		t.Errorf("LIMITLY_HOME: %s", got)
	}
}
