package history

import (
	"math"
	"time"
)

// Boundary reports whether cur starts a NEW window instance after prev.
//
// Exact equality of ResetsAt is NOT usable: Copilot derives it from a relative
// "resets in 29 days" so it drifts on every fetch, Claude reports nothing for an
// idle window, and agy reports 1970 for an unused one. Hence four rules:
//
//  1. the percentage fell by more than max(3 points, 10% of its previous value)
//     (a smaller dip is jitter between endpoints or rounding: splitting on it
//     would throw the window's history away);
//  2. the reset time announced by the previous sample has passed and the
//     provider now announces a later one (or none);
//  3. the announced reset jumped forward by more than half a window, after
//     subtracting the elapsed time (a drifting "in N days" moves with the clock,
//     a real reset moves by a whole window);
//  4. the two samples are further apart than a whole window.
func Boundary(prev, cur Sample, windowMins int) bool {
	if prev.Pct-cur.Pct > math.Max(3, prev.Pct/10) {
		return true
	}
	win := time.Duration(windowMins) * time.Minute
	if !prev.ResetsAt.IsZero() {
		if !cur.T.Before(prev.ResetsAt.Add(-2*time.Minute)) &&
			(cur.ResetsAt.IsZero() || cur.ResetsAt.Sub(prev.ResetsAt) > 10*time.Minute) {
			return true
		}
		if !cur.ResetsAt.IsZero() && win > 0 {
			if cur.ResetsAt.Sub(prev.ResetsAt)-cur.T.Sub(prev.T) > win/2 {
				return true
			}
		}
	}
	return win > 0 && cur.T.Sub(prev.T) > win
}

// Instances splits chronological samples into window instances.
func Instances(samples []Sample, windowMins int) [][]Sample {
	var out [][]Sample
	for i, s := range samples {
		if i == 0 || Boundary(samples[i-1], s, windowMins) {
			out = append(out, nil)
		}
		out[len(out)-1] = append(out[len(out)-1], s)
	}
	return out
}

// Current returns the last window instance (nil when there are no samples).
func Current(samples []Sample, windowMins int) []Sample {
	in := Instances(samples, windowMins)
	if len(in) == 0 {
		return nil
	}
	return in[len(in)-1]
}
