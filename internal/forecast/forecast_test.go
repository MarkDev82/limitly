package forecast

import (
	"math"
	"math/rand"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func clock(t time.Time) string { return t.Format("15:04") }

// ramp: percent = floor(start + rate*hours), one point every `every`, for `dur`
// (integer percentages, like Claude / Codex report them).
func ramp(start, rate float64, every, dur time.Duration) []Point {
	var out []Point
	for d := time.Duration(0); d <= dur; d += every {
		out = append(out, Point{t0.Add(d), math.Floor(start + rate*d.Hours())})
	}
	return out
}

// sparse applies the history store's recording policy: keep a point when the
// value changed, or when 15 minutes passed since the last kept one.
func sparse(p []Point) []Point {
	var out []Point
	for i, x := range p {
		if i == 0 || x.Pct != out[len(out)-1].Pct || x.T.Sub(out[len(out)-1].T) >= 15*time.Minute {
			out = append(out, x)
		}
	}
	// the live value is always the last point
	if last := p[len(p)-1]; out[len(out)-1] != last {
		out = append(out, last)
	}
	return out
}

func est(t *testing.T, name string, pts []Point, reset time.Duration, window int) Result {
	t.Helper()
	now := pts[len(pts)-1].T
	in := Input{Points: pts, Now: now, WindowMins: window}
	if reset != 0 {
		in.ResetsAt = now.Add(reset)
	}
	r := Estimate(in)
	t.Logf("%-34s %-10s used=%4.0f%% recent=%-9s window=%-9s conf=%-6s -> %s", name, r.State, r.Used,
		paceOrDash(r.HaveRecent, r.PaceRecent), paceOrDash(true, r.PaceWindow), r.Confidence, Summary(r, clock))
	return r
}

func paceOrDash(ok bool, p float64) string {
	if !ok {
		return "-"
	}
	return Pace(p)
}

func near(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s = %.2f, want %.2f ±%.2f", what, got, want, tol)
	}
}

// S1: 25 %/h for 90 minutes in a 5h window -> hits 100% around 4h, an hour before the reset.
func TestSteadyFastIsWarn(t *testing.T) {
	for _, mode := range []string{"every minute", "sparse"} {
		pts := ramp(0, 25, time.Minute, 90*time.Minute)
		if mode == "sparse" {
			pts = sparse(pts)
		}
		r := est(t, "S1 steady 25%/h ("+mode+")", pts, 210*time.Minute, 300)
		if r.State != Warn || r.Headline != BasisRecent {
			t.Fatalf("state=%v headline=%v", r.State, r.Headline)
		}
		near(t, "minutes to exhaustion", r.UntilExhaust.Minutes(), 151, 10)
		near(t, "margin minutes", r.Margin.Minutes(), 59, 10)
		if r.Confidence != High {
			t.Errorf("confidence %v, want high (rise ≥ 8 over ≥ 45 min)", r.Confidence)
		}
	}
}

// S2: 5 %/h for 2h: safe, ends around 25% at the reset.
func TestSlowIsSafe(t *testing.T) {
	r := est(t, "S2 slow 5%/h", sparse(ramp(0, 5, time.Minute, 2*time.Hour)), 180*time.Minute, 300)
	if r.State != Safe {
		t.Fatalf("state=%v", r.State)
	}
	near(t, "projected at reset", r.ProjectedAtReset, 25, 4)
}

// S3: a burst (+30 points in 20 min), then 60 quiet minutes -> idle, no scare.
func TestBurstThenQuietIsIdle(t *testing.T) {
	var pts []Point
	for m := 0; m <= 80; m++ {
		p := math.Min(30, math.Floor(1.5*float64(m)))
		pts = append(pts, Point{t0.Add(time.Duration(m) * time.Minute), p})
	}
	r := est(t, "S3 burst then quiet", sparse(pts), 220*time.Minute, 300)
	if r.State != Idle {
		t.Fatalf("state=%v", r.State)
	}
	near(t, "idle minutes", r.IdleFor.Minutes(), 60, 3)
}

// S4: too little observation.
func TestCollecting(t *testing.T) {
	r := est(t, "S4 10 minutes only", ramp(10, 12, 2*time.Minute, 10*time.Minute), 200*time.Minute, 300)
	if r.State != Collecting {
		t.Fatalf("state=%v", r.State)
	}
	near(t, "need more (min)", r.NeedMore.Minutes(), 5, 0.1)
	// three samples are needed even when the span is long enough
	r = est(t, "S4b two samples 30 min apart", []Point{{t0, 10}, {t0.Add(30 * time.Minute), 20}}, 200*time.Minute, 300)
	if r.State != Collecting {
		t.Fatalf("state=%v", r.State)
	}
}

