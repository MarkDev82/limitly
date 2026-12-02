package chart

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestProjection(t *testing.T) {
	cases := []struct {
		w          int
		used, proj float64
		want       string
	}{
		{10, 0, 0, "░░░░░░░░░░"},
		{10, 50, 50, "█████░░░░░"},
		{10, 50, 80, "█████▒▒▒░░"},
		{10, 30, 100, "███▒▒▒▒▒▒▒"},
		{10, 100, 100, "██████████"},
		{10, 35, 35, "███▌░░░░░░"},
		{10, 1, 1, "▏░░░░░░░░░"},   // a sliver, so non-zero usage is never invisible
		{10, 40, 20, "████░░░░░░"}, // projection below usage is clamped up
	}
	for _, c := range cases {
		got := Projection(c.w, c.used, c.proj)
		if got != c.want {
			t.Errorf("Projection(%d,%v,%v)=%q want %q", c.w, c.used, c.proj, got, c.want)
		}
		if utf8.RuneCountInString(got) != c.w {
			t.Errorf("width of %q is %d, want %d", got, utf8.RuneCountInString(got), c.w)
		}
	}
	for w := 1; w < 40; w++ {
		for _, u := range []float64{0, 0.4, 7, 33.3, 99.9, 100} {
			if g := Projection(w, u, u+25); utf8.RuneCountInString(g) != w || strings.ContainsRune(g, ' ') {
				t.Fatalf("bad bar w=%d used=%v: %q", w, u, g)
			}
		}
	}
}
