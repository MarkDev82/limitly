package chart

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

var nan = math.NaN()

func TestLevel(t *testing.T) {
	cases := []struct {
		v, max float64
		want   int
	}{{0, 1, 0}, {-3, 1, 0}, {nan, 1, 0}, {0.001, 1, 1}, {0.0625, 1, 1}, {0.125, 1, 1}, {0.5, 1, 4}, {1, 1, 8}, {7, 1, 8}, {5, 0, 0}}
	for _, c := range cases {
		if got := Level(c.v, c.max); got != c.want {
			t.Errorf("Level(%v,%v)=%d want %d", c.v, c.max, got, c.want)
		}
	}
}

func TestSparkline(t *testing.T) {
	got := Sparkline([]float64{0, .125, .25, .375, .5, .625, .75, .875, 1}, 1)
	if got != " ▁▂▃▄▅▆▇█" {
		t.Errorf("ramp: %q", got)
	}
	if got := Sparkline([]float64{1, nan, 0}, 1); got != "█· " {
		t.Errorf("gap: %q", got)
	}
}

func TestAreaTwoRows(t *testing.T) {
	got := Area([]float64{0, .25, .5, .75, 1}, 1, 2)
	want := []string{"   ▄█", " ▄███"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestAreaGapAndTinyValue(t *testing.T) {
	got := Area([]float64{nan, 0.001, 0}, 1, 3)
	want := []string{"   ", "   ", "·▁ "}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestEveryRowHasExactlyOneCellPerValue(t *testing.T) {
	vals := []float64{0, 1, .3, nan, 7, .99, 0.0001}
	for rows := 1; rows <= 7; rows++ {
		for _, l := range Area(vals, 1, rows) {
			if utf8.RuneCountInString(l) != len(vals) {
				t.Fatalf("rows=%d line %q has %d cells", rows, l, utf8.RuneCountInString(l))
			}
		}
	}
}

func TestAreaIsMonotonicInValue(t *testing.T) {
	// the number of filled eighths in a column never decreases as the value grows
	prev := -1
	for i := 0; i <= 100; i++ {
		col := Area([]float64{float64(i) / 100}, 1, 5)
		filled := 0
		for r := len(col) - 1; r >= 0; r-- {
			filled += strings.IndexRune(string(eighths[:]), []rune(col[r])[0])
		}
		if filled < prev {
			t.Fatalf("value %d%% filled %d < previous %d", i, filled, prev)
		}
		prev = filled
	}
}

func TestColumns(t *testing.T) {
	got := Columns([]float64{1, 0.5, 0}, 1, 2, 2, 1)
	// 3 values, 2 cells each, 1 blank between them: 2+1+2+1+2 = 8 cells.
	// 100% fills both rows; 50% of 2 rows is exactly the bottom row.
	want := []string{"██      ", "██ ██   "}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestHeat(t *testing.T) {
	got := Heat([]float64{0, 1, 4, 9, 16, nan}, 16, 1)
	// sqrt scale: 1/16 -> .25 -> ceil(1.0)=1 ░ ; 4/16 -> .5 -> 2 ▒ ; 9/16 -> .75 -> 3 ▓ ; 16/16 -> 4 █
	if got != " ░▒▓█·" {
		t.Errorf("got %q", got)
	}
	if got := Heat([]float64{0, 16}, 16, 2); got != "  ██" {
		t.Errorf("cellW=2: %q", got)
	}
}

func TestResample(t *testing.T) {
	in := []float64{1, 5, 2, 8, 3, 3}
	if got := Resample(in, 3, AggMax); !reflect.DeepEqual(got, []float64{5, 8, 3}) {
		t.Errorf("max: %v", got)
	}
	if got := Resample(in, 3, AggSum); !reflect.DeepEqual(got, []float64{6, 10, 6}) {
		t.Errorf("sum: %v", got)
	}
	// stretching repeats the nearest value instead of leaving holes
	if got := Resample([]float64{4, 9}, 4, AggMax); !reflect.DeepEqual(got, []float64{4, 4, 9, 9}) {
		t.Errorf("stretch: %v", got)
	}
	got := Resample([]float64{nan, nan, 3, nan}, 2, AggMax)
	if !math.IsNaN(got[0]) || got[1] != 3 {
		t.Errorf("gaps: %v", got)
	}
}

func TestNiceMaxAndCount(t *testing.T) {
	for in, want := range map[float64]float64{0: 1, 0.8: 1, 1.2: 2, 2.2: 2.5, 3: 5, 7: 10, 130: 200, 2_100_000: 2_500_000} {
		if got := NiceMax(in); math.Abs(got-want) > 1e-9 {
			t.Errorf("NiceMax(%v)=%v want %v", in, got, want)
		}
	}
	for in, want := range map[float64]string{0: "0", 950: "950", 1200: "1.2k", 12300: "12k", 640000: "640k", 4_100_000: "4.1M", 6_000_000: "6M", 2.2e9: "2.2B"} {
		if got := Count(in); got != want {
			t.Errorf("Count(%v)=%q want %q", in, got, want)
		}
	}
}

func TestAxis(t *testing.T) {
	week := []string{"14:00", "18:00", "22:00", "02:00", "06:00", "10:00", "now"}
	cases := []struct {
		w      int
		labels []string
		want   string
	}{
		{72, week, "14:00      18:00       22:00      02:00       06:00      10:00       now"},
		{30, week, "14:00    22:00    06:00    now"},
		{8, []string{"14:00", "now"}, "     now"},
		{12, []string{"14:00", "now"}, "14:00    now"},
		{5, []string{"abcdefgh"}, "     "},
		{6, nil, "      "},
	}
	for _, c := range cases {
		got := Axis(c.w, c.labels)
		if utf8.RuneCountInString(got) != c.w {
			t.Errorf("Axis(%d) has %d cells", c.w, utf8.RuneCountInString(got))
		}
		if got != c.want {
			t.Errorf("Axis(%d, %v)\n got %q\nwant %q", c.w, c.labels, got, c.want)
		}
	}
}
