// Package forecast estimates when a usage window will run out.
//
// It is pure: no disk,
// no clock (callers pass Now), no UI.
//
// Why percentages and not tokens: the limit that actually runs out is the
// provider's own percentage (opaque weighting of models, caching, peak hours).
// Token counts cannot be turned into "time left" without knowing that weighting,
// so the estimate extrapolates the percentage itself, which every provider
// reports.
package forecast

import (
	"fmt"
	"math"
	"time"
	"unicode/utf8"
)

// Point is one observation of a meter inside ONE window instance.
type Point struct {
	T   time.Time
	Pct float64 // percent used, 0..100
}

type State int

const (
	NoData     State = iota // nothing recorded yet
	NoWindow                // nothing used in this window (or the window already rolled over)
	Collecting              // not enough observed time / rise to say anything
	Idle                    // short window in use, but no consumption for a while
	Stale                   // the newest reading is too old to extrapolate from
	Safe                    // will not reach 100% before the reset
	Warn                    // will reach 100% before the reset
	Exhausted               // already at the limit
)

func (s State) String() string {
	return [...]string{"NoData", "NoWindow", "Collecting", "Idle", "Stale", "Safe", "Warn", "Exhausted"}[s]
}

type Confidence int

const (
	Low Confidence = iota
	Medium
	High
)

func (c Confidence) String() string { return [...]string{"low", "medium", "high"}[c] }

// Basis says which pace the headline estimate uses.
type Basis int

const (
	BasisNone   Basis = iota
	BasisRecent       // the pace over the lookback
	BasisWindow       // the average pace since the first observation of this window
)

type Input struct {
	Points     []Point   // chronological, current window instance only; the last point is "now"
	Now        time.Time // the caller's clock
	ResetsAt   time.Time // zero = unknown
	WindowMins int       // 0 = unknown
	Prev       State     // verdict shown at the previous refresh of this meter (zero value NoData = none): enables hysteresis
	Stale      bool      // the caller found the newest reading too old (provider failing, manual refresh...): no extrapolation
}

type Result struct {
	State      State
	Used       float64       // percent used now
	Observed   time.Duration // span between the first and the last point
	Age        time.Duration // Now minus the newest point
	Lookback   time.Duration // period used for the "recent" pace
	PaceRecent float64       // percent per hour over the lookback (valid if HaveRecent)
	HaveRecent bool
	PaceWindow float64 // percent per hour since the first point of the window
	Headline   Basis   // which pace drives Warn/Safe
	Confidence Confidence

	IdleFor  time.Duration // time since the last visible rise
	NeedMore time.Duration // Collecting: observation still missing

	HaveReset        bool
	UntilReset       time.Duration
	ProjectedAtReset float64       // Safe with a known reset: percent at the reset, capped at 100 (-1 = unknown)
	ExhaustAt        time.Time     // Warn: when 100% is reached
	UntilExhaust     time.Duration // Warn
	Margin           time.Duration // Warn with a known reset: reset - exhaust (never negative)
}

const (
	minObserved = 15 * time.Minute
	minPoints   = 3
	minRise     = 3 // points that must have been gained before any pace is trusted
	enoughRise  = 8 // points after which the recent pace is trusted on its own
	exhaustedAt = 99.5
	warnSlack   = 5 * time.Minute // entering Warn needs the limit to arrive more than this BEFORE the reset; leaving it needs it to arrive max(this, 10% of the time left) AFTER
	tightAt     = 97.0            // a Safe projection from here on is worded "tight"
	maxHours    = 24 * 365
	longWindow  = 24 * time.Hour // windows longer than this are never "idle": quiet nights are normal there
)

// Lookback is the period over which the "recent" pace is measured: a fifth of
// the window, between 30 minutes and 24 hours (60 minutes when the window
// length is unknown). 5h window -> 60m; weekly and monthly -> 24h.
func Lookback(windowMins int) time.Duration {
	if windowMins <= 0 {
		return time.Hour
	}
	return clampDur(time.Duration(float64(windowMins)*0.2)*time.Minute, 30*time.Minute, 24*time.Hour)
}

