package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/MarkDev82/limitly/internal/tokens"
)

func bucket(at time.Time, model string, in, out, cr, cw int64) tokens.HourBucket {
	return tokens.HourBucket{Hour: at.Unix() / 3600, Models: map[string]tokens.Counts{model: {In: in, Out: out, CR: cr, CW: cw, N: 1}}}
}

func TestBuildTokenStatsPeriods(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 30, 0, 0, time.UTC)
	hour := func(back int) time.Time {
		return time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC).Add(-time.Duration(back) * time.Hour)
	}
	bs := []tokens.HourBucket{
		bucket(hour(0), "claude-opus-5", 100, 100, 1000, 0),   // running hour
		bucket(hour(4), "claude-opus-5", 10, 10, 0, 0),        // still inside "last 5h"
		bucket(hour(5), "claude-opus-5", 1, 1, 0, 0),          // just outside
		bucket(hour(30), "claude-sonnet-5-5", 500, 500, 0, 0), // yesterday and the day before
		bucket(hour(24*10), "claude-haiku-5-5", 1000, 0, 0, 0),
		bucket(hour(24*40), "claude-haiku-5-5", 9999, 0, 0, 0), // older than 30 days
	}
	st := buildTokenStats(bs, now, time.UTC)
	if !st.Source || !st.Have {
		t.Fatal("source and data expected")
	}
	if st.Today.New() != 222 || st.Last5h.New() != 220 { // 07:00 is today but outside the last five hours
		t.Errorf("today %d last5h %d, want 222 and 220", st.Today.New(), st.Last5h.New())
	}
	if st.Last7d.New() != 1222 { // 200+20+2+1000
		t.Errorf("7 days = %d", st.Last7d.New())
	}
	if st.Last30d.New() != 2222 {
		t.Errorf("30 days = %d", st.Last30d.New())
	}
	if st.Last30d.CR != 1000 {
		t.Errorf("cached reads = %d", st.Last30d.CR)
	}
	if st.Hourly24[23] != 200 || st.Hourly24[19] != 20 || st.Hourly24[18] != 2 {
		t.Errorf("hourly: %v", st.Hourly24)
	}
	if len(st.Models) != 2 || st.Models[0].Name != "sonnet-5-5" && st.Models[0].Name != "opus-5" {
		t.Errorf("models: %+v", st.Models)
	}
	sum := 0.0
	for _, m := range st.Models {
		sum += m.Pct
	}
	if sum < 99.9 || sum > 100.1 {
		t.Errorf("shares add up to %.2f", sum)
	}
}

func TestTodayFollowsTheLocalDayAcrossMidnightAndDaylightSaving(t *testing.T) {
	madrid := time.FixedZone("CET", 3600)
	// 00:20 local on 2 Dec = 23:20 UTC on 1 Dec
	now := time.Date(2026, 12, 1, 23, 20, 0, 0, time.UTC)
	bs := []tokens.HourBucket{
		bucket(time.Date(2026, 12, 1, 22, 0, 0, 0, time.UTC), "m", 5, 0, 0, 0), // 23:00 local on the 1st: yesterday
		bucket(time.Date(2026, 12, 1, 23, 0, 0, 0, time.UTC), "m", 7, 0, 0, 0), // 00:00 local on the 2nd: today
	}
	if got := buildTokenStats(bs, now, madrid).Today.New(); got != 7 {
		t.Errorf("Madrid: today = %d, want 7", got)
	}
	if got := buildTokenStats(bs, now, time.UTC).Today.New(); got != 12 {
		t.Errorf("UTC: today = %d, want 12 (both hours are the same UTC day)", got)
	}
	// a real zone that changes its clock: Europe/Madrid on 2026-03-29 (spring forward)
	if loc, err := time.LoadLocation("Europe/Madrid"); err == nil {
		now := time.Date(2026, 3, 29, 10, 0, 0, 0, time.UTC) // 12:00 local, CEST
		bs := []tokens.HourBucket{
			bucket(time.Date(2026, 3, 28, 22, 0, 0, 0, time.UTC), "m", 3, 0, 0, 0), // 23:00 local the 28th
			bucket(time.Date(2026, 3, 28, 23, 0, 0, 0, time.UTC), "m", 4, 0, 0, 0), // 00:00 local the 29th
		}
		if got := buildTokenStats(bs, now, loc).Today.New(); got != 4 {
			t.Errorf("spring forward: today = %d, want 4", got)
		}
	}
}

