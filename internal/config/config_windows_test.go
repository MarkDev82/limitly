//go:build windows

package config

import (
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// hold opens path with no sharing at all (like an antivirus scan or another
// process mid-rename) and lets go after d.
func hold(t *testing.T, path string, d time.Duration) {
	t.Helper()
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	go func() { time.Sleep(d); windows.CloseHandle(h) }()
}

// A reader that races another window must not make this window save its stale
// copy over the other window's change.
func TestBrieflyLockedFileStillMergesInsteadOfOverwriting(t *testing.T) {
	isolate(t)
	w1, _ := Load()
	w2, _ := Load() // opened with the same defaults
	if err := w1.Update(func(c *Config) { p := c.Provider("claude"); p.ShowPlan = false; c.SetProvider("claude", p) }); err != nil {
		t.Fatal(err)
	}

	hold(t, Path(), 250*time.Millisecond)
	err := w2.Update(func(c *Config) { p := c.Provider("codex"); p.ShowReset = false; c.SetProvider("codex", p) })
	if err != nil {
		t.Fatalf("a briefly locked file must be waited for, not reported: %v", err)
	}
	final, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if final.Provider("claude").ShowPlan {
		t.Error("window 1's change was lost: window 2 wrote its stale copy while the file was locked")
	}
	if final.Provider("codex").ShowReset {
		t.Error("window 2's own change is missing")
	}
}

func TestStuckLockedFileIsNeverOverwritten(t *testing.T) {
	if testing.Short() {
		t.Skip("waits out the read retry window")
	}
	isolate(t)
	w1, _ := Load()
	w2, _ := Load()
	if err := w1.Update(func(c *Config) { p := c.Provider("claude"); p.ShowPlan = false; c.SetProvider("claude", p) }); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(Path())

	hold(t, Path(), 2500*time.Millisecond) // longer than the read retry window
	err := w2.Update(func(c *Config) { p := c.Provider("codex"); p.ShowReset = false; c.SetProvider("codex", p) })
	if err == nil {
		t.Fatal("expected an error: the file could not be read, so nothing may be written")
	}
	if w2.Provider("codex").ShowReset {
		t.Error("the change must still show in this window's memory")
	}
	time.Sleep(2700 * time.Millisecond) // let the lock go before reading the file ourselves
	after, _ := os.ReadFile(Path())
	if string(before) != string(after) {
		t.Fatalf("the file was overwritten while it could not be read:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	// once the file is readable again, retrying merges both changes
	if err := w2.Update(func(c *Config) { p := c.Provider("codex"); p.ShowReset = false; c.SetProvider("codex", p) }); err != nil {
		t.Fatal(err)
	}
	if final, _ := Load(); final.Provider("claude").ShowPlan || final.Provider("codex").ShowReset {
		t.Fatalf("both changes should be on disk after the retry: %+v", final.Providers)
	}
}
