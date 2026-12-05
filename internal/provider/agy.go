package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/MarkDev82/limitly/internal/config"
	"github.com/MarkDev82/limitly/internal/proc"
	"github.com/MarkDev82/limitly/internal/usage"
)

// Agy reads the Antigravity CLI's quota with `agy -p /usage`, a local slash
// command that returns structured JSON and does not call the model.
type Agy struct{}

func (*Agy) ID() string     { return "agy" }
func (*Agy) Name() string   { return "Antigravity" }
func (*Agy) Accent() string { return "#60A5FA" }

func (*Agy) Detect() (string, bool) {
	h := homeDir()
	return findBinary("LIMITLY_AGY", []string{"agy"}, []string{
		filepath.Join(os.Getenv("LOCALAPPDATA"), "agy", "bin", exeName("agy")),
		filepath.Join(h, ".gemini", "bin", exeName("agy")),
		filepath.Join(h, ".local", "bin", exeName("agy")),
	})
}

func agyUsageCmd(bin, logFile, dir string) proc.Cmd {
	return proc.Cmd{
		Name: bin,
		Args: []string{"-p", "/usage", "--output-format", "json", "--log-file", logFile},
		Dir:  dir,
		// A quota read must not start agy's background updater. Besides opening
		// a stray console on Windows, that updater can replace the CLI mid-read.
		Env: []string{"AGY_CLI_DISABLE_AUTO_UPDATE=true"},
	}
}

func (a *Agy) Fetch(ctx context.Context, bin string) (usage.Snapshot, error) {
	now := time.Now()
	snap := usage.Snapshot{Provider: a.ID(), FetchedAt: now, Source: "agy -p /usage"}

	// Keep agy's per-run log out of the user's own log folder.
	logFile := filepath.Join(config.CacheDir(), "agy.log")
	_ = os.Remove(logFile)

	res, err := proc.Run(ctx, 45*time.Second, agyUsageCmd(bin, logFile, workDir()))
	if err != nil {
		return snap, fmt.Errorf("agy /usage: %w", err)
	}

	meters, perr := parseAgyUsage(res.Stdout)
	if perr == nil && len(meters) > 0 {
		snap.Status = usage.StatusOK
		snap.Meters = meters
		return snap, nil
	}

	out := strings.ToLower(string(res.Stdout) + " " + string(res.Stderr))
	switch {
	case res.ExitCode == 2 || strings.Contains(out, "gemini_api_key") || strings.Contains(out, "ai studio"):
		snap.Status = usage.StatusNoLimits
		snap.Message = "Using an API key: no account quota to show."
	case strings.Contains(out, "login") || strings.Contains(out, "sign in") || strings.Contains(out, "unauthenticated") || strings.Contains(out, "not authenticated"):
		snap.Status = usage.StatusLoggedOut
		snap.Message = "Not signed in. Run `agy` and sign in."
	case perr != nil:
		return snap, fmt.Errorf("agy /usage: %v (%s)", perr, firstLine(string(res.Stderr), string(res.Stdout)))
	default:
		return snap, fmt.Errorf("agy /usage returned no quota buckets")
	}
	return snap, nil
}

type agyUsageDoc struct {
	Status  string `json:"status"`
	Command struct {
		Data struct {
			Groups []struct {
				Name    string `json:"name"`
				Buckets []struct {
					ID                string  `json:"id"`
					Name              string  `json:"name"`
					Window            string  `json:"window"`
					RemainingFraction float64 `json:"remaining_fraction"`
					ResetTime         string  `json:"reset_time"`
				} `json:"buckets"`
			} `json:"groups"`
		} `json:"data"`
	} `json:"command"`
}

// parseAgyUsage decodes the `agy -p /usage --output-format json` document.
func parseAgyUsage(stdout []byte) ([]usage.Meter, error) {
	var doc agyUsageDoc
	if err := json.Unmarshal(stdout, &doc); err != nil {
		return nil, err
	}
	var meters []usage.Meter
	for _, g := range doc.Command.Data.Groups {
		group := agyGroupName(g.Name)
		type item struct {
			m    usage.Meter
			mins int
		}
		var items []item
		for _, b := range g.Buckets {
			mins := agyWindowMins(b.Window)
			used := (1 - b.RemainingFraction) * 100
			m := usage.Meter{
				ID:         b.ID,
				Label:      group + " · " + agyWindowLabel(b.Window, b.Name),
				Group:      group,
				UsedPct:    used,
				WindowMins: mins,
			}
			if t, err := time.Parse(time.RFC3339, b.ResetTime); err == nil && t.Year() > 1971 {
				m.ResetsAt = &t
			}
			items = append(items, item{m, mins})
		}
		// 5h window first, weekly after, within each group.
		sort.SliceStable(items, func(i, j int) bool { return items[i].mins < items[j].mins })
		for _, it := range items {
			meters = append(meters, it.m)
		}
	}
	return meters, nil
}

func agyGroupName(n string) string {
	n = strings.TrimSpace(n)
	n = strings.TrimSuffix(n, " models")
	n = strings.TrimSuffix(n, " Models")
	return strings.ReplaceAll(n, " and ", " & ")
}

func agyWindowMins(w string) int {
	switch strings.ToLower(w) {
	case "5h", "five_hour", "five-hour":
		return 300
	case "weekly", "7d":
		return 10080
	case "daily", "24h", "1d":
		return 1440
	}
	return 0
}

func agyWindowLabel(w, fallback string) string {
	switch strings.ToLower(w) {
	case "5h", "five_hour", "five-hour":
		return "5h"
	case "weekly", "7d":
		return "Weekly"
	case "daily", "24h", "1d":
		return "Daily"
	}
	if w != "" {
		return w
	}
	return strings.TrimSuffix(fallback, " Limit Remaining")
}
