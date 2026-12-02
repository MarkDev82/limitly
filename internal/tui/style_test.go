package tui

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/MarkDev82/limitly/internal/config"
	"github.com/MarkDev82/limitly/internal/usage"
)

var sgrRe = regexp.MustCompile("\x1b\\[([0-9;:]*)m")

type rgb [3]int

func (c rgb) grey() bool { return c[0] == c[1] && c[1] == c[2] }

func hexRGB(h string) rgb {
	v, _ := strconv.ParseUint(strings.TrimPrefix(h, "#"), 16, 32)
	return rgb{int(v >> 16 & 0xff), int(v >> 8 & 0xff), int(v & 0xff)}
}

// colours returns every colour a styled string asks for, plus anything that is
// not expressible as a plain RGB value (named ANSI colours other than black and
// white).
func colours(s string) (found map[rgb]int, odd []string) {
	found = map[rgb]int{}
	for _, m := range sgrRe.FindAllStringSubmatch(s, -1) {
		p := strings.FieldsFunc(m[1], func(r rune) bool { return r == ';' || r == ':' })
		for i := 0; i < len(p); i++ {
			n, _ := strconv.Atoi(p[i])
			switch {
			case (n == 38 || n == 48) && i+4 < len(p) && p[i+1] == "2":
				r, _ := strconv.Atoi(p[i+2])
				g, _ := strconv.Atoi(p[i+3])
				b, _ := strconv.Atoi(p[i+4])
				found[rgb{r, g, b}]++
				i += 4
			case (n == 38 || n == 48) && i+2 < len(p) && p[i+1] == "5":
				idx, _ := strconv.Atoi(p[i+2])
				switch {
				case idx >= 232 || idx == 0 || idx == 7 || idx == 8 || idx == 15: // grey ramp, black, white
				case idx >= 16:
					c := idx - 16
					lv := func(v int) int {
						if v == 0 {
							return 0
						}
						return 55 + v*40
					}
					found[rgb{lv(c / 36), lv(c / 6 % 6), lv(c % 6)}]++
				default:
					odd = append(odd, "256-colour "+p[i+2])
				}
				i += 2
			case n >= 30 && n <= 37 || n >= 40 && n <= 47 || n >= 90 && n <= 97 || n >= 100 && n <= 107:
				if n != 30 && n != 37 && n != 40 && n != 47 && n != 90 && n != 97 && n != 100 && n != 107 {
					odd = append(odd, "named colour "+strconv.Itoa(n))
				}
			}
		}
	}
	return
}

func rawFrame(m *model) string {
	lines, _ := m.screen()
	return strings.Join(lines, "\n")
}

