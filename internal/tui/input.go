package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/MarkDev82/limitly/internal/config"
)

func (m *model) setTab(t tab) {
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
	m.scroll = min(max(m.scroll, 0), max(0, m.usageContentHeight()-bodyH))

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
		m.setTab((m.tab + 1) % 2)
		return m, nil
	case "shift+tab":
		m.setTab((m.tab + 1) % 2)
		return m, nil
	case "r", "f5":
		return m, m.refreshAll()
	case "v":
		m.toggleDisplay()
		return m, nil
	case "u":
		return m, m.updateNow()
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
			m.setTab(tabUsage)
		case "right", "l":
			// an arrow must never run an action (restore defaults, install...)
			if rows := m.settingsRows(); m.sel >= 0 && m.sel < len(rows) && rows[m.sel].kind == rowAction {
				return m, nil
			}
			return m, m.activate(+1)
		case "1":
			m.setTab(tabUsage)
		}
		return m, nil
	}

	bodyH := max(1, m.h-3)
	switch s {
	case "up", "k":
		m.scroll--
	case "down", "j":
		m.scroll++
	case "pgup":
		m.scroll -= bodyH - 1
	case "pgdown", "space", " ":
		m.scroll += bodyH - 1
	case "home", "g":
		m.scroll = 0
	case "end", "G":
		m.scroll = 1 << 20
	case "right", "l", "2":
		m.setTab(tabSettings)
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
	case hitTabUsage:
		m.setTab(tabUsage)
	case hitTabSettings:
		m.setTab(tabSettings)
	case hitRefresh:
		return m, m.refreshAll()
	case hitDisplay:
		m.toggleDisplay()
	case hitRow:
		m.sel = h.arg
		return m, m.activate(0)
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
		m.scroll += step
	}
	m.clamp()
	return m, nil
}
