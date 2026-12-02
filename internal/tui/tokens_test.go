package tui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/MarkDev82/limitly/internal/forecast"
	"github.com/MarkDev82/limitly/internal/history"
	"github.com/MarkDev82/limitly/internal/usage"
)

// tokensFixture is the standard fixture on the Tokens tab with a private history store.
func tokensFixture(t *testing.T) *model {
	t.Helper()
	m := fixture(t)
	m.hist = history.OpenAt(filepath.Join(t.TempDir(), "data"))
	m.tab = tabTokens
	return m
}

// seed records a rising series for one meter ending at fixedNow.
func seed(t *testing.T, m *model, provider, meter string, window int, reset time.Time, from, to float64, span, step time.Duration) {
	t.Helper()
	n := int(span / step)
	for i := 0; i <= n; i++ {
		at := fixedNow.Add(-span + time.Duration(i)*step)
		pct := from + (to-from)*float64(i)/float64(n)
		r := reset
		sn := usage.Snapshot{Provider: provider, Status: usage.StatusOK, FetchedAt: at,
			Meters: []usage.Meter{{ID: meter, UsedPct: pct, ResetsAt: &r, WindowMins: window}}}
		if _, err := m.hist.Record(sn); err != nil {
			t.Fatal(err)
		}
	}
}

// runForecast does what the tick does: start the estimate, wait for it, hand it to the model.
func runForecast(t *testing.T, m *model) {
	t.Helper()
	m.fcDirty = true
	cmd := m.maybeForecast()
	if cmd == nil {
		t.Fatal("no forecast was started")
	}
	m.Update(cmd())
}

func TestTokensTabShowsEveryMeter(t *testing.T) {
	m := tokensFixture(t)
	seed(t, m, "claude", "five_hour", 300, fixedNow.Add(3*time.Hour), 5, 19, 2*time.Hour, 15*time.Minute)
	runForecast(t, m)
	out := plain(m)
	for _, want := range []string{"Session (5h)", "Weekly", "Monthly", "Gemini · 5h", "Claude & GPT · Weekly", "Claude Code", "Codex"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "on track for") && !strings.Contains(out, "collecting") {
		t.Errorf("no verdict at all:\n%s", out)
	}
}

func TestWarnIsBoldWithTheWarningSignAndExhaustedIsReverse(t *testing.T) {
	m := tokensFixture(t)
	// the weekly meter climbs 8 points an hour and sits at 92%: out in about an hour, long before the reset
	seed(t, m, "claude", "seven_day", 10080, fixedNow.Add(60*time.Hour), 60, 92, 4*time.Hour, 15*time.Minute)
	runForecast(t, m)
	if got := m.forecast["claude"]["seven_day"].State; got != forecast.Warn {
		t.Fatalf("state = %v, want Warn", got)
	}
	raw := rawFrame(m)
	var warnLine string
	for _, l := range strings.Split(raw, "\n") {
		if warnLine == "" && strings.Contains(ansi.Strip(l), "⚠ limit in") {
			warnLine = l // the first one is Claude's card
		}
	}
	if warnLine == "" {
		t.Fatalf("no warning line:\n%s", plain(m))
	}
	if !sgrHas(warnLine, 1) {
		t.Errorf("a warning is bold: %q", warnLine)
	}
	if sgrHas(warnLine, 7) {
		t.Errorf("a limit an hour away is bold, not reverse: %q", warnLine)
	}
	// inside half an hour it is reverse as well
	soon := forecast.Result{State: forecast.Warn, UntilExhaust: 20 * time.Minute, ExhaustAt: fixedNow.Add(20 * time.Minute), Confidence: forecast.High}
	if l := m.verdictLine(soon, true, func(t time.Time) string { return "12:20" }, 60); !sgrHas(l, 7) {
		t.Errorf("a limit within 30 minutes is reverse: %q", l)
	}

	// exhausted
	s := m.snaps["claude"]
	s.Meters[1].UsedPct = 100
	s.FetchedAt = fixedNow.Add(time.Second) // newer than anything recorded
	m.snaps["claude"] = s
	runForecast(t, m)
	var exLine string
	for _, l := range strings.Split(rawFrame(m), "\n") {
		if strings.Contains(ansi.Strip(l), "limit reached") {
			exLine = l
		}
	}
	if exLine == "" || !sgrHas(exLine, 7) {
		t.Errorf("an exhausted meter is reverse: %q", exLine)
	}
}

