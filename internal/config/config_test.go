package config

import (
	"os"
	"path/filepath"
	"testing"
)

func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("CLEANUSAGE_HOME", t.TempDir())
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

func TestSaveLoadRoundTrip(t *testing.T) {
	isolate(t)
	c, _ := Load()
	c.RefreshSecs = 600
	c.Display = DisplayRemaining
	c.TimeFormat = TimeBoth
	c.ShowMissing = true
	p := c.Provider("codex")
	p.Enabled = false
	c.SetProvider("codex", p)
	c.ToggleMeter("claude", "seven_day")
	if err := c.Save(); err != nil {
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
	d.ToggleMeter("claude", "seven_day")
	if d.MeterHidden("claude", "seven_day") {
		t.Fatal("second toggle should un-hide")
	}
}

func TestCorruptFileFallsBackToDefaults(t *testing.T) {
	isolate(t)
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte("{ not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err == nil {
		t.Fatal("corrupt file should report an error")
	}
	if c.RefreshSecs != 180 {
		t.Fatal("corrupt file should still give usable defaults")
	}
	if err := c.Save(); err != nil { // and the user can overwrite it
		t.Fatal(err)
	}
	if _, err := Load(); err != nil {
		t.Fatalf("file not repaired: %v", err)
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

func TestResetKeepsPath(t *testing.T) {
	isolate(t)
	c, _ := Load()
	c.RefreshSecs = 60
	c.Reset()
	if c.RefreshSecs != 180 {
		t.Fatal("Reset did not restore defaults")
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(Dir(), "config.json")); err != nil {
		t.Fatal("Reset lost the target path")
	}
}