// S5: weekly window at ~0.5 %/h for 3 days: safe, ends ~84%.
func TestWeeklySteadySafe(t *testing.T) {
	r := est(t, "S5 weekly 0.5%/h, 3 days in", sparse(ramp(0, 0.5, 10*time.Minute, 72*time.Hour)), 96*time.Hour, 10080)
	if r.State != Safe {
		t.Fatalf("state=%v", r.State)
	}
	near(t, "projected at reset", r.ProjectedAtReset, 84, 6)
}

// S6: weekly, quiet for two days then a heavy day -> warn well before the reset.
func TestWeeklyHeavyDayWarns(t *testing.T) {
	var pts []Point
	for d := time.Duration(0); d <= 72*time.Hour; d += 10 * time.Minute {
		p := math.Floor(0.4 * d.Hours()) // 0.4 %/h for 2 days: ~19%
		if d > 48*time.Hour {
			p = math.Floor(0.4*48 + 1.1*(d-48*time.Hour).Hours()) // then 1.1 %/h
		}
		pts = append(pts, Point{t0.Add(d), p})
	}
	r := est(t, "S6 weekly heavy last day", sparse(pts), 96*time.Hour, 10080)
	if r.State != Warn || r.Headline != BasisRecent {
		t.Fatalf("state=%v headline=%v", r.State, r.Headline)
	}
	if r.Margin < 24*time.Hour {
		t.Errorf("margin %v should be more than a day", r.Margin)
	}
}

func TestExhaustedAndNoWindow(t *testing.T) {
	r := est(t, "S7 at 100%", ramp(80, 40, time.Minute, 40*time.Minute), 120*time.Minute, 300)
	if r.State != Exhausted {
		t.Fatalf("state=%v", r.State)
	}
	r = est(t, "S8 all zero", ramp(0, 0, time.Minute, 60*time.Minute), 0, 300)
	if r.State != NoWindow {
		t.Fatalf("state=%v", r.State)
	}
	r = Estimate(Input{Now: t0})
	if r.State != NoData {
		t.Fatalf("state=%v", r.State)
	}
}

// S9: integer quantisation at low usage must not produce a wild forecast: two points
// are not enough to say anything, four are (medium confidence, a modest projection).
func TestQuantisationNeverProducesAWildForecast(t *testing.T) {
	r := est(t, "S9 2% after 40 min", sparse(ramp(0, 3, time.Minute, 40*time.Minute)), 260*time.Minute, 300)
	if r.State != Collecting {
		t.Fatalf("2 points of rise: state=%v, want Collecting", r.State)
	}
	r = est(t, "S9b 4% after 50 min", sparse(ramp(0, 5, time.Minute, 50*time.Minute)), 250*time.Minute, 300)
	if r.State != Safe || r.Confidence != Medium {
		t.Fatalf("state=%v confidence=%v", r.State, r.Confidence)
	}
	near(t, "projected at reset", r.ProjectedAtReset, 24, 5)
}

// S10: Codex Go plan: monthly window, 38% after 12 days.
func TestMonthlyTightButSafe(t *testing.T) {
	r := est(t, "S10 monthly 38% after 12 days", sparse(ramp(0, 38.0/(12*24), 30*time.Minute, 12*24*time.Hour)), 18*24*time.Hour, 43200)
	if r.State != Safe || r.Headline != BasisWindow {
		t.Fatalf("state=%v headline=%v", r.State, r.Headline)
	}
	near(t, "projected at reset", r.ProjectedAtReset, 97, 4)
}

// S11: no known reset (window length unknown too).
func TestUnknownReset(t *testing.T) {
	r := est(t, "S11 unknown reset, 10%/h", sparse(ramp(20, 10, time.Minute, 3*time.Hour)), 0, 0)
	if r.State != Warn || r.HaveReset {
		t.Fatalf("state=%v haveReset=%v", r.State, r.HaveReset)
	}
	r = est(t, "S11b unknown reset, 0.5%/h", sparse(ramp(20, 0.5, 10*time.Minute, 6*time.Hour)), 0, 0)
	if r.State != Safe { // one visible step every two hours must not read as "idle"
		t.Fatalf("state=%v", r.State)
	}
}

