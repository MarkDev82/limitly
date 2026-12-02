package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/MarkDev82/limitly/internal/tokens"
	"github.com/MarkDev82/limitly/internal/usage"
)

// historyFixture is the Tokens fixture opened on the History tab, with a day of readings.
func historyFixture(t *testing.T) *model {
	t.Helper()
	m := tokenFixture(t)
	seed(t, m, "claude", "five_hour", 300, fixedNow.Add(3*time.Hour), 5, 60, 20*time.Hour, 15*time.Minute)
	seed(t, m, "claude", "seven_day", 10080, fixedNow.Add(60*time.Hour), 20, 92, 20*time.Hour, 15*time.Minute)
	runTokens(t, m)
	m.tab = tabHistory
	loadHistory(t, m)
	return m
}

func loadHistory(t *testing.T, m *model) {
	t.Helper()
	m.hDirty = true
	m.hInflight = false
	cmd := m.maybeHistory()
	if cmd == nil {
		t.Fatal("the History tab did not start loading")
	}
	m.Update(cmd())
}

func TestRangeChangesByKeysAndClicks(t *testing.T) {
	m := historyFixture(t)
	if m.hrange != defaultRange || histRanges[m.hrange].label != "7d" {
		t.Fatalf("default range = %d", m.hrange)
	}
	press(m, "]")
	if histRanges[m.hrange].label != "30d" {
		t.Fatalf("] gave %s", histRanges[m.hrange].label)
	}
	press(m, "[", "[")
	if histRanges[m.hrange].label != "24h" {
		t.Fatalf("[ [ gave %s", histRanges[m.hrange].label)
	}
	// every chip is clickable
	_, hits := m.screen()
	n := 0
	for _, h := range hits {
		if h.kind == hitRange {
			n++
			click(m, h.x0, h.y)
			if m.hrange != h.arg {
				t.Errorf("clicking chip %d gave range %d", h.arg, m.hrange)
			}
		}
	}
	if n != len(histRanges) {
		t.Fatalf("%d chips, want %d", n, len(histRanges))
	}
	// the keys do nothing on the other tabs
	m.tab = tabUsage
	before := m.hrange
	press(m, "]")
	if m.hrange != before {
		t.Fatal("] changed the range outside History")
	}
	// a change asks for new data, and the stale picture is not shown as if it were current
	m.tab = tabHistory
	press(m, "]")
	if !m.hDirty {
		t.Fatal("a new range must be loaded")
	}
	if out := plain(m); !strings.Contains(out, "reading history") {
		t.Errorf("data of another range is on screen:\n%s", out)
	}
}

func TestGapsAreDrawnAsDotsNotZeros(t *testing.T) {
	m := tokenFixture(t)
	// two stretches of readings with a 3 hour hole between them
	seed(t, m, "claude", "five_hour", 300, fixedNow.Add(3*time.Hour), 10, 30, 10*time.Hour, 15*time.Minute)
	for i := 0; i <= 8; i++ {
		at := fixedNow.Add(-3 * time.Hour).Add(time.Duration(i) * 15 * time.Minute)
		rs := fixedNow.Add(3 * time.Hour)
		m.hist.Record(usage.Snapshot{Provider: "claude", Status: usage.StatusOK, FetchedAt: at,
			Meters: []usage.Meter{{ID: "five_hour", UsedPct: 31 + float64(i), ResetsAt: &rs, WindowMins: 300}}})
	}
	m.tab = tabHistory
	m.hrange = 0
	loadHistory(t, m)
	var chartRows []string
	for _, l := range strings.Split(plain(m), "\n") {
		if strings.Contains(l, "0% ") && strings.Contains(l, "·") {
			chartRows = append(chartRows, l)
		}
	}
	if len(chartRows) == 0 || !strings.Contains(chartRows[0], "···") {
		t.Fatalf("a 3 hour hole must show as dots:\n%s", plain(m))
	}
}

