package tui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkDev82/limitly/internal/config"
	"github.com/MarkDev82/limitly/internal/usage"
)

func width(s string) int { return lipgloss.Width(s) }

// fit truncates (with an ellipsis) or right-pads a possibly styled string so
// it occupies exactly w columns.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	sw := width(s)
	if sw > w {
		return ansi.Truncate(s, w, "…")
	}
	return s + strings.Repeat(" ", w-sw)
}

// clip truncates but never pads.
func clip(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if width(s) > w {
		return ansi.Truncate(s, w, "…")
	}
	return s
}

// spread puts left and right at the two ends of a w-column line.
func spread(left, right string, w int) string {
	gap := w - width(left) - width(right)
	if gap < 1 {
		return clip(left, w)
	}
	return left + strings.Repeat(" ", gap) + right
}

// wrap word-wraps plain text to w columns.
func wrap(s string, w int) []string {
	if w < 4 {
		w = 4
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		words := strings.Fields(para)
		line := ""
		for _, wd := range words {
			for width(wd) > w { // very long token
				if line != "" {
					out = append(out, line)
					line = ""
				}
				out = append(out, ansi.Truncate(wd, w, ""))
				wd = ansi.Cut(wd, w, width(wd))
			}
			switch {
			case line == "":
				line = wd
			case width(line)+1+width(wd) <= w:
				line += " " + wd
			default:
				out = append(out, line)
				line = wd
			}
		}
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

var partial = []string{"", "▏", "▎", "▍", "▌", "▋", "▊", "▉"}

// bar draws a w-cell progress bar filled to fillPct with 1/8-cell precision.
// A nil colour uses the terminal's own foreground colour.
func bar(w int, fillPct float64, c color.Color) string {
	if w < 1 {
		return ""
	}
	ink := func(s string) string {
		if c == nil {
			return s
		}
		return paint(s, c)
	}
	if fillPct < 0 {
		fillPct = 0
	}
	if fillPct > 100 {
		fillPct = 100
	}
	total := fillPct / 100 * float64(w)
	full := int(total)
	idx := int((total-float64(full))*8 + 0.5)
	if idx >= 8 {
		full++
		idx = 0
	}
	if fillPct > 0 && full == 0 && idx == 0 {
		idx = 1 // a sliver, so non-zero usage is never invisible
	}
	if full > w {
		full = w
	}
	var b strings.Builder
	b.WriteString(ink(strings.Repeat("█", full)))
	used := full
	if idx > 0 && full < w {
		b.WriteString(ink(partial[idx]))
		used++
	}
	if w-used > 0 {
		b.WriteString(paint(strings.Repeat("░", w-used), cTrack))
	}
	return b.String()
}

func pctText(p float64) string {
	switch {
	case p <= 0:
		return "0%"
	case p < 1:
		return "<1%"
	default:
		return fmt.Sprintf("%.0f%%", p)
	}
}

// absTime formats a moment in the given zone (nil: the computer's own), as short as possible.
func absTime(t, now time.Time, loc *time.Location) string {
	if loc == nil {
		loc = time.Local
	}
	t = t.In(loc)
	n := now.In(loc)
	switch {
	case t.YearDay() == n.YearDay() && t.Year() == n.Year():
		return t.Format("15:04")
	case t.Sub(n) < 6*24*time.Hour:
		return t.Format("Mon 15:04")
	default:
		return t.Format("2 Jan 15:04")
	}
}

// resetText is the right-hand text of a meter row.
func resetText(m usage.Meter, now time.Time, format string, loc *time.Location) (text string, muted bool) {
	if _, rolled := m.Effective(now); rolled {
		return "window reset", true
	}
	d, ok := m.UntilReset(now)
	if !ok {
		if m.Note != "" {
			return m.Note, true
		}
		return "idle", true
	}
	switch format {
	case config.TimeAbsolute:
		return "↻ " + absTime(*m.ResetsAt, now, loc), false
	case config.TimeBoth:
		return "↻ " + usage.Countdown(d) + " · " + absTime(*m.ResetsAt, now, loc), false
	default:
		return "↻ " + usage.Countdown(d), false
	}
}