// IdleAfter is the minimum quiet time that makes a SHORT window "idle": half the
// lookback, between 20 minutes and 6 hours. Estimate stretches it to three
// expected one-point steps when the window's own pace is slow.
func IdleAfter(lookback time.Duration) time.Duration {
	return clampDur(lookback/2, 20*time.Minute, 6*time.Hour)
}

func Estimate(in Input) Result {
	r := Result{Lookback: Lookback(in.WindowMins)}
	pts := in.Points
	if len(pts) == 0 {
		r.State = NoData
		return r
	}
	last := pts[len(pts)-1]
	first := pts[0]
	now := in.Now
	if now.Before(last.T) {
		now = last.T
	}
	cur := math.Max(0, math.Min(100, last.Pct))
	r.Used = cur
	r.Observed = last.T.Sub(first.T)
	r.Age = now.Sub(last.T)
	if !in.ResetsAt.IsZero() {
		r.HaveReset = true
		r.UntilReset = in.ResetsAt.Sub(now)
		if r.UntilReset <= 0 { // the window already rolled over; the numbers are stale
			r.HaveReset = false
			r.UntilReset = 0
			r.State = NoWindow
			return r
		}
	}
	if in.Stale {
		r.State = Stale
		return r
	}

	switch {
	case cur >= exhaustedAt:
		r.State = Exhausted
		r.ExhaustAt = now
		return r
	case cur < 0.05:
		r.State = NoWindow
		return r
	}
	long := in.WindowMins >= int(longWindow/time.Minute) || (r.HaveReset && r.UntilReset > longWindow)

	// A long window whose start is known (ResetsAt - WindowMins) has a pace of its own that does
	// not depend on when limitly started watching: Used / time since the window opened (usage
	// begins at 0% when a window opens). Without it, a weekly window joined 68 h in at 36% would
	// project "36% at reset", and a monthly one would sit in "collecting" for a day.
	implied := false
	windowRise, observed := cur-first.Pct, r.Observed
	if long && in.WindowMins > 0 && r.HaveReset {
		start := in.ResetsAt.Add(-time.Duration(in.WindowMins) * time.Minute)
		if el := now.Sub(start); el >= time.Hour && el <= 2*time.Duration(in.WindowMins)*time.Minute {
			implied, windowRise, observed = true, cur, el
		}
	}
	if !implied && (r.Observed < minObserved || len(pts) < minPoints) {
		r.State = Collecting
		r.NeedMore = maxDur(0, minObserved-r.Observed)
		return r
	}
	r.PaceWindow = math.Max(0, windowRise/observed.Hours())

	// recent pace: from the newest point at or before (last - lookback), else from the first point
	base := first
	for i := len(pts) - 1; i >= 0; i-- {
		if !pts[i].T.After(last.T.Add(-r.Lookback)) {
			base = pts[i]
			break
		}
	}
	span := last.T.Sub(base.T)
	recentRise := cur - base.Pct
	if span >= minObserved {
		r.HaveRecent = true
		r.PaceRecent = math.Max(0, recentRise/span.Hours())
	}

	// time since the last visible rise
	lastRise := first.T
	for i := 1; i < len(pts); i++ {
		if pts[i].Pct-pts[i-1].Pct >= 0.5 {
			lastRise = pts[i].T
		}
	}
	r.IdleFor = now.Sub(lastRise)

	// Idle only makes sense for short windows ("you stopped working"); on a weekly or
	// monthly window a quiet night is normal and the projection stays valid. The
	// threshold also grows with the window's own pace: at one point per hour, forty
	// minutes without a visible step is not idleness, it is rounding.
	if !long {
		idleAfter := IdleAfter(r.Lookback)
		if r.PaceWindow > 0 {
			idleAfter = maxDur(idleAfter, time.Duration(3/r.PaceWindow*float64(time.Hour)))
		}
		if r.IdleFor >= idleAfter {
			r.State = Idle
			return r
		}
	}
	// Not enough movement to say anything yet. A long window that stayed put for a
	// while is simply quiet: it ends where it is.
	if !implied && windowRise < minRise {
		if long && r.Observed >= IdleAfter(r.Lookback) {
			r.State = Safe
			r.Headline, r.Confidence = BasisWindow, Low
			r.ProjectedAtReset = -1
			if r.HaveReset {
				r.ProjectedAtReset = cur
			}
			return r
		}
		r.State = Collecting
		return r
	}

	// Which pace drives the verdict? Percentages arrive as whole numbers, so a rise of
	// N points carries an error of about 1/N. The recent pace takes over from the
	// whole-window pace smoothly: weight 0 at a rise of minRise points, 1 at enoughRise
	// (a hard switch at 8 would let one extra point move the verdict by two thirds).
	recentOK := r.HaveRecent && r.PaceRecent > 0
	var pace, rise float64
	var over time.Duration
	switch {
	case recentOK:
		w := math.Max(0, math.Min(1, (recentRise-minRise)/float64(enoughRise-minRise)))
		pace = r.PaceWindow + w*(r.PaceRecent-r.PaceWindow)
		if w >= 0.5 {
			r.Headline, rise, over = BasisRecent, recentRise, span
		} else {
			r.Headline, rise, over = BasisWindow, windowRise, observed
		}
	default:
		pace, r.Headline, rise, over = r.PaceWindow, BasisWindow, windowRise, observed
	}
	if pace <= 0 {
		r.State = Idle
		return r
	}
	switch {
	case rise < minRise || over < 30*time.Minute:
		r.Confidence = Low
	case rise >= enoughRise && over >= r.Lookback*3/4:
		r.Confidence = High
	default:
		r.Confidence = Medium
	}

	hours := math.Min((100-cur)/pace, maxHours)
	r.UntilExhaust = time.Duration(hours * float64(time.Hour))
	r.ExhaustAt = now.Add(r.UntilExhaust)
	if r.HaveReset {
		// Asymmetric hysteresis. Whole percentages make the estimate wobble at every refresh,
		// so the verdict must not flap; but a wide band on ENTRY would hide a real lockout
		// (a weekly window 96 h from its reset has a 9.6 h relative band: "tight 99%" instead
		// of "you will be locked out for 8 h"). Hence: entering Warn needs the limit to arrive
		// more than the FIXED warnSlack before the reset; once in Warn, it stays until the
		// limit would arrive more than max(warnSlack, 10% of the time left) AFTER the reset.
		// It errs toward warning, and a verdict that has warned never flaps back.
		exitSlack := maxDur(warnSlack, r.UntilReset/10)
		enter := r.UntilExhaust+warnSlack < r.UntilReset
		stay := in.Prev == Warn && r.UntilExhaust < r.UntilReset+exitSlack
		if enter || stay {
			r.State = Warn
			r.Margin = maxDur(0, r.UntilReset-r.UntilExhaust)
		} else {
			r.State = Safe
			r.ProjectedAtReset = math.Min(100, cur+pace*r.UntilReset.Hours())
		}
		return r
	}
	if r.UntilExhaust <= 24*time.Hour {
		r.State = Warn
	} else {
		r.State = Safe
		r.ProjectedAtReset = -1
	}
	return r
}

