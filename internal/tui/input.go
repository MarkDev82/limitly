package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkDev82/limitly/internal/config"
)

func (m *model) setTab(t tab) {
	if t == tabTokens && m.tab != tabTokens && m.now.Sub(m.fcAt) > 30*time.Second {
		m.fcDirty = true
	}
	if t == tabHistory && m.tab != tabHistory && m.now.Sub(m.hAt) > 30*time.Second {
		m.hDirty = true
	}
	m.tab = t
	m.clamp()
}

func (m *model) toggleDisplay() {
	target := config.DisplayRemaining
	if m.cfg.Display == config.DisplayRemaining {
		target = config.DisplayUsed
	}
	m.change(func(c *config.Config) { c.Display = target })
}

// clamp keeps every scroll offset and the selection inside their ranges.
func (m *model) clamp() {
	if m.w < minW || m.h < minH {
		return
	}
	bodyH := m.h - 3
	for _, t := range []tab{tabUsage, tabTokens, tabHistory} {
		m.scrolls[t] = min(max(m.scrolls[t], 0), max(0, m.contentHeight(t)-bodyH))
	}

	rows := m.settingsRows()
	m.sel = min(max(m.sel, 0), len(rows)-1)
	if !rows[m.sel].selectable() {
		if n := m.nextSelectable(rows, m.sel, +1); n >= 0 {
			m.sel = n
		} else if n := m.nextSelectable(rows, m.sel, -1); n >= 0 {
			m.sel = n
		}
	}
	m.sscroll = min(max(m.sscroll, 0), max(0, len(rows)-bodyH))
}

// nextSelectable returns the next selectable row index in direction dir, or -1.
func (m *model) nextSelectable(rows []row, from, dir int) int {
	for i := from + dir; i >= 0 && i < len(rows); i += dir {
		if rows[i].selectable() {
			return i
		}
	}
	return -1
}

func (m *model) moveSel(dir int) {
	rows := m.settingsRows()
	if n := m.nextSelectable(rows, m.sel, dir); n >= 0 {
		m.sel = n
	}
	m.ensureVisible()
}

func (m *model) activate(dir int) tea.Cmd {
	rows := m.settingsRows()
	if m.sel < 0 || m.sel >= len(rows) || rows[m.sel].act == nil {
		return nil
	}
	cmd := rows[m.sel].act(dir)
	m.clamp()
	return tea.Batch(cmd, m.startDue(false))
}

func (m *model) onKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	s := k.String()
	switch s {
	case "ctrl+c", "q":
		m.flush()
		return m, tea.Quit
	case "tab":
		m.setTab((m.tab + 1) % numTabs)
		return m, nil
	case "shift+tab":
		m.setTab((m.tab + numTabs - 1) % numTabs)
		return m, nil
	case "1", "2", "3", "4":
		m.setTab(tab(s[0] - '1'))
		return m, nil
	case "r", "f5":
		return m, m.refreshAll()
	case "v":
		m.toggleDisplay()
		return m, nil
	case "u":
		return m, m.updateNow()
	case "[", "]":
		if m.tab == tabHistory {
			if s == "[" {
				m.setRange(m.hrange - 1)
			} else {
				m.setRange(m.hrange + 1)
			}
			return m, nil
		}
	}

	if m.tab == tabSettings {
		switch s {
		case "esc":
			m.setTab(tabUsage)
		case "up", "k":
			m.moveSel(-1)
		case "down", "j":
			m.moveSel(+1)
		case "home", "g":
			rows := m.settingsRows()
			m.sel = -1
			if n := m.nextSelectable(rows, -1, +1); n >= 0 {
				m.sel = n
			}
			m.sscroll = 0
			m.clamp()
		case "end", "G":
			rows := m.settingsRows()
			if n := m.nextSelectable(rows, len(rows), -1); n >= 0 {
				m.sel = n
			}
			m.ensureVisible()
		case "pgup":
			for i := 0; i < max(1, m.h-4); i++ {
				m.moveSel(-1)
			}
		case "pgdown":
			for i := 0; i < max(1, m.h-4); i++ {
				m.moveSel(+1)
			}
		case "enter", "space", " ":
			return m, m.activate(0)
		case "left", "h":
			rows := m.settingsRows()
			if m.sel >= 0 && m.sel < len(rows) && rows[m.sel].kind != rowAction {
				return m, m.activate(-1)
			}
			m.setTab(tabHistory) // an action row: the arrow moves between tabs instead
		case "right", "l":
			// an arrow must never run an action (restore defaults, install...)
			if rows := m.settingsRows(); m.sel >= 0 && m.sel < len(rows) && rows[m.sel].kind == rowAction {
				return m, nil
			}
			return m, m.activate(+1)
		}
		return m, nil
	}

	bodyH := max(1, m.h-3)
	sc := &m.scrolls[m.tab]
	switch s {
	case "up", "k":
		*sc--
	case "down", "j":
		*sc++
	case "pgup":
		*sc -= bodyH - 1
	case "pgdown", "space", " ":
		*sc += bodyH - 1
	case "home", "g":
		*sc = 0
	case "end", "G":
		*sc = 1 << 20
	case "right", "l":
		m.setTab((m.tab + 1) % numTabs)
	case "left", "h":
		m.setTab((m.tab + numTabs - 1) % numTabs)
	}
	m.clamp()
	return m, nil
}

func (m *model) onClick(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	mm := msg.Mouse()
	if mm.Button != tea.MouseLeft {
		return m, nil
	}
	_, hits := m.screen()
	h, ok := hitAt(hits, mm.X, mm.Y)
	if !ok {
		return m, nil
	}
	switch h.kind {
	case hitTab:
		m.setTab(tab(h.arg))
	case hitRefresh:
		return m, m.refreshAll()
	case hitDisplay:
		m.toggleDisplay()
	case hitRow:
		m.sel = h.arg
		return m, m.activate(0)
	case hitRange:
		m.setRange(h.arg)
	case hitUpdate:
		return m, m.updateNow()
	}
	return m, nil
}

func (m *model) onWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	step := 3
	switch msg.Mouse().Button {
	case tea.MouseWheelUp:
		step = -3
	case tea.MouseWheelDown:
		step = 3
	default:
		return m, nil
	}
	if m.tab == tabSettings {
		m.sscroll += step
	} else {
		m.scrolls[m.tab] += step
	}
	m.clamp()
	return m, nil
}
