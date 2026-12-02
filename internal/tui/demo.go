package tui

import (
	"context"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/MarkDev82/limitly/internal/config"
	"github.com/MarkDev82/limitly/internal/engine"
	"github.com/MarkDev82/limitly/internal/provider"
	"github.com/MarkDev82/limitly/internal/usage"
)

type demoProvider struct{ provider.Provider }

func (demoProvider) Detect() (string, bool) { return "", true }
func (demoProvider) Fetch(context.Context, string) (usage.Snapshot, error) {
	return usage.Snapshot{}, nil
}

// demoModel builds a model filled with made-up numbers: used for screenshots
// and `limitly render --demo`, so no real account data ends up in public.
func demoModel(version string, cfg *config.Config) *model {
	m := demoModelAt(version, cfg, time.Now())
	m.fillDemo(m.now)
	return m
}

// demoModelAt is demoModel with the clock given and without the recorded data (fillDemo), so a
// caller can set the time zone and the history range first.
func demoModelAt(version string, cfg *config.Config, now time.Time) *model {
	paths := map[string]string{
		"claude":  `~\.local\bin\claude.exe`,
		"codex":   `~\AppData\Local\Programs\OpenAI\Codex\bin\codex.exe`,
		"agy":     `~\AppData\Local\agy\bin\agy.exe`,
		"grok":    `~\.grok\bin\grok.exe`,
		"copilot": `~\AppData\Local\GitHubCopilotCLI\copilot.exe`,
	}
	var dets []engine.Detected
	for _, p := range provider.All() {
		dets = append(dets, engine.Detected{Provider: demoProvider{p}, Bin: paths[p.ID()], Found: true})
	}
	m := newModel(version, cfg, dets)
	m.now = now
	in := func(d time.Duration) *time.Time { t := now.Add(d); return &t }

	m.snaps["claude"] = usage.Snapshot{Provider: "claude", Plan: "Max 5x", Status: usage.StatusOK, FetchedAt: now.Add(-14 * time.Second),
		Meters: []usage.Meter{
			{ID: "five_hour", Label: "Session (5h)", UsedPct: 43, ResetsAt: in(2*time.Hour + 13*time.Minute), WindowMins: 300},
			{ID: "seven_day", Label: "Weekly", UsedPct: 48, ResetsAt: in(3*24*time.Hour + 5*time.Hour), WindowMins: 10080},
			{ID: "seven_day_opus", Label: "Weekly · Opus", UsedPct: 92, ResetsAt: in(3*24*time.Hour + 5*time.Hour), WindowMins: 10080},
		}}
	m.snaps["codex"] = usage.Snapshot{Provider: "codex", Plan: "Plus", Status: usage.StatusOK, FetchedAt: now.Add(-14 * time.Second),
		Meters: []usage.Meter{
			{ID: "codex:primary", Label: "Session (5h)", UsedPct: 12, ResetsAt: in(4*time.Hour + 2*time.Minute), WindowMins: 300},
			{ID: "codex:secondary", Label: "Weekly", UsedPct: 34, ResetsAt: in(3*24*time.Hour + 14*time.Hour), WindowMins: 10080},
		},
		Details: []usage.Detail{{Label: "Reset credits", Value: "2 available"}}}
	m.snaps["agy"] = usage.Snapshot{Provider: "agy", Status: usage.StatusOK, FetchedAt: now.Add(-14 * time.Second),
		Meters: []usage.Meter{
			{ID: "gemini-5h", Label: "Gemini · 5h", Group: "Gemini", UsedPct: 24, ResetsAt: in(2*time.Hour + 36*time.Minute), WindowMins: 300},
			{ID: "gemini-weekly", Label: "Gemini · Weekly", Group: "Gemini", UsedPct: 6, ResetsAt: in(3*24*time.Hour + 21*time.Hour), WindowMins: 10080},
			{ID: "3p-5h", Label: "Claude & GPT · 5h", Group: "Claude & GPT", UsedPct: 0, WindowMins: 300},
			{ID: "3p-weekly", Label: "Claude & GPT · Weekly", Group: "Claude & GPT", UsedPct: 0, WindowMins: 10080},
		}}
	m.snaps["grok"] = usage.Snapshot{Provider: "grok", Plan: "SuperGrok", Status: usage.StatusOK, FetchedAt: now.Add(-14 * time.Second),
		Meters: []usage.Meter{
			{ID: "plan", Label: "Weekly", UsedPct: 18, ResetsAt: in(4*24*time.Hour + 2*time.Hour), WindowMins: 10080},
		}}
	m.snaps["copilot"] = usage.Snapshot{Provider: "copilot", Status: usage.StatusOK, FetchedAt: now.Add(-3 * time.Minute),
		Meters:  []usage.Meter{{ID: "plan", Label: "Plan (AI credits)", UsedPct: 37, ResetsAt: in(12 * 24 * time.Hour)}},
		Details: []usage.Detail{{Label: "AI credits", Value: "74 / 200"}}}
	m.fillDemo(now)
	return m
}

