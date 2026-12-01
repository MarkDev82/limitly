// Package engine glues providers, cache and config together without any UI
// dependency, so the TUI and the non-interactive commands (--json, doctor)
// share exactly the same behaviour.
package engine

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/MarkDev82/clean_usage/internal/cache"
	"github.com/MarkDev82/clean_usage/internal/provider"
	"github.com/MarkDev82/clean_usage/internal/usage"
)

// Detected is a provider plus where its CLI lives (empty when missing).
type Detected struct {
	Provider provider.Provider
	Bin      string
	Found    bool
}

// DetectAll resolves every supported provider on this machine.
func DetectAll() []Detected {
	ps := provider.All()
	out := make([]Detected, len(ps))
	for i, p := range ps {
		bin, ok := p.Detect()
		out[i] = Detected{Provider: p, Bin: bin, Found: ok}
	}
	return out
}

// Fetch refreshes one provider. It never returns an error: failures become a
// snapshot, and the last good data (prev) is kept visible with a warning.
func Fetch(ctx context.Context, d Detected, prev *usage.Snapshot) usage.Snapshot {
	id := d.Provider.ID()
	if !d.Found {
		return usage.Snapshot{Provider: id, Status: usage.StatusNotInstalled, FetchedAt: time.Now()}
	}
	snap, err := d.Provider.Fetch(ctx, d.Bin)
	if err != nil {
		msg := oneLine(err.Error(), 140)
		if prev != nil && prev.HasData() {
			keep := *prev
			keep.Warning = msg
			return keep
		}
		return usage.Snapshot{Provider: id, Status: usage.StatusError, Message: msg, FetchedAt: time.Now()}
	}
	snap.Provider = id
	if snap.FetchedAt.IsZero() {
		snap.FetchedAt = time.Now()
	}
	return snap
}

// FetchAll refreshes several providers in parallel and persists the results.
func FetchAll(ctx context.Context, ds []Detected) []usage.Snapshot {
	out := make([]usage.Snapshot, len(ds))
	var wg sync.WaitGroup
	for i, d := range ds {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var prev *usage.Snapshot
			if s, ok := cache.Read(d.Provider.ID()); ok {
				prev = &s
			}
			out[i] = Fetch(ctx, d, prev)
			if d.Found {
				_ = cache.Write(out[i])
			}
		}()
	}
	wg.Wait()
	return out
}

// Cached returns whatever is in the cache for the given providers.
func Cached(ds []Detected) []usage.Snapshot {
	var out []usage.Snapshot
	for _, d := range ds {
		if s, ok := cache.Read(d.Provider.ID()); ok {
			out = append(out, s)
		} else if !d.Found {
			out = append(out, usage.Snapshot{Provider: d.Provider.ID(), Status: usage.StatusNotInstalled})
		}
	}
	return out
}

func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		s = s[:n] + "…"
	}
	return s
}