// TestColourOnlyForProviders is the style rule of the panel: the only colours
// are the identity colours of the providers; everything else is the terminal's
// own foreground, neutral greys, bold and reverse video. Every state the UI can
// be in is rendered, in both tabs and at several sizes.
func TestColourOnlyForProviders(t *testing.T) {
	allowed := map[rgb]bool{}
	for _, h := range testAccents {
		allowed[hexRGB(h)] = true
	}

	past := func(d time.Duration) *time.Time { x := fixedNow.Add(d); return &x }
	states := []struct {
		name  string
		setup func(m *model)
	}{
		{"healthy", func(*model) {}},
		{"loading", func(m *model) { delete(m.snaps, "claude"); m.inflight["claude"] = true }},
		{"waiting", func(m *model) { delete(m.snaps, "claude") }},
		{"error", func(m *model) {
			m.snaps["codex"] = usage.Snapshot{Provider: "codex", Status: usage.StatusError, Message: "codex: boom, something is wrong here"}
		}},
		{"logged out", func(m *model) {
			m.snaps["claude"] = usage.Snapshot{Provider: "claude", Status: usage.StatusLoggedOut, Message: "Not signed in. Run `claude` and use /login."}
		}},
		{"no limits", func(m *model) {
			m.snaps["agy"] = usage.Snapshot{Provider: "agy", Status: usage.StatusNoLimits, Message: "Using an API key: no account quota to show."}
		}},
		{"stale", func(m *model) {
			s := m.snaps["codex"]
			s.FetchedAt = fixedNow.Add(-3 * time.Hour)
			m.snaps["codex"] = s
		}},
		{"warning", func(m *model) {
			s := m.snaps["agy"]
			s.Warning = "claude exited with code 1: ERROR something went wrong"
			m.snaps["agy"] = s
		}},
		{"refreshing", func(m *model) { m.inflight["codex"] = true; m.inflight["agy"] = true }},
		{"not installed", func(m *model) {
			m.dets[2].Found = false
			m.snaps["agy"] = usage.Snapshot{Provider: "agy", Status: usage.StatusNotInstalled}
			m.cfg.ShowMissing = true
		}},
		{"rolled over", func(m *model) {
			s := m.snaps["claude"]
			s.Meters[0].ResetsAt = past(-time.Minute)
			m.snaps["claude"] = s
		}},
		{"near limit", func(m *model) {
			s := m.snaps["claude"]
			s.Meters[0].UsedPct, s.Meters[1].UsedPct = 97, 70
			m.snaps["claude"] = s
		}},
		{"remaining mode", func(m *model) { m.cfg.Display = config.DisplayRemaining }},
		{"absolute times", func(m *model) { m.cfg.TimeFormat = config.TimeBoth }},
		{"toast", func(m *model) { m.setToast("✓ saved") }},
		{"update available", func(m *model) { m.version, m.upd.latest = "v0.4.0", "v0.5.0" }},
		{"update installed", func(m *model) { m.version, m.upd.latest, m.upd.installed = "v0.4.0", "v0.5.0", "v0.5.0" }},
		{"all meters hidden", func(m *model) {
			for _, mt := range m.snaps["claude"].Meters {
				m.cfg.SetMeterHidden("claude", mt.ID, true)
			}
		}},
		{"nothing detected", func(m *model) {
			for i := range m.dets {
				m.dets[i].Found = false
			}
		}},
	}
	sizes := [][2]int{{120, 34}, {100, 30}, {60, 14}, {36, 8}, {20, 5}}

	for _, st := range states {
		m := fixture(t)
		st.setup(m)
		for _, size := range sizes {
			m.w, m.h = size[0], size[1]
			m.clamp()
			m.tab = tabUsage
			check := func(label string) {
				found, odd := colours(rawFrame(m))
				for _, o := range odd {
					t.Errorf("%s / %s / %dx%d: %s", st.name, label, size[0], size[1], o)
				}
				for c := range found {
					if !c.grey() && !allowed[c] {
						t.Errorf("%s / %s / %dx%d: colour %v is neither grey nor a provider colour\n%s",
							st.name, label, size[0], size[1], c, ansi.Strip(rawFrame(m)))
					}
				}
			}
			check("usage")
			m.tab = tabSettings
			rows := m.settingsRows()
			for i, r := range rows { // select every kind of row once
				if r.selectable() {
					m.sel = i
					m.ensureVisible()
					check(fmt.Sprintf("settings row %d", i))
				}
			}
		}
	}
}

