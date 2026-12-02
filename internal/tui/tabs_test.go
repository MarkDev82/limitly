package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestTabKeysCycleFour(t *testing.T) {
	m := fixture(t)
	want := []tab{tabTokens, tabHistory, tabSettings, tabUsage}
	for i, w := range want {
		press(m, "tab")
		if m.tab != w {
			t.Fatalf("tab press %d: on tab %d, want %d", i+1, m.tab, w)
		}
	}
}

func TestShiftTabGoesBackwards(t *testing.T) {
	m := fixture(t)
	press(m, "shift+tab")
	if m.tab != tabSettings {
		t.Fatalf("shift+tab from Usage: on tab %d, want Settings", m.tab)
	}
	press(m, "shift+tab")
	if m.tab != tabHistory {
		t.Fatalf("shift+tab again: on tab %d, want History", m.tab)
	}
}

func TestNumberKeysJumpFromAnyTab(t *testing.T) {
	m := fixture(t)
	for _, from := range allTabs {
		for i, to := range allTabs {
			m.tab = from
			press(m, string(rune('1'+i)))
			if m.tab != to {
				t.Errorf("from tab %d key %d: on tab %d, want %d", from, i+1, m.tab, to)
			}
		}
	}
}

func TestArrowsMoveBetweenTabsExceptInSettings(t *testing.T) {
	m := fixture(t)
	press(m, "right")
	if m.tab != tabTokens {
		t.Fatalf("right from Usage: on tab %d", m.tab)
	}
	press(m, "left", "left")
	if m.tab != tabSettings {
		t.Fatalf("left twice from Tokens wraps to Settings, on tab %d", m.tab)
	}
	// in Settings the arrows change the value of the selected row, they do not leave
	m.sel = 0
	m.clamp()
	before := m.tab
	press(m, "right")
	if m.tab != before {
		t.Fatalf("right in Settings left the tab (now %d)", m.tab)
	}
}

func TestTabClicksSelectTheRightTab(t *testing.T) {
	m := fixture(t)
	for _, w := range []int{100, 60, 40, 36} {
		m.w = w
		m.clamp()
		for _, target := range allTabs {
			m.tab = tabUsage
			_, hits := m.screen()
			clicked := false
			for _, h := range hits {
				if h.kind == hitTab && h.arg == int(target) {
					click(m, h.x0, h.y)
					clicked = true
					break
				}
			}
			if !clicked {
				t.Fatalf("width %d: no hit region for tab %d", w, target)
			}
			if m.tab != target {
				t.Errorf("width %d: clicking tab %d opened %d", w, target, m.tab)
			}
		}
	}
}

func TestHeaderFitsEveryWidth(t *testing.T) {
	m := fixture(t)
	for w := minW; w <= 200; w++ {
		m.w = w
		m.clamp()
		line, hits := m.header(w)
		if width(line) > w {
			t.Fatalf("width %d: header is %d columns", w, width(line))
		}
		tabs := 0
		prevEnd := 0
		for _, h := range sortedHits(hits) {
			if h.x0 < prevEnd {
				t.Fatalf("width %d: overlapping regions in %q", w, ansi.Strip(line))
			}
			if h.x1 > w {
				t.Fatalf("width %d: region %+v past the edge", w, h)
			}
			prevEnd = h.x1
			if h.kind == hitTab {
				tabs++
			}
		}
		if tabs != int(numTabs) {
			t.Fatalf("width %d: %d tab regions, want %d", w, tabs, numTabs)
		}
	}
}

func sortedHits(hs []hit) []hit {
	out := append([]hit(nil), hs...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].x0 < out[j-1].x0; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// The used/left switch is what people reach for on a narrow window: it must survive everywhere.
func TestHeaderKeepsTheUsedToggle(t *testing.T) {
	m := fixture(t)
	for _, mode := range []string{"used", "remaining"} {
		m.cfg.Display = mode
		for w := minW; w <= 200; w++ {
			m.w = w
			line, _ := m.header(w)
			s := ansi.Strip(line)
			if !strings.Contains(s, "⇅ used") && !strings.Contains(s, "⇅ left") {
				t.Fatalf("width %d: no ⇅ toggle in %q", w, s)
			}
		}
	}
}

func TestPerTabScrollIsIndependent(t *testing.T) {
	m := fixture(t)
	m.w, m.h = 60, 12
	m.clamp()
	press(m, "down", "down", "down")
	usageOff := m.scrolls[tabUsage]
	if usageOff == 0 {
		t.Fatal("Usage did not scroll")
	}
	press(m, "tab", "down", "down")
	if m.scrolls[tabUsage] != usageOff {
		t.Fatalf("scrolling Tokens moved Usage (%d → %d)", usageOff, m.scrolls[tabUsage])
	}
	m.Update(tea.MouseWheelMsg(tea.Mouse{Button: tea.MouseWheelDown}))
	if m.scrolls[tabUsage] != usageOff {
		t.Fatal("the wheel on Tokens moved Usage")
	}
}

func TestPlaceholderTabsRenderAtDemoSize(t *testing.T) {
	for _, name := range []string{"usage", "tokens", "history", "settings"} {
		out := RenderDemo("test", 100, 30, name, "", false)
		if strings.TrimSpace(out) == "" {
			t.Errorf("%s rendered nothing", name)
		}
	}
}