// S12: the reset time already passed -> the numbers are stale.
func TestRolledOver(t *testing.T) {
	pts := ramp(40, 5, time.Minute, 60*time.Minute)
	now := pts[len(pts)-1].T
	r := Estimate(Input{Points: pts, Now: now, ResetsAt: now.Add(-time.Minute), WindowMins: 300})
	if r.State != NoWindow {
		t.Fatalf("state=%v", r.State)
	}
}

// Entering Warn needs the limit to arrive more than the FIXED 5 minutes before the reset.
func TestWarnSlack(t *testing.T) {
	pts := sparse(ramp(0, 25, time.Minute, 90*time.Minute))
	last := pts[len(pts)-1]
	exhaust := Estimate(Input{Points: pts, Now: last.T, WindowMins: 300}).UntilExhaust
	r := Estimate(Input{Points: pts, Now: last.T, ResetsAt: last.T.Add(exhaust + 3*time.Minute), WindowMins: 300})
	if r.State != Safe {
		t.Fatalf("state=%v, want Safe when the margin is under 5 minutes", r.State)
	}
	r = Estimate(Input{Points: pts, Now: last.T, ResetsAt: last.T.Add(exhaust + 12*time.Minute), WindowMins: 300})
	if r.State != Warn {
		t.Fatalf("state=%v, want Warn when the margin is over 5 minutes", r.State)
	}
}

// A band that grows with the time left must never hide a real lockout on a long window:
// a weekly window 96 h from its reset whose limit arrives 8 h EARLIER is a Warn, not "tight 99%".
func TestLongWindowLockoutIsAWarning(t *testing.T) {
	pts := sparse(ramp(0, 0.5, 10*time.Minute, 72*time.Hour)) // 36% after 3 days at 0.5 %/h
	last := pts[len(pts)-1]
	exhaust := Estimate(Input{Points: pts, Now: last.T, WindowMins: 10080}).UntilExhaust
	r := Estimate(Input{Points: pts, Now: last.T, ResetsAt: last.T.Add(exhaust + 8*time.Hour), WindowMins: 10080})
	if r.State != Warn {
		t.Fatalf("state=%v (%s), want Warn: the user would be locked out for 8 hours", r.State, Summary(r, clock))
	}
	near(t, "margin hours", r.Margin.Hours(), 8, 0.5)
}