// accentSegments returns the pieces of a styled line that are drawn in one of
// the given identity colours.
func accentSegments(line string, accents map[rgb]bool) []string {
	var segs []string
	var cur strings.Builder
	var fgc rgb
	hasFG := false
	flush := func() {
		if cur.Len() > 0 && hasFG && accents[fgc] {
			segs = append(segs, cur.String())
		}
		cur.Reset()
	}
	pos := 0
	for _, loc := range sgrRe.FindAllStringSubmatchIndex(line, -1) {
		cur.WriteString(line[pos:loc[0]])
		flush()
		params := strings.FieldsFunc(line[loc[2]:loc[3]], func(r rune) bool { return r == ';' || r == ':' })
		if len(params) == 0 {
			hasFG = false
		}
		for i := 0; i < len(params); i++ {
			n, _ := strconv.Atoi(params[i])
			switch {
			case n == 0 || n == 39:
				hasFG = false
			case (n == 38 || n == 48) && i+4 < len(params) && params[i+1] == "2":
				if n == 38 {
					r, _ := strconv.Atoi(params[i+2])
					g, _ := strconv.Atoi(params[i+3])
					b, _ := strconv.Atoi(params[i+4])
					fgc, hasFG = rgb{r, g, b}, true
				}
				i += 4
			}
		}
		pos = loc[1]
	}
	cur.WriteString(line[pos:])
	flush()
	return segs
}

func TestProviderColoursDoAppear(t *testing.T) {
	m := fixture(t)
	found, _ := colours(rawFrame(m))
	for id, h := range testAccents {
		if found[hexRGB(h)] == 0 {
			t.Errorf("the %s card lost its identity colour", id)
		}
	}
	// ...but only on the frame and the provider's name, never on the rows inside
	allowed := map[rgb]bool{}
	for _, h := range testAccents {
		allowed[hexRGB(h)] = true
	}
	names := map[string]bool{"Claude Code": true, "Codex": true, "Antigravity": true}
	for _, tabNow := range allTabs {
		m.tab = tabNow
		for _, line := range strings.Split(rawFrame(m), "\n") {
			for _, seg := range accentSegments(line, allowed) {
				onlyFrame := strings.Trim(seg, "│╭╮╰╯─ ") == ""
				if !onlyFrame && !names[strings.TrimSpace(seg)] {
					t.Errorf("tab %d: provider colour used on %q (only frames and provider names may carry it)", tabNow, seg)
				}
			}
		}
	}
}

// The real providers' colours (not the test fakes'): every colour in a frame with
// all five of them must be one of their accents or a pure grey.
func TestRealProvidersAreTheOnlyColours(t *testing.T) {
	t.Setenv("LIMITLY_HOME", t.TempDir())
	m := demoModel("test", config.Default())
	allowed := map[rgb]bool{}
	for _, d := range m.dets {
		allowed[hexRGB(d.Provider.Accent())] = true
	}
	if len(allowed) != 5 {
		t.Fatalf("expected five distinct provider colours, got %d", len(allowed))
	}
	for _, tabNow := range allTabs {
		m.tab = tabNow
		m.w, m.h = 200, 60
		m.clamp()
		found, odd := colours(rawFrame(m))
		if len(odd) > 0 {
			t.Errorf("tab %d: unexpected named colours %v", tabNow, odd)
		}
		for c := range found {
			if !c.grey() && !allowed[c] {
				t.Errorf("tab %d: colour %v is neither grey nor a provider accent", tabNow, c)
			}
		}
		if tabNow == tabTokens || tabNow == tabHistory {
			continue // placeholders until B2 and B5 give them provider cards
		}
		for id := range allowed {
			if found[id] == 0 {
				t.Errorf("tab %d: a provider colour %v never appears", tabNow, id)
			}
		}
	}
}

func TestNoHealthDotAndNoPurple(t *testing.T) {
	m := fixture(t)
	for _, tabNow := range allTabs {
		m.tab = tabNow
		out := ansi.Strip(rawFrame(m))
		if strings.ContainsAny(out, "●○") {
			t.Errorf("the status dot is gone and must not come back:\n%s", out)
		}
	}
}

