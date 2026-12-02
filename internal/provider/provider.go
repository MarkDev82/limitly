// Package provider contains one adapter per supported AI CLI.
//
// Design rule: cleanusage never reads credentials. Every adapter asks the
// vendor's own CLI for the numbers (the CLI authenticates itself), or, for
// Codex, falls back to the rate-limit snapshots Codex writes next to its
// session logs.
package provider

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/MarkDev82/clean_usage/internal/config"
	"github.com/MarkDev82/clean_usage/internal/usage"
)

// Provider is implemented by every supported CLI.
type Provider interface {
	// ID is the stable machine name ("claude", "codex", "agy").
	ID() string
	// Name is the display name.
	Name() string
	// Accent is the provider's identity colour as "#RRGGBB". It is the only
	// colour the panel uses: the frame and the name of the provider's card.
	Accent() string
	// Detect locates the CLI on this machine.
	Detect() (bin string, ok bool)
	// Fetch asks the CLI for fresh numbers. A returned Snapshot with a
	// non-OK Status (logged out, API key...) is a valid answer; error is for
	// infrastructure failures (timeout, unparseable output).
	Fetch(ctx context.Context, bin string) (usage.Snapshot, error)
}

// Throttled is implemented by providers that are expensive to refresh: the
// panel never asks them more often than MinInterval, whatever the user chose.
type Throttled interface {
	MinInterval() time.Duration
}

// All returns the supported providers in display order. Adding a provider is
// one file implementing Provider (plus an entry here).
func All() []Provider {
	return []Provider{&Claude{}, &Codex{}, &Agy{}, &Grok{}, &Copilot{}}
}

// ByID looks a provider up by its ID.
func ByID(id string) Provider {
	for _, p := range All() {
		if p.ID() == id {
			return p
		}
	}
	return nil
}

func exeName(n string) string {
	if runtime.GOOS == "windows" {
		return n + ".exe"
	}
	return n
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

// findBinary resolves a CLI: explicit env override, then PATH, then a list of
// well-known install locations.
func findBinary(envVar string, names []string, extras []string) (string, bool) {
	if v := os.Getenv(envVar); v != "" && fileExists(v) {
		return v, true
	}
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p, true
		}
	}
	for _, e := range extras {
		if e != "" && fileExists(e) {
			return e, true
		}
	}
	return "", false
}

func homeDir() string {
	h, _ := os.UserHomeDir()
	return h
}

// workDir is a neutral, empty directory used as cwd for child CLIs so they do
// not treat the user's project as their workspace.
func workDir() string {
	d := filepath.Join(config.CacheDir(), "work")
	_ = os.MkdirAll(d, 0o755)
	return d
}

func titleCase(s string) string {
	if s == "" {
		return s
	}
	b := []byte(s)
	if b[0] >= 'a' && b[0] <= 'z' {
		b[0] -= 'a' - 'A'
	}
	return string(b)
}