// Hysteresis: once in Warn the verdict stays until the limit would arrive more than
// max(5 min, 10% of the time left) AFTER the reset (here ~15 minutes), so rounding noise
// cannot make it flap; entering needs only the fixed 5 minutes.
func TestHysteresisAroundTheReset(t *testing.T) {
	pts := sparse(ramp(0, 25, time.Minute, 90*time.Minute))
	last := pts[len(pts)-1]
	// the estimator's own time to the limit (the recorded series is sparse, so it is not exactly 2h31m)
	exhaust := Estimate(Input{Points: pts, Now: last.T, WindowMins: 300}).UntilExhaust
	at := func(deltaMin int, prev State) Result {
		return Estimate(Input{Points: pts, Now: last.T, ResetsAt: last.T.Add(exhaust + time.Duration(deltaMin)*time.Minute), WindowMins: 300, Prev: prev})
	}
	cases := []struct {
		name     string
		deltaMin int // reset - exhaust, in minutes (positive = the limit arrives BEFORE the reset)
		prev     State
		want     State
	}{
		{"3 min before reset: inside the fixed entry margin", 3, NoData, Safe},
		{"8 min before reset enters Warn", 8, NoData, Warn},
		{"8 min before reset stays Warn", 8, Warn, Warn},
		{"3 min before reset stays Warn once warned", 3, Warn, Warn},
		{"10 min AFTER reset stays Warn once warned", -10, Warn, Warn},
		{"10 min AFTER reset does not enter", -10, Safe, Safe},
		{"25 min AFTER reset leaves Warn", -25, Warn, Safe},
	}
	for _, c := range cases {
		if got := at(c.deltaMin, c.prev).State; got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
	r := at(-10, Warn)
	if r.Margin != 0 {
		t.Errorf("margin %v, want 0 inside the dead band after the reset", r.Margin)
	}
	if s := Summary(r, clock); !contains(s, "right at reset") {
		t.Errorf("summary %q should say 'right at reset'", s)
	}
}
func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// The recent pace wins only when it has enough points behind it: the monthly case
// (4 points in the lookback) must report the whole-window pace as its headline.
func TestHeadlineBasisFollowsTheRise(t *testing.T) {
	r := Estimate(Input{Points: sparse(ramp(0, 38.0/(12*24), 30*time.Minute, 12*24*time.Hour)), Now: t0.Add(12 * 24 * time.Hour), ResetsAt: t0.Add(30 * 24 * time.Hour), WindowMins: 43200})
	if r.Headline != BasisWindow {
		t.Errorf("headline %v, want the whole-window pace", r.Headline)
	}
	r = Estimate(Input{Points: sparse(ramp(0, 25, time.Minute, 90*time.Minute)), Now: t0.Add(90 * time.Minute), ResetsAt: t0.Add(5 * time.Hour), WindowMins: 300})
	if r.Headline != BasisRecent {
		t.Errorf("headline %v, want the recent pace", r.Headline)
	}
}

// A short window really can be idle; a weekly one is not "idle" because of a quiet night.
func TestWeeklyOvernightIsNotIdle(t *testing.T) {
	pts := sparse(ramp(0, 0.5, 10*time.Minute, 72*time.Hour))
	last := pts[len(pts)-1]
	for h := 10; h <= 10; h++ { // ten quiet hours
		pts = append(pts, Point{last.T.Add(time.Duration(h) * time.Hour), last.Pct})
	}
	r := est(t, "S13 weekly, 10 quiet hours", pts, 86*time.Hour, 10080)
	if r.State != Safe {
		t.Fatalf("state=%v, want Safe (the projection stays valid overnight)", r.State)
	}
	near(t, "projected at reset", r.ProjectedAtReset, 64, 6) // the quiet night lowers the pace, the projection follows (no "idle" verdict)
}

// One visible step per hour (1 %/h) on a 5h window is a slow user, not an idle one.
func TestSlowTrickleIsNotIdle(t *testing.T) {
	r := est(t, "S14 1%/h for 4h on a 5h window", sparse(ramp(5, 1, time.Minute, 4*time.Hour)), 60*time.Minute, 300)
	if r.State == Idle {
		t.Fatalf("a slow steady user must not be reported as idle (idle for %v)", r.IdleFor)
	}
}

// A weekly window joined 68 h in at 36%: limitly did not watch the first days, but the window's own
// average pace (36% in 68 h) is known from its start (ResetsAt - WindowMins): the projection is ~89%,
// not "36%". The quiet last 12 hours do not make it "idle" and do not hide the average.
func TestQuietWeeklyWindowUsesItsOwnAveragePace(t *testing.T) {
	var pts []Point
	for h := 0; h <= 12; h++ {
		pts = append(pts, Point{t0.Add(time.Duration(h) * time.Hour), 36})
	}
	r := est(t, "S15 weekly joined at 36%, flat 12h", pts, 100*time.Hour, 10080)
	if r.State != Safe {
		t.Fatalf("state=%v", r.State)
	}
	near(t, "projected at reset", r.ProjectedAtReset, 89, 3)
}

// A monthly window joined 12 days in must not sit in "collecting" for a day waiting for 3 more points.
func TestLateJoinedMonthlyDoesNotCollect(t *testing.T) {
	pts := []Point{{t0, 38}, {t0.Add(30 * time.Minute), 38}}
	r := est(t, "S16 monthly joined at 38% (2 samples)", pts, 18*24*time.Hour, 43200)
	if r.State != Safe {
		t.Fatalf("state=%v, want Safe straight away", r.State)
	}
	near(t, "projected at reset", r.ProjectedAtReset, 97, 4)
	// a SHORT window joined late still needs a little observation
	r = est(t, "S16b 5h window joined at 60%", []Point{{t0, 60}, {t0.Add(5 * time.Minute), 60}}, 120*time.Minute, 300)
	if r.State != Collecting {
		t.Fatalf("short window: state=%v, want Collecting", r.State)
	}
}

// A provider that stopped answering must not look like an idle user or keep a countdown running.
func TestStaleReadingsAreSaidSo(t *testing.T) {
	pts := sparse(ramp(0, 25, time.Minute, 90*time.Minute))
	last := pts[len(pts)-1]
	r := Estimate(Input{Points: pts, Now: last.T.Add(40 * time.Minute), ResetsAt: last.T.Add(210 * time.Minute), WindowMins: 300, Stale: true})
	if r.State != Stale || Summary(r, clock) != "last reading 40m ago" {
		t.Fatalf("state=%v summary=%q", r.State, Summary(r, clock))
	}
}

// A Safe verdict never prints 100%, and one that is close to the line says so.
func TestTightWording(t *testing.T) {
	r := Result{State: Safe, HaveReset: true, ProjectedAtReset: 100, Used: 50}
	if got := Summary(r, clock); got != "tight: ~99% at reset" {
		t.Errorf("got %q", got)
	}
	r.ProjectedAtReset = 97.4
	if got := Summary(r, clock); got != "tight: ~97% at reset" {
		t.Errorf("got %q", got)
	}
	r.ProjectedAtReset = 74.2
	if got := Summary(r, clock); got != "on track for 74% at reset" {
		t.Errorf("got %q", got)
	}
	if got := SummaryFit(Result{State: Safe, HaveReset: true, ProjectedAtReset: 99.9}, clock, 18); got != "~99% at reset" {
		t.Errorf("narrow: got %q", got)
	}
}

// The recent pace takes over smoothly: one extra point of rise cannot move the verdict by two thirds.
func TestPaceBlendIsContinuous(t *testing.T) {
	prev := -1.0
	for rise := 3; rise <= 9; rise++ {
		// 24 h of a weekly window at ~0.13 %/h overall, then `rise` points in the last 24 h
		var pts []Point
		for h := 0; h <= 96; h++ {
			p := 4.0
			if h > 72 {
				p = 4.0 + float64(rise)*float64(h-72)/24
			}
			pts = append(pts, Point{t0.Add(time.Duration(h) * time.Hour), math.Floor(p)})
		}
		r := Estimate(Input{Points: pts, Now: pts[len(pts)-1].T, ResetsAt: pts[len(pts)-1].T.Add(72 * time.Hour), WindowMins: 10080})
		if r.State != Safe && r.State != Warn {
			continue
		}
		proj := r.ProjectedAtReset
		if r.State == Warn {
			proj = 100
		}
		if prev >= 0 && proj-prev > 12 {
			t.Errorf("rise %d: projection jumped from %.1f to %.1f", rise, prev, proj)
		}
		prev = proj
	}
}

func TestMonotonicInPace(t *testing.T) {
	prev := time.Duration(math.MaxInt64)
	for _, rate := range []float64{6, 10, 15, 25, 40} {
		r := Estimate(Input{Points: ramp(0, rate, time.Minute, 60*time.Minute), Now: t0.Add(time.Hour), ResetsAt: t0.Add(5 * time.Hour), WindowMins: 300})
		if r.State != Warn && r.State != Safe {
			continue
		}
		if r.UntilExhaust >= prev {
			t.Errorf("rate %v: %v is not sooner than %v", rate, r.UntilExhaust, prev)
		}
		prev = r.UntilExhaust
	}
}

// Whatever happens, Estimate must not panic and must keep its invariants.
func TestRandomInputsNeverBreakInvariants(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for i := 0; i < 3000; i++ {
		n := rng.Intn(30)
		var pts []Point
		tt := t0
		p := rng.Float64() * 100
		for j := 0; j < n; j++ {
			tt = tt.Add(time.Duration(rng.Intn(20*60)) * time.Second)
			p = math.Max(0, math.Min(100, p+(rng.Float64()-0.3)*6))
			pts = append(pts, Point{tt, math.Round(p)})
		}
		in := Input{Points: pts, Now: tt.Add(time.Duration(rng.Intn(3600)) * time.Second), WindowMins: []int{0, 300, 10080, 43200}[rng.Intn(4)]}
		if rng.Intn(3) > 0 {
			in.ResetsAt = in.Now.Add(time.Duration(rng.Intn(48*60)-10) * time.Minute)
		}
		r := Estimate(in)
		if r.State == Warn {
			if r.UntilExhaust < 0 || r.Used >= 100 {
				t.Fatalf("bad Warn: %+v", r)
			}
			if r.HaveReset && r.Margin <= 0 {
				t.Fatalf("Warn without margin: %+v", r)
			}
		}
		if r.State == Safe && r.HaveReset && (r.ProjectedAtReset < r.Used-1e-9 || r.ProjectedAtReset > 100) {
			t.Fatalf("bad projection: %+v", r)
		}
		// a Safe verdict never hides a limit that arrives more than warnSlack before the reset
		if r.State == Safe && r.HaveReset && r.UntilExhaust > 0 && r.UntilExhaust+warnSlack < r.UntilReset {
			t.Fatalf("Safe despite a limit %v before the reset: %+v", r.UntilReset-r.UntilExhaust, r)
		}
		_ = Summary(r, clock)
	}
}
