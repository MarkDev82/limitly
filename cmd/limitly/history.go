package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/MarkDev82/limitly/internal/config"
	"github.com/MarkDev82/limitly/internal/history"
	"github.com/MarkDev82/limitly/internal/tokens"
	"github.com/MarkDev82/limitly/internal/usage"
)

// recordHistory stores fresh readings made by --json and --once, like the panel does.
func recordHistory(snaps []usage.Snapshot) {
	cfg, _ := config.Load()
	if cfg == nil || !cfg.RecordHistory {
		return
	}
	st := history.Open()
	for _, s := range snaps {
		_, _ = st.Record(s)
	}
}

// doctorData prints what the data folder holds, without reading anything but our own files.
func doctorData(cfg *config.Config) {
	fmt.Println("  data  :", config.DataDir())
	st := history.Open()
	s, err := st.Stats()
	switch {
	case err != nil:
		fmt.Println("  history: unreadable:", err)
	case s.Samples == 0:
		on := "recording"
		if !cfg.RecordHistory {
			on = "recording is off"
		}
		fmt.Println("  history: no samples yet (" + on + ")")
	default:
		keep := "kept forever"
		if cfg.HistoryDays > 0 {
			keep = fmt.Sprintf("kept %d days", cfg.HistoryDays)
		}
		fmt.Printf("  history: %s samples · %d meters · since %s · %s · %s\n",
			groupDigits(s.Samples), s.Meters, s.First.Local().Format("2006-01-02"), humanBytes(s.Bytes), keep)
	}
}

func groupDigits(n int) string {
	s := fmt.Sprint(n)
	var out []byte
	for i, c := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ' ')
		}
		out = append(out, c)
	}
	return string(out)
}

func humanBytes(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}

// doctorTokens reads each tool's local logs once (nothing is saved) and reports what was
// found: counts and dates only.
func doctorTokens(cfg *config.Config) {
	if !cfg.TrackTokens {
		fmt.Println("  tokens : counting is off (Settings → Data)")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, s := range tokens.Sources() {
		ev, info, err := s.Scan(ctx, time.Time{})
		name := fmt.Sprintf("  tokens %-8s", s.ID()+":")
		switch {
		case !cfg.Provider(s.ID()).Tokens:
			fmt.Println(name, "off for this tool")
		case !info.Found:
			fmt.Println(name, "no log folder at", shortHome(info.Root))
		default:
			span := "no events"
			if len(ev) > 0 {
				span = info.First.Local().Format("2006-01-02") + " … " + info.Last.Local().Format("2006-01-02")
			}
			fmt.Printf("%s %d files · %d lines · %d requests · %s · %d ms\n", name, info.Files, info.Lines, info.Events, span, info.Took.Milliseconds())
			for _, e := range info.Errors {
				fmt.Println("           ! " + e)
			}
		}
		if err != nil {
			fmt.Println("           ! scan stopped:", err)
		}
	}
}

func shortHome(p string) string {
	if h, err := os.UserHomeDir(); err == nil && h != "" && strings.HasPrefix(p, h) {
		return "~" + p[len(h):]
	}
	return p
}
