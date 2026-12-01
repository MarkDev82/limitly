// Package cache persists the latest snapshot of every provider so a fresh
// cleanusage starts with data on screen, and so several running instances
// share the work instead of each spawning the provider CLIs.
//
// One file per provider keeps writers from clobbering each other.
package cache

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/MarkDev82/clean_usage/internal/atomicfile"
	"github.com/MarkDev82/clean_usage/internal/config"
	"github.com/MarkDev82/clean_usage/internal/usage"
)

func path(provider string) string {
	return filepath.Join(config.CacheDir(), "snapshots", provider+".json")
}

// Read returns the cached snapshot of a provider, if any.
func Read(provider string) (usage.Snapshot, bool) {
	b, err := os.ReadFile(path(provider))
	if err != nil {
		return usage.Snapshot{}, false
	}
	var s usage.Snapshot
	if err := json.Unmarshal(b, &s); err != nil || s.Provider != provider {
		return usage.Snapshot{}, false
	}
	return s, true
}

// Write stores a snapshot. Failures are non-fatal for callers.
func Write(s usage.Snapshot) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return atomicfile.Write(path(s.Provider), b, 0o644)
}

// ModTime reports when the cached snapshot file last changed (zero if none).
func ModTime(provider string) time.Time {
	fi, err := os.Stat(path(provider))
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}
