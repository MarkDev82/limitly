package cache

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/MarkDev82/clean_usage/internal/config"
	"github.com/MarkDev82/clean_usage/internal/usage"
)

func TestRoundTripAndMissing(t *testing.T) {
	t.Setenv("CLEANUSAGE_HOME", t.TempDir())
	if _, ok := Read("claude"); ok {
		t.Fatal("empty cache should miss")
	}
	if !ModTime("claude").IsZero() {
		t.Fatal("no file, no mtime")
	}
	reset := time.Date(2026, 12, 4, 22, 0, 0, 0, time.UTC)
	in := usage.Snapshot{Provider: "claude", Plan: "Pro", Status: usage.StatusOK, FetchedAt: time.Now().Truncate(time.Second),
		Meters: []usage.Meter{{ID: "five_hour", Label: "Session (5h)", UsedPct: 19.5, ResetsAt: &reset, WindowMins: 300}}}
	if err := Write(in); err != nil {
		t.Fatal(err)
	}
	out, ok := Read("claude")
	if !ok || out.Plan != "Pro" || len(out.Meters) != 1 || out.Meters[0].UsedPct != 19.5 || !out.Meters[0].ResetsAt.Equal(reset) {
		t.Fatalf("round trip failed: %+v ok=%v", out, ok)
	}
	if ModTime("claude").IsZero() {
		t.Fatal("mtime missing after write")
	}
	if _, ok := Read("codex"); ok {
		t.Fatal("providers must not share files")
	}
}

func TestCorruptOrMismatchedFilesAreIgnored(t *testing.T) {
	t.Setenv("CLEANUSAGE_HOME", t.TempDir())
	p := filepath.Join(config.CacheDir(), "snapshots", "claude.json")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("garbage"), 0o644)
	if _, ok := Read("claude"); ok {
		t.Fatal("garbage should be ignored")
	}
	os.WriteFile(p, []byte(`{"provider":"codex","status":"ok"}`), 0o644)
	if _, ok := Read("claude"); ok {
		t.Fatal("a snapshot for another provider must be ignored")
	}
}
