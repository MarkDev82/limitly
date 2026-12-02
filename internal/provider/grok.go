package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/MarkDev82/clean_usage/internal/proc"
	"github.com/MarkDev82/clean_usage/internal/usage"
)

// Grok reads the Grok Build CLI's plan limit with `grok usage --json`, a
// command of the CLI itself: it signs in on its own and spends no tokens.
type Grok struct{}

func (*Grok) ID() string     { return "grok" }
func (*Grok) Name() string   { return "Grok" }
func (*Grok) Accent() string { return "#FACC15" }

// MinInterval: every `grok usage` starts Grok's background service, which writes
// a small log file of its own; the limit is weekly or monthly, so asking every
// few minutes would only litter ~/.grok.
func (*Grok) MinInterval() time.Duration { return 10 * time.Minute }

func (*Grok) Detect() (string, bool) {
	h := homeDir()
	return findBinary("CLEANUSAGE_GROK", []string{"grok"}, []string{
		filepath.Join(h, ".grok", "bin", exeName("grok")),
		filepath.Join(h, ".local", "bin", exeName("grok")),
		"/usr/local/bin/grok",
		"/opt/homebrew/bin/grok",
	})
}

func (g *Grok) Fetch(ctx context.Context, bin string) (usage.Snapshot, error) {
	snap := usage.Snapshot{Provider: g.ID(), FetchedAt: time.Now(), Source: "grok usage --json"}
	res, err := proc.Run(ctx, 60*time.Second, proc.Cmd{Name: bin, Args: []string{"usage", "--json"}, Dir: workDir()})
	if err != nil {
		return snap, fmt.Errorf("grok usage: %w", err)
	}
	parsed, perr := parseGrokUsage(res.Stdout, snap.FetchedAt)
	if perr == nil {
		parsed.Provider, parsed.Source = g.ID(), snap.Source
		return parsed, nil
	}
	out := strings.ToLower(string(res.Stdout) + " " + string(res.Stderr))
	switch {
	case strings.Contains(out, "sign in") || strings.Contains(out, "signed in") || strings.Contains(out, "login") || strings.Contains(out, "not_signed_in") || strings.Contains(out, "logged out"):
		snap.Status = usage.StatusLoggedOut
		snap.Message = "Not signed in. Run `grok login`."
	default:
		return snap, fmt.Errorf("grok usage: %v (%s)", perr, firstLine(string(res.Stderr), string(res.Stdout)))
	}
	return snap, nil
}

type grokUsageDoc struct {
	Status      string   `json:"status"`
	Plan        string   `json:"plan"`
	Period      *string  `json:"period"`
	UsedPercent *float64 `json:"usedPercent"`
	ResetsAt    *string  `json:"resetsAt"`
	PayAsYouGo  *struct {
		Mode       string   `json:"mode"`
		UsedCents  *float64 `json:"usedCents"`
		LimitCents *float64 `json:"limitCents"`
		Unlimited  bool     `json:"unlimited"`
	} `json:"payAsYouGo"`
	PartialFailure any `json:"partialFailure"`
}

// parseGrokUsage decodes `grok usage --json`.
func parseGrokUsage(stdout []byte, now time.Time) (usage.Snapshot, error) {
	var d grokUsageDoc
	if err := json.Unmarshal(stdout, &d); err != nil {
		return usage.Snapshot{}, err
	}
	if d.Status != "ok" || d.UsedPercent == nil {
		return usage.Snapshot{}, fmt.Errorf("status %q without a usage figure", d.Status)
	}
	snap := usage.Snapshot{FetchedAt: now, Status: usage.StatusOK, Plan: d.Plan}

	label, mins := "Plan limit", 0
	if d.Period != nil {
		switch strings.ToLower(*d.Period) {
		case "weekly":
			label, mins = "Weekly", 10080
		case "monthly":
			label, mins = "Monthly", 43200
		case "daily":
			label, mins = "Daily", 1440
		}
	}
	m := usage.Meter{ID: "plan", Label: label, UsedPct: *d.UsedPercent, WindowMins: mins}
	if d.ResetsAt != nil {
		if t, err := time.Parse(time.RFC3339, *d.ResetsAt); err == nil && t.Year() > 1971 {
			m.ResetsAt = &t
		}
	}
	snap.Meters = []usage.Meter{m}

	if p := d.PayAsYouGo; p != nil && p.Mode != "" && !strings.EqualFold(p.Mode, "disabled") {
		switch {
		case p.Unlimited:
			snap.Details = append(snap.Details, usage.Detail{Label: "On-demand", Value: "unlimited"})
		case p.UsedCents != nil && p.LimitCents != nil:
			snap.Details = append(snap.Details, usage.Detail{Label: "On-demand",
				Value: fmt.Sprintf("$%.2f / $%.2f", *p.UsedCents/100, *p.LimitCents/100)})
		case p.UsedCents != nil:
			snap.Details = append(snap.Details, usage.Detail{Label: "On-demand", Value: fmt.Sprintf("$%.2f", *p.UsedCents/100)})
		}
	}
	if d.PartialFailure != nil {
		snap.Warning = "Grok reported a partial failure; the figures may be incomplete"
	}
	return snap, nil
}