func TestLimitHitsAreCounted(t *testing.T) {
	m := tokenFixture(t)
	rs := fixedNow.Add(3 * time.Hour)
	pcts := []float64{50, 100, 100, 100, 20, 100, 100}
	for i, p := range pcts {
		at := fixedNow.Add(-time.Duration(len(pcts)-i) * 20 * time.Minute)
		m.hist.Record(usage.Snapshot{Provider: "claude", Status: usage.StatusOK, FetchedAt: at,
			Meters: []usage.Meter{{ID: "five_hour", UsedPct: p, ResetsAt: &rs, WindowMins: 300}}})
	}
	m.tab = tabHistory
	m.hrange = 0
	loadHistory(t, m)
	if out := plain(m); !strings.Contains(out, "peak 100% · limit hit 2×") {
		t.Errorf("two separate times at the limit:\n%s", out)
	}
}

func TestNarrowHistoryFallsBackToASparkline(t *testing.T) {
	m := historyFixture(t)
	m.hrange = 0
	loadHistory(t, m)
	mt := m.snaps["claude"].Meters[0]
	for _, inner := range []int{20, 14, 8} {
		lines := m.meterChart(m.hdata, "claude", mt, inner, inner-yAxisW, 3)
		if len(lines) != 1 {
			t.Fatalf("inner %d: %d lines, want one", inner, len(lines))
		}
		if width(lines[0]) > inner {
			t.Errorf("inner %d: line is %d wide", inner, width(lines[0]))
		}
		if strings.Contains(ansi.Strip(lines[0]), "100%") {
			t.Errorf("inner %d: an axis label in a one line chart", inner)
		}
	}
	one := m.meterChart(m.hdata, "claude", mt, 20, 15, 3)
	if !strings.Contains(ansi.Strip(one[0]), "peak") {
		t.Errorf("the peak must survive: %q", ansi.Strip(one[0]))
	}
}

func TestHistoryFramesFitEverySize(t *testing.T) {
	m := historyFixture(t)
	for rg := range histRanges {
		m.hrange = rg
		loadHistory(t, m)
		for _, sz := range [][2]int{{36, 8}, {40, 10}, {47, 20}, {56, 30}, {63, 30}, {100, 34}, {134, 40}, {140, 40}, {200, 60}} {
			m.w, m.h = sz[0], sz[1]
			m.clamp()
			lines, hits := m.screen()
			if len(lines) != sz[1] {
				t.Fatalf("%s %dx%d: %d lines", histRanges[rg].label, sz[0], sz[1], len(lines))
			}
			for i, l := range lines {
				if width(l) > sz[0] {
					t.Fatalf("%s %dx%d line %d is %d wide: %q", histRanges[rg].label, sz[0], sz[1], i, width(l), ansi.Strip(l))
				}
			}
			for _, h := range hits {
				if h.y < 0 || h.y >= sz[1] || h.x0 < 0 || h.x1 > sz[0] {
					t.Fatalf("hit out of bounds at %dx%d: %+v", sz[0], sz[1], h)
				}
			}
		}
	}
}

func TestHistoryColoursAreOnlyProviderAndGrey(t *testing.T) {
	m := historyFixture(t)
	allowed := map[rgb]bool{}
	for _, d := range m.dets {
		allowed[hexRGB(d.Provider.Accent())] = true
	}
	check := func(state string) {
		t.Helper()
		m.w, m.h = 200, 60
		m.clamp()
		found, odd := colours(rawFrame(m))
		if len(odd) > 0 {
			t.Errorf("%s: named colours %v", state, odd)
		}
		for c := range found {
			if !c.grey() && !allowed[c] {
				t.Errorf("%s: colour %v is neither grey nor a provider accent", state, c)
			}
		}
	}
	for rg := range histRanges {
		m.hrange = rg
		loadHistory(t, m)
		check("range " + histRanges[rg].label)
	}
	m.hdata = nil
	check("before the data arrives")
	m.cfg.RefreshSecs = 0
	check("manual refresh")
}