// Emphasis replaces the old traffic-light colours: plain, bold from 60 %, highlighted from 85 %.
func TestEmphasisGrowsWithUsage(t *testing.T) {
	m := fixture(t)
	s := m.snaps["claude"]
	s.Meters[0].UsedPct, s.Meters[1].UsedPct = 19, 92
	m.snaps["claude"] = s
	var low, high string
	for _, l := range strings.Split(rawFrame(m), "\n") {
		switch {
		case strings.Contains(ansi.Strip(l), "Session (5h)"):
			low = l
		case strings.Contains(ansi.Strip(l), "Weekly") && strings.Contains(ansi.Strip(l), "│ Weekly"):
			high = l
		}
	}
	if low == "" || high == "" {
		t.Fatal("rows not found")
	}
	if strings.Contains(low, "\x1b[7") || strings.Contains(low, ";7m") || strings.Contains(low, "\x1b[1;7") {
		t.Errorf("19%% must not be highlighted: %q", low)
	}
	if !sgrHas(high, 7) {
		t.Errorf("92%% should be highlighted (reverse video): %q", high)
	}

	// 70 % is bold but not reversed
	s.Meters[1].UsedPct = 70
	m.snaps["claude"] = s
	for _, l := range strings.Split(rawFrame(m), "\n") {
		if strings.Contains(ansi.Strip(l), "│ Weekly") {
			if sgrHas(l, 7) {
				t.Errorf("70%% must not be highlighted: %q", l)
			}
			if !sgrHas(l, 1) {
				t.Errorf("70%% should be bold: %q", l)
			}
		}
	}
}

func sgrHas(s string, code int) bool {
	for _, m := range sgrRe.FindAllStringSubmatch(s, -1) {
		for _, p := range strings.FieldsFunc(m[1], func(r rune) bool { return r == ';' || r == ':' }) {
			if n, err := strconv.Atoi(p); err == nil && n == code {
				return true
			}
		}
	}
	return false
}

func TestActiveTabIsHighlightedNotColoured(t *testing.T) {
	m := fixture(t)
	lines, _ := m.screen()
	head := lines[0]
	if !sgrHas(head, 7) {
		t.Errorf("the active tab should be reverse video: %q", head)
	}
	if f, _ := colours(head); len(f) != 0 {
		for c := range f {
			if !c.grey() {
				t.Errorf("header uses colour %v", c)
			}
		}
	}
}

func TestStaleAndRefreshingAreToldInWords(t *testing.T) {
	m := fixture(t)
	s := m.snaps["codex"]
	s.FetchedAt = fixedNow.Add(-3 * time.Hour)
	m.snaps["codex"] = s
	if out := plain(m); !strings.Contains(out, "⚠ updated 3h ago") {
		t.Errorf("a stale card should say so:\n%s", out)
	}
	m.inflight["claude"] = true
	if out := plain(m); !strings.Contains(out, "refreshing…") {
		t.Errorf("a card being refreshed should say so:\n%s", out)
	}
	m.cfg.ShowUpdated = false
	m.inflight["claude"] = false
	out := plain(m)
	if strings.Contains(out, "updated 1m ago") {
		t.Errorf("the plain caption should hide with the setting:\n%s", out)
	}
	if !strings.Contains(out, "⚠ updated 3h ago") {
		t.Errorf("but staleness must still be reported:\n%s", out)
	}
}

func TestUnknownProviderColourFallsBackToGrey(t *testing.T) {
	for _, bad := range []string{"", "red", "#12345", "#GGGGGG", "123456"} {
		got := accentOf(fakeProvWithAccent{bad})
		if got != cNeutralAccent {
			t.Errorf("accent %q should fall back to grey, got %v", bad, got)
		}
	}
	if accentOf(fakeProvWithAccent{"#D97757"}) == cNeutralAccent {
		t.Error("a valid accent was ignored")
	}
}

type fakeProvWithAccent struct{ accent string }

func (f fakeProvWithAccent) ID() string           { return "x" }
func (f fakeProvWithAccent) Name() string         { return "X" }
func (f fakeProvWithAccent) Accent() string       { return f.accent }
func (fakeProvWithAccent) Detect() (string, bool) { return "", true }
func (fakeProvWithAccent) Fetch(context.Context, string) (usage.Snapshot, error) {
	return usage.Snapshot{}, nil
}
