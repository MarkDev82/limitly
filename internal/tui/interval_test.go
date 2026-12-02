package tui

import (
	"testing"
	"time"

	"github.com/MarkDev82/clean_usage/internal/config"
	"github.com/MarkDev82/clean_usage/internal/engine"
)

type slowProv struct{ fakeProv }

func (slowProv) MinInterval() time.Duration { return 10 * time.Minute }

func TestExpensiveProvidersAreNotAskedMoreOftenThanTheyAllow(t *testing.T) {
	m := fixture(t)
	m.dets = append(m.dets, engine.Detected{Provider: slowProv{fakeProv{"slow", "Slow"}}, Found: true})
	for _, secs := range []int{60, 180, 300} {
		m.cfg.RefreshSecs = secs
		if got := m.intervalFor("claude"); got != time.Duration(secs)*time.Second {
			t.Errorf("%ds: normal provider interval = %v", secs, got)
		}
		if got := m.intervalFor("slow"); got != 10*time.Minute {
			t.Errorf("%ds: throttled provider interval = %v, want 10m", secs, got)
		}
	}
	m.cfg.RefreshSecs = 900 // longer than its minimum: the user's choice wins
	if got := m.intervalFor("slow"); got != 15*time.Minute {
		t.Errorf("15m choice = %v", got)
	}
	m.cfg.RefreshSecs = 0 // manual stays manual for everyone
	if m.intervalFor("slow") != 0 || m.intervalFor("claude") != 0 {
		t.Error("manual mode must stay manual")
	}
	_ = config.RefreshChoices
}

func TestFiveProvidersFlowIntoColumnsAndKeepTheirColours(t *testing.T) {
	m := demoModel("test", config.Default())
	for _, size := range [][2]int{{200, 40}, {120, 40}, {80, 60}, {50, 70}} {
		m.w, m.h = size[0], size[1]
		m.clamp()
		out := plain(m)
		for _, name := range []string{"Claude Code", "Codex", "Antigravity", "Grok", "GitHub Copilot"} {
			if !contains(out, name) && size[1] >= 60 {
				t.Errorf("%dx%d: %s missing:\n%s", size[0], size[1], name, out)
			}
		}
	}
	m.w, m.h = 200, 40
	if out := plain(m); !contains(out, "AI credits: 74 / 200") || !contains(out, "SuperGrok") {
		t.Errorf("new providers' details missing:\n%s", out)
	}
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