func TestManualRefreshNoteOnHistory(t *testing.T) {
	m := historyFixture(t)
	m.cfg.RefreshSecs = 0
	if out := plain(m); !strings.Contains(out, "auto-refresh is off: history only grows") {
		t.Errorf("no note:\n%s", out)
	}
}

// ---- the heat map -------------------------------------------------------------

func heatFixture(t *testing.T, loc *time.Location) *model {
	t.Helper()
	m := tokensFixture(t)
	root := t.TempDir()
	var sb strings.Builder
	for d := 1; d <= 12; d++ { // twelve days of work at 15:00 UTC, and a quieter 09:00 UTC
		for i, hr := range []int{15, 9} {
			ts := time.Date(2026, 11, d, hr, 5, 0, 0, time.UTC).Format("2006-01-02T15:04:05.000Z")
			out := 5000
			if i == 1 {
				out = 500
			}
			sb.WriteString(fmt.Sprintf(`{"type":"assistant","timestamp":"%s","message":{"id":"h%d-%d","model":"claude-opus-5","usage":{"input_tokens":10,"output_tokens":%d,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`+"\n", ts, d, i, out))
		}
	}
	p := filepath.Join(root, "proj", "s.jsonl")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte(sb.String()), 0o644)
	m.tix = tokens.OpenAt(filepath.Join(t.TempDir(), "data"), tokens.NewClaude(root))
	m.loc = loc
	runTokens(t, m)
	m.tab = tabHistory
	m.hrange = 2 // 30d
	loadHistory(t, m)
	return m
}

func TestHeatMapAppearsOnlyOnLongRangesAndFollowsTheTimeZone(t *testing.T) {
	zone := time.FixedZone("X", 2*3600)
	m := heatFixture(t, zone)
	m.w, m.h = 100, 90
	m.clamp()
	out := plain(m)
	if !strings.Contains(out, "All tools") || !strings.Contains(out, "When you work") {
		t.Fatalf("no heat map on 30d:\n%s", out)
	}
	// 15:00 UTC is 17:00 in this zone; the busiest cell must say so (the weekday depends on the data)
	if !strings.Contains(out, "17:00") {
		t.Errorf("busiest hour should be 17:00 local:\n%s", out)
	}
	if !strings.Contains(out, "none   ░▒▓█  busiest") {
		t.Errorf("no legend:\n%s", out)
	}
	m.hrange = 0
	loadHistory(t, m)
	if strings.Contains(plain(m), "All tools") {
		t.Error("the heat map belongs to 30d and 90d")
	}
	m.hrange = 1
	loadHistory(t, m)
	if strings.Contains(plain(m), "All tools") {
		t.Error("the heat map belongs to 30d and 90d")
	}
	// UTC puts the same hour at 15:00
	m2 := heatFixture(t, time.UTC)
	m2.w, m2.h = 100, 90
	m2.clamp()
	if out := plain(m2); !strings.Contains(out, "15:00") {
		t.Errorf("UTC busiest hour should be 15:00:\n%s", out)
	}
}

func TestHeatMapNeedsAFewDaysOfTokens(t *testing.T) {
	m := tokenFixture(t) // one day of logs
	m.tab = tabHistory
	m.hrange = 2
	loadHistory(t, m)
	m.w, m.h = 100, 90
	m.clamp()
	if strings.Contains(plain(m), "All tools") {
		t.Error("one day of tokens says nothing about when you work")
	}
}

func TestAllToolsCardFrameIsNeutralNotAProviderColour(t *testing.T) {
	m := heatFixture(t, time.UTC)
	m.w, m.h = 100, 90
	m.clamp()
	var title string
	for _, l := range strings.Split(rawFrame(m), "\n") {
		if strings.Contains(ansi.Strip(l), "All tools") {
			title = l
		}
	}
	if title == "" {
		t.Fatal("no All tools card")
	}
	found, _ := colours(title)
	for c := range found {
		if !c.grey() {
			t.Errorf("the All tools frame uses a non-grey colour %v", c)
		}
	}
}
