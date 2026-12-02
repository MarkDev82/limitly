// Package chart draws small monochrome charts as plain strings: sparklines,
// area charts, column charts and shaded heat strips, built only from the glyph
// family limitly already uses (the eighth blocks of its progress bars and the
// shade blocks).
//
// REFERENCE IMPLEMENTATION for the limitly plan (v0.6.0). The real package
// lives at internal/chart and must behave exactly like this one; chart_test.go
// here is the specification. No colour, no ANSI, no Lip Gloss: the TUI paints
// the returned strings with its grey styles, so the "colour only for providers"
// rule cannot be broken from in here.
package chart

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

// eighths are the vertical block glyphs, bottom-up. Index 0 is a blank.
var eighths = [...]rune{' ', '▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

// shades are the five levels of a heat map.
var shades = [...]rune{' ', '░', '▒', '▓', '█'}

// Gap marks a cell with no data. It is not a zero: "limitly was not running".
const Gap = '·'

// Level maps v in [0,max] to 0..8. 0 only for v <= 0; any positive value gets at
// least 1, so activity is never invisible. NaN is 0 (callers handle gaps).
func Level(v, max float64) int {
	if math.IsNaN(v) || v <= 0 || max <= 0 {
		return 0
	}
	l := int(math.Round(v / max * 8))
	return min(max8(l, 1), 8)
}

func max8(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// Sparkline draws one cell per value, scaled to [0,max]. NaN draws a Gap.
func Sparkline(vals []float64, max float64) string {
	var b strings.Builder
	for _, v := range vals {
		if math.IsNaN(v) {
			b.WriteRune(Gap)
			continue
		}
		b.WriteRune(eighths[Level(v, max)])
	}
	return b.String()
}

// Area draws a block chart of len(vals) columns and `rows` rows (top row first).
// Each row adds 8 levels, so 5 rows resolve 40 steps. A NaN column draws a Gap on
// the bottom row only.
func Area(vals []float64, max float64, rows int) []string {
	if rows < 1 {
		rows = 1
	}
	out := make([][]rune, rows)
	for r := range out {
		out[r] = make([]rune, len(vals))
	}
	for x, v := range vals {
		if math.IsNaN(v) {
			for r := 0; r < rows; r++ {
				out[r][x] = ' '
			}
			out[rows-1][x] = Gap
			continue
		}
		total := 0
		if v > 0 && max > 0 {
			total = max8(int(math.Round(math.Min(v, max)/max*float64(rows*8))), 1)
		}
		for r := 0; r < rows; r++ {
			fromBottom := rows - 1 - r
			fill := total - fromBottom*8
			fill = min(max8(fill, 0), 8)
			out[r][x] = eighths[fill]
		}
	}
	lines := make([]string, rows)
	for r := range out {
		lines[r] = string(out[r])
	}
	return lines
}

// Columns draws vertical bars: every value is colW cells wide and bars are
// separated by `gap` blank cells. Returns `rows` lines, top first.
func Columns(vals []float64, max float64, rows, colW, gap int) []string {
	if colW < 1 {
		colW = 1
	}
	var wide []float64
	for i, v := range vals {
		for k := 0; k < colW; k++ {
			wide = append(wide, v)
		}
		if i < len(vals)-1 {
			for k := 0; k < gap; k++ {
				wide = append(wide, 0)
			}
		}
	}
	lines := Area(wide, max, rows)
	// the spacer columns hold 0 -> blank already; a NaN value keeps its Gap
	return lines
}

// Heat draws a strip of shaded cells (cellW cells per value). Levels use a square-root
// scale so that a few very busy hours do not wash out everything else.
func Heat(vals []float64, max float64, cellW int) string {
	if cellW < 1 {
		cellW = 1
	}
	var b strings.Builder
	for _, v := range vals {
		g := shades[0]
		switch {
		case math.IsNaN(v):
			g = Gap
		case v > 0 && max > 0:
			g = shades[min(max8(int(math.Ceil(4*math.Sqrt(math.Min(v, max)/max))), 1), 4)]
		}
		b.WriteString(strings.Repeat(string(g), cellW))
	}
	return b.String()
}

var partials = [...]rune{0, '▏', '▎', '▍', '▌', '▋', '▊', '▉'}

// Projection draws a progress bar of w cells for a forecast: █ (with eighth-cell
// precision) up to `used`, ▒ from there up to `projected` (where the meter is
// expected to be at the reset, capped at 100), ░ for the rest. Both in percent.
func Projection(w int, used, projected float64) string {
	if w < 1 {
		return ""
	}
	used = math.Max(0, math.Min(100, used))
	projected = math.Max(used, math.Min(100, projected))
	total := used / 100 * float64(w)
	full := int(total)
	idx := int((total-float64(full))*8 + 0.5)
	if idx >= 8 {
		full++
		idx = 0
	}
	if used > 0 && full == 0 && idx == 0 {
		idx = 1
	}
	var b strings.Builder
	b.WriteString(strings.Repeat("█", min(full, w)))
	cells := min(full, w)
	if idx > 0 && cells < w {
		b.WriteRune(partials[idx])
		cells++
	}
	end := int(math.Round(projected / 100 * float64(w)))
	if end > cells {
		b.WriteString(strings.Repeat("▒", end-cells))
		cells = end
	}
	if w > cells {
		b.WriteString(strings.Repeat("░", w-cells))
	}
	return b.String()
}

// Agg says how Resample combines the values that fall into one output cell.
type Agg int

const (
	AggMax Agg = iota // utilisation: keep the spikes
	AggSum            // tokens: add them up
)

// Resample reduces (or stretches) vals to exactly w cells. An output cell is NaN
// only when all of its inputs are NaN.
func Resample(vals []float64, w int, agg Agg) []float64 {
	out := make([]float64, w)
	n := len(vals)
	for i := range out {
		lo := i * n / w
		hi := (i + 1) * n / w
		if hi <= lo {
			hi = lo + 1
		}
		if lo >= n {
			lo = n - 1
		}
		hi = min(hi, n)
		acc, seen := 0.0, false
		for _, v := range vals[lo:hi] {
			if math.IsNaN(v) {
				continue
			}
			if !seen {
				acc, seen = v, true
				continue
			}
			if agg == AggSum {
				acc += v
			} else if v > acc {
				acc = v
			}
		}
		if !seen {
			acc = math.NaN()
		}
		out[i] = acc
	}
	return out
}

// Axis lays labels out along a row of w cells: the first label starts at the left
// edge, the last one ends at the right edge, the others are spread in between.
// When neighbours would touch (less than one blank cell apart) the labels are
// thinned out (every 2nd, 3rd, ... one) until they fit; the first and the last
// are always the last to go. The result has exactly w cells.
func Axis(w int, labels []string) string {
	row := []rune(strings.Repeat(" ", w))
	n := len(labels)
	if n == 0 || w < 1 {
		return string(row)
	}
	ln := func(i int) int { return utf8.RuneCountInString(labels[i]) }
	pos := func(i int) int {
		switch {
		case i == 0:
			return 0
		case i == n-1:
			return w - ln(i)
		default:
			return i * (w - ln(n-1)) / (n - 1)
		}
	}
	ok := func(keep []int) bool {
		end := -2
		for _, i := range keep {
			p := pos(i)
			if p < 0 || p+ln(i) > w || p < end+2 {
				return false
			}
			end = p + ln(i) - 1
		}
		return true
	}
	var pick []int
	for s := 1; s <= max(n-1, 1) && pick == nil; s++ {
		var keep []int
		for i := 0; i < n-1; i += s {
			keep = append(keep, i)
		}
		keep = append(keep, n-1)
		if n == 1 {
			keep = []int{0}
		}
		if ok(keep) {
			pick = keep
		}
	}
	if pick == nil {
		for _, c := range [][]int{{0, n - 1}, {n - 1}, {0}} {
			if ok(c) {
				pick = c
				break
			}
		}
	}
	for _, i := range pick {
		copy(row[pos(i):], []rune(labels[i]))
	}
	return string(row)
}

// NiceMax rounds v up to a tidy axis maximum (1, 2, 2.5, 5 or 10 times a power of ten).
func NiceMax(v float64) float64 {
	if v <= 0 || math.IsNaN(v) {
		return 1
	}
	exp := math.Pow(10, math.Floor(math.Log10(v)))
	for _, m := range []float64{1, 2, 2.5, 5, 10} {
		if v <= m*exp {
			return m * exp
		}
	}
	return 10 * exp
}

// Count formats a token count: 950, 12.3k, 4.1M, 2.2B.
func Count(n float64) string {
	switch {
	case n >= 1e9:
		return trim(fmt.Sprintf("%.1f", n/1e9)) + "B"
	case n >= 1e6:
		return trim(fmt.Sprintf("%.1f", n/1e6)) + "M"
	case n >= 1e4:
		return trim(fmt.Sprintf("%.0f", n/1e3)) + "k"
	case n >= 1e3:
		return trim(fmt.Sprintf("%.1f", n/1e3)) + "k"
	default:
		return fmt.Sprintf("%.0f", n)
	}
}

func trim(s string) string {
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}