// RenderDemo draws one frame of the panel with synthetic data.
func RenderDemo(version string, w, h int, tabName, rangeLabel string, color bool) string {
	lines, _ := DemoFrame(DemoOptions{Version: version, W: w, H: h, Tab: tabName, Range: rangeLabel})
	out := joinLines(lines)
	if !color {
		out = ansi.Strip(out)
	}
	return strings.TrimRight(out, "\n")
}

// DemoOptions describes one frame of the demo panel (made-up data, never real accounts).
type DemoOptions struct {
	Version    string         // shown in the header; empty shows nothing
	W, H       int            // the size of the window in cells
	Tab        string         // usage, tokens, history or settings
	Range      string         // History range: 24h, 7d, 30d or 90d (default 7d)
	Now        time.Time      // the clock of the frame; zero means the current time
	Remaining  bool           // show what is left instead of what is used
	Loc        *time.Location // the zone of every clock time; nil means the computer's own
	ConfigPath string         // the settings path the Settings footer shows; empty means the real one
}

// DemoRegion is a clickable region of a demo frame, in cells: row Y, columns X0 up to X1
// (exclusive). Kind is tab, range, display, refresh, row or update; Arg is the tab or range index.
type DemoRegion struct {
	X0, X1, Y int
	Kind      string
	Arg       int
}

// DemoFrame draws one frame of the demo panel as ANSI lines (exactly H lines) and says where
// the clickable regions are. With the same options it gives the same frame, which is what lets
// the website keep its frames in the repository and test that they are up to date.
func DemoFrame(o DemoOptions) ([]string, []DemoRegion) {
	cfg := config.Default()
	if o.Remaining {
		cfg.Display = config.DisplayRemaining
	}
	now := o.Now
	if now.IsZero() {
		now = time.Now()
	}
	m := demoModelAt(o.Version, cfg, now)
	m.loc = o.Loc
	m.cfgLabel = o.ConfigPath
	m.updNote = "up to date"
	for i, r := range histRanges {
		if r.label == o.Range {
			m.hrange = i
		}
	}
	m.fillDemo(now)
	m.w, m.h = o.W, o.H
	if t, ok := tabByName(o.Tab); ok {
		m.tab = t
	}
	m.clamp()
	lines, hits := m.screen()
	regions := make([]DemoRegion, 0, len(hits))
	for _, h := range hits {
		regions = append(regions, DemoRegion{X0: h.x0, X1: h.x1, Y: h.y, Kind: h.kind.String(), Arg: h.arg})
	}
	return lines, regions
}

// fillDemo gives the Tokens and History tabs made-up recorded data, built the same way the
// real panel builds its own (so what a screenshot shows is what the code draws).
func (m *model) fillDemo(now time.Time) {
	ds := buildDemoStore(m, now)
	m.now = now
	m.fcGen = 1
	m.fcAt = now
	m.onForecast(estimateAll(1, m.forecastJobs(), ds, now, nil))
	ids := map[string]bool{}
	m.tokView = map[string]tokenStats{}
	for _, d := range m.dets {
		id := d.Provider.ID()
		ids[id] = true
		m.tokView[id] = buildTokenStats(ds.Hours(id, now.AddDate(0, 0, -31), now.Add(2*time.Hour)), now, m.location())
	}
	m.tokReady = true
	m.hdata = buildHistory(m.hrange, now, ds, ids)
}