// ---- wording ----------------------------------------------------------------

// Countdown formats a duration like usage.Countdown: "42s", "37m", "1h 12m", "2d 19h".
func Countdown(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(math.Ceil(d.Minutes())))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh %02dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dd %dh", int(d.Hours())/24, int(d.Hours())%24)
	}
}

// Pace formats a percent-per-hour figure in the most readable unit.
func Pace(p float64) string {
	switch {
	case p >= 10:
		return fmt.Sprintf("%.0f %%/h", p)
	case p >= 1:
		return fmt.Sprintf("%.1f %%/h", p)
	case p*24 >= 1:
		return fmt.Sprintf("%.0f %%/day", p*24)
	default:
		return "<1 %/day"
	}
}

// shownPct is the percentage a Safe verdict may print: never "100%" (that would be Warn).
func shownPct(p float64) int { return int(math.Min(99, math.Round(p))) }

// Summary is the one-line verdict shown next to a meter. clock formats a moment
// (the TUI passes its absTime helper).
func Summary(r Result, clock func(time.Time) string) string {
	switch r.State {
	case NoData:
		return "no history yet"
	case NoWindow:
		return "no usage in this window"
	case Collecting:
		if r.NeedMore > 0 {
			return "collecting data · " + Countdown(r.NeedMore) + " more"
		}
		return "collecting data"
	case Idle:
		return "idle for " + Countdown(r.IdleFor)
	case Stale:
		return "last reading " + Countdown(r.Age) + " ago"
	case Exhausted:
		if r.HaveReset {
			return "limit reached · resets in " + Countdown(r.UntilReset)
		}
		return "limit reached"
	case Safe:
		if r.HaveReset && r.ProjectedAtReset >= 0 {
			if r.ProjectedAtReset >= tightAt {
				return fmt.Sprintf("tight: ~%d%% at reset", shownPct(r.ProjectedAtReset))
			}
			return fmt.Sprintf("on track for %d%% at reset", shownPct(r.ProjectedAtReset))
		}
		return "no limit in sight"
	case Warn:
		s := "limit in ~" + Countdown(r.UntilExhaust) + " (" + clock(r.ExhaustAt) + ")"
		if r.HaveReset {
			s += " · " + marginText(r.Margin)
		}
		return s
	}
	return ""
}