func TestHiddenMeterAndDisabledProviderDoNotAppear(t *testing.T) {
	m := tokensFixture(t)
	runForecast(t, m)
	m.cfg.SetMeterHidden("claude", "seven_day", true)
	if out := plain(m); strings.Contains(out, "Weekly  ") && strings.Count(out, "Weekly") > 2 {
		t.Errorf("hidden meter still drawn:\n%s", out)
	}
	for _, j := range m.forecastJobs() {
		if j.meter == "seven_day" {
			t.Error("a hidden meter is still being estimated")
		}
	}
	p := m.cfg.Provider("codex")
	p.Enabled = false
	m.cfg.SetProvider("codex", p)
	if out := plain(m); strings.Contains(out, "Codex") {
		t.Errorf("a disabled provider is still drawn:\n%s", out)
	}
}

func TestAnOldForecastAnswerIsIgnored(t *testing.T) {
	m := tokensFixture(t)
	runForecast(t, m)
	before := m.forecast
	m.fcInflight = true
	m.Update(forecastLoadedMsg{gen: m.fcGen - 1, res: map[string]map[string]forecast.Result{"claude": {"five_hour": {State: forecast.Exhausted}}}})
	if m.forecast["claude"]["five_hour"].State == forecast.Exhausted || len(before) != len(m.forecast) {
		t.Fatal("a stale answer replaced the current one")
	}
	if m.fcInflight {
		t.Fatal("the in-flight flag must clear even for an old answer")
	}
}

func TestLiveReadingOlderThanTheStoredOneChangesNothing(t *testing.T) {
	m := tokensFixture(t)
	seed(t, m, "claude", "five_hour", 300, fixedNow.Add(3*time.Hour), 5, 19, 2*time.Hour, 15*time.Minute)
	job := forecastJob{provider: "claude", meter: "five_hour", windowMins: 300, resetsAt: fixedNow.Add(3 * time.Hour)}
	without := forecastCmd(1, []forecastJob{job}, reader(m.hist), fixedNow, nil)().(forecastLoadedMsg)
	job.live = history.Sample{T: fixedNow.Add(-3 * time.Hour), Provider: "claude", Meter: "five_hour", Pct: 1, ResetsAt: job.resetsAt}
	with := forecastCmd(1, []forecastJob{job}, reader(m.hist), fixedNow, nil)().(forecastLoadedMsg)
	if without.res["claude"]["five_hour"] != with.res["claude"]["five_hour"] {
		t.Fatalf("an older live point changed the answer:\n%+v\n%+v", without.res, with.res)
	}
}

func TestStaleProviderSaysWhenItWasLastRead(t *testing.T) {
	m := tokensFixture(t)
	s := m.snaps["claude"]
	s.FetchedAt = fixedNow.Add(-3 * time.Hour)
	m.snaps["claude"] = s
	runForecast(t, m)
	if got := m.forecast["claude"]["five_hour"].State; got != forecast.Stale {
		t.Fatalf("state = %v, want Stale", got)
	}
	if out := plain(m); !strings.Contains(out, "last reading") && !strings.Contains(out, "no fresh reading") {
		t.Errorf("a stale meter must say so:\n%s", out)
	}
}

func TestPreviousVerdictIsRemembered(t *testing.T) {
	m := tokensFixture(t)
	seed(t, m, "claude", "seven_day", 10080, fixedNow.Add(60*time.Hour), 60, 92, 4*time.Hour, 15*time.Minute)
	runForecast(t, m)
	if m.prevState["claude"]["seven_day"] != forecast.Warn {
		t.Fatalf("prevState = %v", m.prevState["claude"]["seven_day"])
	}
	jobs := m.forecastJobs()
	for _, j := range jobs {
		if j.provider == "claude" && j.meter == "seven_day" && j.prev != forecast.Warn {
			t.Fatalf("the next estimate does not get the previous verdict: %v", j.prev)
		}
	}
}

