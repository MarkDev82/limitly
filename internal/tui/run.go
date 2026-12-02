package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkDev82/limitly/internal/config"
)

// Run opens the interactive panel and blocks until the user quits. note, when
// not empty, is shown for a few seconds at startup (for example "your settings
// file was unreadable").
func Run(version string, cfg *config.Config, note string) error {
	m := New(version, cfg).(*model)
	if note != "" {
		m.setToastFor(note, 9*time.Second)
	}
	final, err := tea.NewProgram(m).Run()
	if fm, ok := final.(*model); ok {
		fm.flush() // a last try at any setting that could not be saved earlier
	}
	return err
}

// Render draws one frame of the panel from the cached data, without starting
// the program: used by `limitly render` for screenshots and by tests.
func Render(version string, cfg *config.Config, w, h int, tabName string, color bool) string {
	m := New(version, cfg).(*model)
	m.w, m.h = w, h
	m.now = time.Now()
	if t, ok := tabByName(tabName); ok {
		m.tab = t
	}
	m.clamp()
	lines, _ := m.screen()
	out := joinLines(lines)
	if !color {
		out = ansi.Strip(out)
	}
	return strings.TrimRight(out, "\n")
}
