package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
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
	if out := plain(m); !strings.Contains(out, "auto-refresh is off: token counts only advance") {
		t.Errorf("no note:\n%s", out)
	}
}

// ---- the columns ---------------------------------------------------------------

func TestEveryRangeIsCutIntoItsColumnsAndKeepsTheTotal(t *testing.T) {
	m := historyFixture(t)
	want := map[string]int{"24h": 24, "7d": 7, "30d": 10, "90d": 13}
	for rg, r := range histRanges {
		m.hrange = rg
		loadHistory(t, m)
		cols := m.tokenColumns(m.hdata, "claude")
		if len(cols) != want[r.label] {
			t.Errorf("%s: %d columns, want %d", r.label, len(cols), want[r.label])
		}
		sum := 0.0
		for _, c := range cols {
			sum += c.v
		}
		var raw float64
		for _, b := range m.hdata.hours["claude"] {
			raw += float64(b.Total().New())
		}
		if sum != raw {
			t.Errorf("%s: columns add up to %v, the buckets to %v", r.label, sum, raw)
		}
	}
}

func TestHistoryChartShowsBarsLabelsAndNow(t *testing.T) {
	m := historyFixture(t)
	m.w, m.h = 100, 40
	m.clamp()
	for rg, r := range histRanges {
		m.hrange = rg
		loadHistory(t, m)
		out := plain(m)
		if !strings.Contains(out, "tokens per "+r.unit) {
			t.Errorf("%s: no title:\n%s", r.label, out)
		}
		if !strings.Contains(out, "now") {
			t.Errorf("%s: the last column is not labelled now:\n%s", r.label, out)
		}
		if !strings.ContainsAny(out, "▁▂▃▄▅▆▇█") {
			t.Errorf("%s: no bars:\n%s", r.label, out)
		}
	}
}
