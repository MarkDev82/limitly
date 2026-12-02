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
	now := time.Now()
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
	cfg := config.Default()
	m := demoModel(version, cfg)
	for i, r := range histRanges {
		if r.label == rangeLabel {
			m.hrange = i
		}
	}
	m.fillDemo(m.now)
	m.w, m.h = w, h
	if t, ok := tabByName(tabName); ok {
		m.tab = t
	}
	m.clamp()
	lines, _ := m.screen()
	out := joinLines(lines)
	if !color {
		out = ansi.Strip(out)
	}
	return strings.TrimRight(out, "\n")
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
	var jobs []histJob
	for _, d := range m.dets {
		for _, mt := range m.snaps[d.Provider.ID()].Meters {
			jobs = append(jobs, histJob{d.Provider.ID(), mt.ID})
		}
	}
	m.hdata = buildHistory(m.hrange, now, jobs, ds, ds, ids, m.location())
}
