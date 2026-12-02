package main

import (
	"fmt"

	"github.com/MarkDev82/limitly/internal/config"
	"github.com/MarkDev82/limitly/internal/history"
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
