package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// Palette: mid-tones that stay readable on both dark and light terminals.
var (
	cBrand = lipgloss.Color("#B794F6")
	cDim   = lipgloss.Color("#6B7280")
	cSoft  = lipgloss.Color("#9CA3AF")
	cFrame = lipgloss.Color("#4B5563")
	cTrack = lipgloss.Color("#3B4252")
	cGood  = lipgloss.Color("#5BD08F")
	cWarn  = lipgloss.Color("#E9B949")
	cBad   = lipgloss.Color("#EF6461")
	cSelBg = lipgloss.Color("#2A2F3A")
	cInk   = lipgloss.Color("#111827")
)

var accents = map[string]color.Color{
	"claude": lipgloss.Color("#D97757"),
	"codex":  lipgloss.Color("#10A37F"),
	"agy":    lipgloss.Color("#60A5FA"),
}

func accent(id string) color.Color {
	if c, ok := accents[id]; ok {
		return c
	}
	return cBrand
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

func dim(s string) string  { return paint(s, cDim) }
func soft(s string) string { return paint(s, cSoft) }

// pill renders text on a coloured background (used for the active tab).
func pill(s string, bg color.Color) string {
	return lipgloss.NewStyle().Background(bg).Foreground(cInk).Bold(true).Render(s)
}

// levelColor maps "% used" to a traffic-light colour.
func levelColor(usedPct float64) color.Color {
	switch {
	case usedPct >= 85:
		return cBad
	case usedPct >= 60:
		return cWarn
	default:
		return cGood
	}
}
