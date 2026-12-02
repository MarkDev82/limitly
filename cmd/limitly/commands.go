package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/MarkDev82/limitly/internal/cache"
	"github.com/MarkDev82/limitly/internal/config"
	"github.com/MarkDev82/limitly/internal/engine"
	"github.com/MarkDev82/limitly/internal/usage"
)

// configStatus says whether the settings file exists and can be read.
func configStatus() string {
	fi, err := os.Stat(config.Path())
	switch {
	case err != nil:
		return "(not created yet: defaults in use)"
	default:
		if cerr := config.Check(); cerr != nil {
			return "(UNREADABLE: " + cerr.Error() + ")"
		}
		return fmt.Sprintf("(ok, %d bytes, saved %s)", fi.Size(), usage.Ago(time.Since(fi.ModTime())))
	}
}

func providerTitle(d engine.Detected, s usage.Snapshot) string {
	t := d.Provider.Name()
	if s.Plan != "" {
		t += " (" + s.Plan + ")"
	}
	return t
}

func meterLine(m usage.Meter, now time.Time) string {
	used, rolled := m.Effective(now)
	reset := "-"
	switch {
	case rolled:
		reset = "window reset"
	default:
		if d, ok := m.UntilReset(now); ok {
			reset = "resets in " + usage.Countdown(d)
		} else if m.Note != "" {
			reset = m.Note
		} else {
			reset = "idle"
		}
	}
	return fmt.Sprintf("%-22s %5.1f%% used   %s", m.Label, used, reset)
}

func runOnce() int {
	ds := engine.DetectAll()
	var found []engine.Detected
	for _, d := range ds {
		if d.Found {
			found = append(found, d)
		}
	}
	if len(found) == 0 {
		fmt.Println("No supported CLI detected (claude, codex, agy, grok, copilot).")
		return 1
	}
	ctx, cancel := fetchContext()
	defer cancel()
	snaps := engine.FetchAll(ctx, found)
	now := time.Now()
	recordHistory(snaps)
	for i, d := range found {
		s := snaps[i]
		fmt.Println(providerTitle(d, s))
		switch {
		case s.HasData():
			for _, m := range s.Meters {
				fmt.Println("  " + meterLine(m, now))
			}
			for _, dt := range s.Details {
				fmt.Printf("  %-22s %s\n", dt.Label, dt.Value)
			}
			if s.Warning != "" {
				fmt.Println("  ! " + s.Warning)
			}
		default:
			fmt.Printf("  %s: %s\n", s.Status, s.Message)
		}
	}
	return 0
}

func runDoctor() int {
	fmt.Println("limitly", version)
	fmt.Println("  config:", config.Path(), configStatus())
	fmt.Println("  cache :", config.CacheDir())
	if cfg, err := config.Load(); err == nil || cfg != nil {
		doctorUpdate(cfg)
		doctorData(cfg)
		doctorTokens(cfg)
	}
	fmt.Println()
	ctx, cancel := fetchContext()
	defer cancel()
	exit := 0
	for _, d := range engine.DetectAll() {
		name := d.Provider.Name()
		if !d.Found {
			fmt.Printf("%-12s not found (looked on PATH and in the usual install folders)\n", name)
			continue
		}
		fmt.Printf("%-12s %s\n", name, d.Bin)
		start := time.Now()
		var prev *usage.Snapshot
		if s, ok := cache.Read(d.Provider.ID()); ok {
			prev = &s
		}
		s := engine.Fetch(ctx, d, prev)
		el := time.Since(start).Round(100 * time.Millisecond)
		fmt.Printf("  %s in %s", s.Status, el)
		if s.Source != "" {
			fmt.Printf(" · source: %s", s.Source)
		}
		if s.Plan != "" {
			fmt.Printf(" · plan: %s", s.Plan)
		}
		fmt.Println()
		if s.Message != "" {
			fmt.Println("  " + s.Message)
		}
		if s.Warning != "" {
			fmt.Println("  warning: " + s.Warning)
		}
		for _, m := range s.Meters {
			fmt.Println("  " + meterLine(m, time.Now()))
		}
		if s.Status == usage.StatusError {
			exit = 1
		}
		fmt.Println(strings.Repeat("", 0))
	}
	_ = os.Stdout.Sync()
	return exit
}