// marginText words the time between the limit and the reset; under a minute
// (possible inside the hysteresis dead band) it reads "right at reset".
func marginText(m time.Duration) string {
	if m < time.Minute {
		return "right at reset"
	}
	return Countdown(m) + " before reset"
}

// SummaryFit is Summary for a limited width: it returns the longest wording that
// fits in max cells (all glyphs used here are one cell wide), so a narrow card
// loses detail instead of being cut mid-word.
func SummaryFit(r Result, clock func(time.Time) string, max int) string {
	var options []string
	switch r.State {
	case Warn:
		long := "limit in ~" + Countdown(r.UntilExhaust)
		options = []string{Summary(r, clock)}
		if r.HaveReset {
			options = append(options, long+" · "+marginText(r.Margin))
		}
		options = append(options, long, "limit ~"+Countdown(r.UntilExhaust))
	case Safe:
		options = []string{Summary(r, clock)}
		if r.HaveReset && r.ProjectedAtReset >= 0 {
			options = append(options, fmt.Sprintf("~%d%% at reset", shownPct(r.ProjectedAtReset)))
		}
	case Collecting:
		options = []string{Summary(r, clock), "collecting data", "collecting…"}
	case Idle:
		options = []string{Summary(r, clock), "idle " + Countdown(r.IdleFor)}
	case Stale:
		options = []string{Summary(r, clock), "no fresh reading"}
	case Exhausted:
		options = []string{Summary(r, clock), "limit reached"}
	default:
		options = []string{Summary(r, clock)}
	}
	for _, o := range options {
		if utf8.RuneCountInString(o) <= max {
			return o
		}
	}
	last := []rune(options[len(options)-1])
	if len(last) > max && max > 0 {
		return string(last[:max-1]) + "…"
	}
	return string(last)
}

func clampDur(d, lo, hi time.Duration) time.Duration {
	if d < lo {
		return lo
	}
	if d > hi {
		return hi
	}
	return d
}

func maxDur(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}