func TestShortModelNames(t *testing.T) {
	for in, want := range map[string]string{
		"claude-opus-5":                "opus-5",
		"claude-sonnet-5-5-20260101":   "sonnet-5-5",
		"claude-haiku-5-5":             "haiku-5-5",
		"gpt-6-luna":                   "gpt-6-luna",
		"gemini-4-carbon-high":         "gemini-4-carbon-high",
		"other":                        "other",
		"claude-opus-4-20250514-extra": "opus-4-20250514-extra",
	} {
		if got := shortModel(in); got != want {
			t.Errorf("shortModel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSegmentsAreDroppedFromTheRight(t *testing.T) {
	segs := []segment{{"today", "1.2M"}, {"last 5h", "640k"}, {"7 days", "6.1M"}, {"30 days", "24M"}}
	full := "today 1.2M · last 5h 640k · 7 days 6.1M · 30 days 24M"
	for _, c := range []struct {
		w    int
		want string
	}{
		{100, full},
		{len(full), full},
		{len(full) - 1, "today 1.2M · last 5h 640k · 7 days 6.1M"},
		{30, "today 1.2M · last 5h 640k"},
		{12, "today 1.2M"},
	} {
		if got := ansi.Strip(fitSegments(segs, c.w)); !strings.HasPrefix(got, c.want[:min(len(c.want), c.w)]) || width(got) > c.w {
			t.Errorf("width %d: %q", c.w, got)
		}
	}
	if got := ansi.Strip(fitSegments(segs, 40)); got != "today 1.2M · last 5h 640k · 7 days 6.1M" {
		t.Errorf("width 40: %q", got)
	}
}

// ---- on the card ------------------------------------------------------------

func tokenFixture(t *testing.T) *model {
	t.Helper()
	m := tokensFixture(t)
	root := t.TempDir()
	var sb strings.Builder
	for i := 0; i < 30; i++ {
		ts := fixedNow.Add(-time.Duration(i) * 40 * time.Minute).Format("2006-01-02T15:04:05.000Z")
		model := "claude-opus-5"
		if i%4 == 0 {
			model = "claude-sonnet-5-5"
		}
		sb.WriteString(fmt.Sprintf(`{"type":"assistant","timestamp":"%s","message":{"id":"m%d","model":"%s","usage":{"input_tokens":1000,"output_tokens":500,"cache_read_input_tokens":20000,"cache_creation_input_tokens":300}}}`+"\n", ts, i, model))
	}
	p := filepath.Join(root, "proj", "s.jsonl")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte(sb.String()), 0o644)
	m.tix = tokens.OpenAt(filepath.Join(t.TempDir(), "data"), tokens.NewClaude(root))
	m.loc = time.UTC
	return m
}

func runTokens(t *testing.T, m *model) {
	t.Helper()
	m.tokFirstAt = m.now.Add(-time.Second)
	m.tokAt = time.Time{}
	cmd := m.maybeTokens()
	if cmd == nil {
		t.Fatal("no pass was started")
	}
	m.Update(cmd())
}

var tokRe = regexp.MustCompile(`Tokens +today`)

func TestTokenLinesUnderTheMeters(t *testing.T) {
	m := tokenFixture(t)
	runForecast(t, m)
	runTokens(t, m)
	out := plain(m)
	for _, want := range []string{"today", "last 5h", "7 days", "30 days", "opus-5", "cached reads"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	// the other tools have no data in this fixture
	if !strings.Contains(out, "no local usage data found yet") {
		t.Errorf("a tool without logs must say so:\n%s", out)
	}
	// the labels line up with the meters: "Tokens" sits in the label column, values in the bar column
	var meterCol, tokCol int
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "Session (5h)") && meterCol == 0 {
			meterCol = strings.Index(l, "Session (5h)")
		}
		if tokRe.MatchString(l) && tokCol == 0 {
			tokCol = strings.Index(l, "Tokens")
		}
	}
	if meterCol == 0 || meterCol != tokCol {
		t.Errorf("columns: meter label at %d, Tokens at %d", meterCol, tokCol)
	}
	// 24 cells of sparkline
	for _, l := range strings.Split(out, "\n") {
		if i := strings.Index(l, "last 24 h"); i >= 0 {
			cells := []rune(strings.TrimSpace(strings.TrimRight(l[:i], " ")))
			// the border and padding precede the sparkline: count only the block glyphs
			n := 0
			for _, r := range cells {
				if r >= '▁' && r <= '█' {
					n++
				}
			}
			if n == 0 || n > 24 {
				t.Errorf("sparkline has %d visible cells: %q", n, l)
			}
		}
	}
}

func TestTokenLineStatesWithoutData(t *testing.T) {
	m := tokensFixture(t) // no index at all
	m.tokReady = false
	if out := plain(m); !strings.Contains(out, "indexing local logs") {
		t.Errorf("before the first pass:\n%s", out)
	}
	m.tokReady = true
	if out := plain(m); !strings.Contains(out, "no local usage data found yet") {
		t.Errorf("after a pass with nothing found:\n%s", out)
	}
	m.cfg.TrackTokens = false
	if out := plain(m); !strings.Contains(out, "token counting is off (Settings → Data)") {
		t.Errorf("counting off:\n%s", out)
	}
	m.cfg.TrackTokens = true
	p := m.cfg.Provider("codex")
	p.Tokens = false
	m.cfg.SetProvider("codex", p)
	if n := strings.Count(plain(m), "token counting is off"); n != 1 {
		t.Errorf("one tool switched off must say so once, said %d times", n)
	}
}

func TestTokenLinesFitEverySizeAndStayMonochrome(t *testing.T) {
	m := tokenFixture(t)
	runForecast(t, m)
	runTokens(t, m)
	for _, sz := range [][2]int{{36, 8}, {40, 10}, {56, 30}, {72, 30}, {100, 34}, {140, 40}, {200, 60}} {
		m.w, m.h = sz[0], sz[1]
		m.clamp()
		lines, _ := m.screen()
		for i, l := range lines {
			if width(l) > sz[0] {
				t.Fatalf("%dx%d line %d is %d wide: %q", sz[0], sz[1], i, width(l), ansi.Strip(l))
			}
		}
	}
	m.w, m.h = 200, 60
	m.clamp()
	allowed := map[rgb]bool{}
	for _, d := range m.dets {
		allowed[hexRGB(d.Provider.Accent())] = true
	}
	found, odd := colours(rawFrame(m))
	if len(odd) > 0 {
		t.Errorf("named colours %v", odd)
	}
	for c := range found {
		if !c.grey() && !allowed[c] {
			t.Errorf("colour %v is neither grey nor a provider accent", c)
		}
	}
}

func TestTokenPassScheduling(t *testing.T) {
	m := tokenFixture(t)
	m.now = fixedNow
	if m.maybeTokens() != nil {
		t.Fatal("the first pass waits a few seconds so the first frame is never held up")
	}
	m.now = fixedNow.Add(4 * time.Second)
	cmd := m.maybeTokens()
	if cmd == nil {
		t.Fatal("no first pass")
	}
	if m.maybeTokens() != nil {
		t.Fatal("two passes at once")
	}
	m.Update(cmd())
	m.now = m.now.Add(time.Minute)
	if m.maybeTokens() != nil {
		t.Fatal("a pass one minute after the last")
	}
	m.tab = tabTokens
	m.now = m.now.Add(90 * time.Second) // 2.5 min since the last pass
	if m.maybeTokens() == nil {
		t.Fatal("opening Tokens with numbers older than two minutes must refresh them")
	}
	m.tokInflight = false
	m.tab = tabUsage
	m.now = m.now.Add(time.Minute)
	if m.maybeTokens() != nil {
		t.Fatal("other tabs wait for the five-minute rhythm")
	}
	m.now = m.now.Add(5 * time.Minute)
	if m.maybeTokens() == nil {
		t.Fatal("five minutes later a pass is due")
	}
	m.tokInflight = false
	m.cfg.TrackTokens = false
	m.now = m.now.Add(time.Hour)
	if m.maybeTokens() != nil {
		t.Fatal("counting is off")
	}
}

func TestPassesRespectThePerToolSwitch(t *testing.T) {
	m := tokenFixture(t)
	p := m.cfg.Provider("claude")
	p.Tokens = false
	m.cfg.SetProvider("claude", p)
	ids := m.tokenIDs()
	if ids["claude"] || !ids["codex"] {
		t.Fatalf("ids = %v", ids)
	}
	m.cfg.TrackTokens = false
	if len(m.tokenIDs()) != 0 {
		t.Fatal("the master switch must win")
	}
}

func TestModelWordsPickTheModelOfAMeter(t *testing.T) {
	for label, want := range map[string]int{"Session (5h)": 0, "Weekly": 0, "Weekly · Opus": 1, "Gemini · 5h": 1, "Claude & GPT · Weekly": 2, "Plan (AI credits)": 0, "Monthly": 0} {
		if got := modelWords(label); len(got) != want {
			t.Errorf("%q: %v, want %d words", label, got, want)
		}
	}
}
