package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkDev82/clean_usage/internal/config"
)

// Run opens the interactive panel and blocks until the user quits.
func Run(version string, cfg *config.Config) error {
	_, err := tea.NewProgram(New(version, cfg)).Run()
	return err
}

// Render draws one frame of the panel from the cached data, without starting
// the program: used by `cleanusage render` for screenshots and by tests.
func Render(version string, cfg *config.Config, w, h int, settings bool, color bool) string {
	m := New(version, cfg).(*model)
	m.w, m.h = w, h
	m.now = time.Now()
	if settings {
		m.tab = tabSettings
	}
	m.clamp()
	lines, _ := m.screen()
	out := joinLines(lines)
	if !color {
		out = ansi.Strip(out)
	}
	return strings.TrimRight(out, "\n")
}
