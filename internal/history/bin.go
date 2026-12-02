package history

import (
	"math"
	"sort"
	"time"
)

// BinHold is how long a reading stays "in force" for the charts: a heartbeat plus a minute.
// With a longer hold, a 25-minute closure would be drawn as a continuous line.
const BinHold = Heartbeat + time.Minute

// Bin turns chronological samples into exactly cols values covering [from,to).
//
//   - a column holds the MAX of the samples that fall inside it (spikes survive);
//   - a column without samples repeats the value in force at its start, but only if that
//     value was recorded at most hold earlier (limitly was running);
//   - otherwise the column is NaN: limitly was not running, the chart draws a gap (never a zero).
//
// samples may start before from (the caller passes at least hold of lead-in).
func Bin(samples []Sample, from, to time.Time, cols int, hold time.Duration) []float64 {
	if cols < 1 {
		return nil
	}
	out := make([]float64, cols)
	if !to.After(from) {
		return out
	}
	step := to.Sub(from) / time.Duration(cols)
	for i := range out {
		lo := from.Add(time.Duration(i) * step)
		hi := lo.Add(step)
		j := sort.Search(len(samples), func(k int) bool { return !samples[k].T.Before(lo) })
		best, seen := 0.0, false
		for k := j; k < len(samples) && samples[k].T.Before(hi); k++ {
			if !seen || samples[k].Pct > best {
				best, seen = samples[k].Pct, true
			}
		}
		if !seen {
			best = math.NaN()
			if j > 0 && lo.Sub(samples[j-1].T) <= hold {
				best = samples[j-1].Pct
			}
		}
		out[i] = best
	}
	return out
}

// PeakAndHits returns the highest value seen and how many separate times the meter reached
// the limit (>= 99.5%): a run of consecutive limit readings counts once.
func PeakAndHits(vals []float64) (peak float64, hits int) {
	inRun := false
	for _, v := range vals {
		if math.IsNaN(v) {
			continue
		}
		peak = math.Max(peak, v)
		if v >= 99.5 && !inRun {
			hits++
		}
		inRun = v >= 99.5
	}
	return
}