func TestManualRefreshExplainsWhyForecastsDoNotMove(t *testing.T) {
	m := tokensFixture(t)
	m.cfg.RefreshSecs = 0
	if out := plain(m); !strings.Contains(out, "auto-refresh is off") {
		t.Errorf("no note about manual refresh:\n%s", out)
	}
	m.cfg.RefreshSecs = 180
	if out := plain(m); strings.Contains(out, "auto-refresh is off") {
		t.Errorf("the note shows while auto-refresh is on")
	}
}

func TestTokensTabBeforeAnyForecastDoesNotFail(t *testing.T) {
	m := tokensFixture(t)
	m.forecast = nil
	if out := plain(m); !strings.Contains(out, "reading history") {
		t.Errorf("the empty state is not explained:\n%s", out)
	}
}

func TestForecastIsLaunchedByTheTickOnlyWhenNeeded(t *testing.T) {
	m := tokensFixture(t)
	m.now = fixedNow
	if m.maybeForecast() == nil {
		t.Fatal("the first visit must compute")
	}
	m.fcInflight = false
	if m.maybeForecast() != nil {
		t.Fatal("recomputed with nothing new")
	}
	m.now = m.now.Add(61 * time.Second)
	if m.maybeForecast() == nil {
		t.Fatal("a minute later it must refresh")
	}
	m.fcInflight = false
	m.tab = tabUsage
	m.now = m.now.Add(5 * time.Minute)
	if m.maybeForecast() != nil {
		t.Fatal("the other tabs must not pay for forecasts")
	}
	// opening the tab after a while recomputes
	m.setTab(tabTokens)
	if m.maybeForecast() == nil {
		t.Fatal("entering the tab late must compute")
	}
}

func TestTokensFramesFitEverySizeWithData(t *testing.T) {
	m := tokensFixture(t)
	seed(t, m, "claude", "seven_day", 10080, fixedNow.Add(60*time.Hour), 60, 92, 4*time.Hour, 15*time.Minute)
	seed(t, m, "claude", "five_hour", 300, fixedNow.Add(3*time.Hour), 5, 19, 2*time.Hour, 15*time.Minute)
	runForecast(t, m)
	for _, sz := range [][2]int{{36, 8}, {40, 10}, {56, 20}, {60, 30}, {100, 34}, {140, 40}, {200, 60}} {
		m.w, m.h = sz[0], sz[1]
		m.clamp()
		lines, _ := m.screen()
		if len(lines) != sz[1] {
			t.Fatalf("%dx%d: %d lines", sz[0], sz[1], len(lines))
		}
		for i, l := range lines {
			if width(l) > sz[0] {
				t.Fatalf("%dx%d line %d is %d wide: %q", sz[0], sz[1], i, width(l), ansi.Strip(l))
			}
		}
	}
}

func TestTokensTabColoursAreOnlyProviderAndGrey(t *testing.T) {
	m := tokensFixture(t)
	seed(t, m, "claude", "seven_day", 10080, fixedNow.Add(60*time.Hour), 60, 92, 4*time.Hour, 15*time.Minute)
	runForecast(t, m)
	m.w, m.h = 200, 60
	s := m.snaps["codex"]
	s.Meters[0].UsedPct = 100
	m.snaps["codex"] = s
	runForecast(t, m)
	allowed := map[rgb]bool{}
	for _, d := range m.dets {
		allowed[hexRGB(d.Provider.Accent())] = true
	}
	found, odd := colours(rawFrame(m))
	if len(odd) > 0 {
		t.Errorf("named colours: %v", odd)
	}
	for c := range found {
		if !c.grey() && !allowed[c] {
			t.Errorf("colour %v is neither grey nor a provider accent", c)
		}
	}
}
