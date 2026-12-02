package history

import (
	"math"
	"testing"
	"time"
)

// S builds a sample `min` minutes after t0 whose announced reset is `resetMin`
// minutes after t0 (0 = none announced).
func S(min int, pct float64, resetMin int) Sample {
	s := Sample{T: t0.Add(time.Duration(min) * time.Minute), Pct: pct}
	if resetMin != 0 {
		s.ResetsAt = t0.Add(time.Duration(resetMin) * time.Minute)
	}
	return s
}

func TestInstanceBoundaries(t *testing.T) {
	const day = 24 * 60
	cases := []struct {
		name string
		in   []Sample
		win  int
		want int // number of instances
	}{
		{"steady", []Sample{S(0, 10, 300), S(30, 12, 300), S(60, 15, 300)}, 300, 1},
		{"percentage drops", []Sample{S(0, 80, 300), S(30, 90, 300), S(60, 3, 360)}, 300, 2},
		{"a one point dip is noise", []Sample{S(0, 50, 0), S(10, 49, 0)}, 0, 1},
		{"a five point dip at 50% is noise (needs more than 10%)", []Sample{S(0, 50, 0), S(10, 45, 0)}, 0, 1},
		{"a six point dip at 50% is a reset", []Sample{S(0, 50, 0), S(10, 44, 0)}, 0, 2},
		{"a four point dip at 20% is a reset", []Sample{S(0, 20, 0), S(10, 16, 0)}, 0, 2},
		{"reset passed and a later one announced, pct kept", []Sample{S(0, 20, 60), S(59, 20, 60), S(70, 22, 370)}, 300, 2},
		{"reset passed, nothing announced (idle window)", []Sample{S(0, 20, 60), S(61, 20, 0)}, 300, 2},
		{"weekly reset jumps a week forward", []Sample{S(0, 30, 100), S(100, 31, 100+7*day)}, 7 * day, 2},
		{"provider announces a whole new window early", []Sample{S(0, 30, 7*day), S(60, 31, 14*day)}, 7 * day, 2},
		{"copilot drift: announced reset moves with the clock", []Sample{S(0, 10, 29*day), S(day, 11, 30*day), S(2*day, 12, 31*day)}, 7 * day, 1},
		{"copilot without window length", []Sample{S(0, 10, 29*day), S(day, 11, 30*day), S(2*day, 12, 31*day)}, 0, 1},
		{"gap longer than the window", []Sample{S(0, 10, 0), S(400, 12, 0)}, 300, 2},
		{"gap shorter than the window", []Sample{S(0, 10, 0), S(200, 12, 0)}, 300, 1},
		{"unknown window never splits on a gap", []Sample{S(0, 10, 0), S(5*day, 12, 0)}, 0, 1},
	}
	for _, c := range cases {
		if got := len(Instances(c.in, c.win)); got != c.want {
			t.Errorf("%s: %d instances, want %d", c.name, got, c.want)
		}
	}
}

func TestCurrentReturnsLastInstance(t *testing.T) {
	in := []Sample{S(0, 80, 0), S(10, 90, 0), S(20, 5, 0), S(30, 8, 0)}
	cur := Current(in, 300)
	if len(cur) != 2 || cur[0].Pct != 5 {
		t.Fatalf("got %+v", cur)
	}
	if Current(nil, 300) != nil {
		t.Fatal("no samples, no instance")
	}
}

func at(min int, pct float64) Sample {
	return Sample{T: t0.Add(time.Duration(min) * time.Minute), Pct: pct}
}

func isNaN(v float64) bool { return math.IsNaN(v) }

func TestBinMaxHoldAndGaps(t *testing.T) {
	samples := []Sample{at(-10, 5), at(10, 7), at(20, 9), at(40, 12), at(130, 20)}
	got := Bin(samples, t0, t0.Add(2*time.Hour), 4, 30*time.Minute)
	want := []float64{9, 12, 12, math.NaN()}
	for i := range want {
		if isNaN(want[i]) != isNaN(got[i]) || (!isNaN(want[i]) && want[i] != got[i]) {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}

func TestBinUsesLeadInForTheFirstColumn(t *testing.T) {
	got := Bin([]Sample{at(-5, 42)}, t0, t0.Add(time.Hour), 2, 30*time.Minute)
	if got[0] != 42 || !isNaN(got[1]) {
		t.Fatalf("got %v", got)
	}
}

func TestBinHeartbeatKeepsALineContinuous(t *testing.T) {
	var s []Sample
	for m := -15; m <= 360; m += 15 {
		s = append(s, at(m, 33))
	}
	for _, cols := range []int{6, 24, 36, 72, 144} {
		for i, v := range Bin(s, t0, t0.Add(6*time.Hour), cols, BinHold) {
			if v != 33 {
				t.Fatalf("cols=%d col %d = %v", cols, i, v)
			}
		}
	}
}

func TestBinNoSamplesAtAllIsAllGaps(t *testing.T) {
	for _, v := range Bin(nil, t0, t0.Add(time.Hour), 5, time.Hour) {
		if !isNaN(v) {
			t.Fatal("expected gaps")
		}
	}
	if got := Bin(nil, t0, t0, 3, time.Hour); len(got) != 3 {
		t.Fatalf("len %d", len(got))
	}
}

// With the production hold a 25-minute silence is a visible gap, not a line drawn through time.
func TestBinProductionHoldShowsShortGaps(t *testing.T) {
	if BinHold != 16*time.Minute {
		t.Fatalf("BinHold = %v, want 16m", BinHold)
	}
	got := Bin([]Sample{at(0, 10), at(25, 12)}, t0, t0.Add(40*time.Minute), 40, BinHold)
	for i, v := range got {
		switch {
		case i <= 16:
			if v != 10 {
				t.Fatalf("col %d = %v, want 10", i, v)
			}
		case i <= 24:
			if !isNaN(v) {
				t.Fatalf("col %d = %v, want a gap", i, v)
			}
		default:
			if v != 12 {
				t.Fatalf("col %d = %v, want 12", i, v)
			}
		}
	}
}

func TestPeakAndHits(t *testing.T) {
	nan := math.NaN()
	peak, hits := PeakAndHits([]float64{10, 99.6, 100, 100, nan, 100, 50, 100})
	if peak != 100 || hits != 2 {
		t.Fatalf("peak=%v hits=%d", peak, hits)
	}
	if p, h := PeakAndHits(nil); p != 0 || h != 0 {
		t.Fatal("empty")
	}
}
