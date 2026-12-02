package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"

	"github.com/MarkDev82/clean_usage/internal/provider"
)

// The panel is monochrome: the terminal's own foreground colour for primary
// text, neutral greys (r = g = b) for everything secondary, bold and reverse
// video for emphasis. Colour is reserved for providers (the frame and the name
// of their card), so each provider added later has an identity colour that
// nothing else in the interface competes with.
var (
	cSoft          = lipgloss.Color("#A3A3A3") // secondary text
	cDim           = lipgloss.Color("#737373") // tertiary text, key hints
	cFrame         = lipgloss.Color("#525252") // neutral borders and rules
	cTrack         = lipgloss.Color("#404040") // the empty part of a bar
	cSelBg         = lipgloss.Color("#2B2B2B") // the selected settings row...
	cSelFg         = lipgloss.Color("#F5F5F5") // ...and its text (explicit, so it reads on any terminal theme)
	cNeutralAccent = lipgloss.Color("#A3A3A3") // identity colour for a provider that declares none
)

// accentOf returns a provider's identity colour, falling back to a neutral grey.
func accentOf(p provider.Provider) color.Color {
	h := p.Accent()
	if len(h) == 7 && h[0] == '#' {
		ok := true
		for _, r := range h[1:] {
			if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F') {
				ok = false
			}
		}
		if ok {
			return lipgloss.Color(h)
		}
	}
	return cNeutralAccent
}

func fg(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

func paint(s string, c color.Color) string {
	if s == "" {
		return ""
	}
	return fg(c).Render(s)
}

func boldc(s string, c color.Color) string {
	if s == "" {
		return ""
	}
	return fg(c).Bold(true).Render(s)
}

func bold(s string) string {
	if s == "" {
		return ""
	}
	return lipgloss.NewStyle().Bold(true).Render(s)
}

// reverse is highlighted text: the terminal's colours swapped, so it reads on
// dark and light themes alike.
func reverse(s string) string {
	if s == "" {
		return ""
	}
	return lipgloss.NewStyle().Reverse(true).Bold(true).Render(s)
}

func normal(s string) string { return s } // the terminal's own foreground colour
func dim(s string) string    { return paint(s, cDim) }
func soft(s string) string   { return paint(s, cSoft) }

// emphasize turns up the visual weight of a percentage as the limit gets close:
// plain, then bold from 60 % used, then highlighted from 85 % used.
func emphasize(s string, usedPct float64) string {
	switch {
	case usedPct >= 85:
		return reverse(s)
	case usedPct >= 60:
		return bold(s)
	default:
		return s
	}
}
