package tui

import (
	"fmt"
	"image/color"
	"os"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/MarkDev82/limitly/internal/config"
)

type rowKind int

const (
	rowSection rowKind = iota
	rowSpacer
	rowToggle
	rowChoice
	rowAction
	rowNote
)

type row struct {
	kind   rowKind
	label  string
	detail string
	value  string // choice: current value
	on     bool   // toggle state
	accent color.Color
	// act runs the row. dir is 0 for enter/space/click and -1/+1 for ←/→.
	act func(dir int) tea.Cmd
}

func (r row) selectable() bool {
	return r.kind == rowToggle || r.kind == rowChoice || r.kind == rowAction
}

func shortErr(err error) string {
	s := strings.Join(strings.Fields(err.Error()), " ")
	if len(s) > 60 {
		s = s[:60] + "…"
	}
	return s
}

func refreshLabel(secs int) string {
	switch {
	case secs == 0:
		return "manual"
	case secs%60 == 0:
		return fmt.Sprintf("%d min", secs/60)
	default:
		return fmt.Sprintf("%d s", secs)
	}
}

func displayLabel(d string) string {
	if d == config.DisplayRemaining {
		return "left"
	}
	return "used"
}

// cycle moves through a list of choices. dir 0 behaves like +1.
func cycle[T comparable](list []T, cur T, dir int) T {
	i := slices.Index(list, cur)
	if i < 0 {
		return list[0]
	}
	if dir == 0 {
		dir = 1
	}
	return list[((i+dir)%len(list)+len(list))%len(list)]
}

// toggleRow builds a switch. `on` is what the user is looking at, so the new
// value is assigned explicitly rather than flipped on top of whatever another
// window may have saved in the meantime.
func (m *model) toggleRow(label string, on bool, set func(c *config.Config, v bool), after func(v bool)) row {
	return row{kind: rowToggle, label: label, on: on, act: func(dir int) tea.Cmd {
		v := !on
		switch {
		case dir < 0:
			v = false
		case dir > 0:
			v = true
		}
		m.change(func(c *config.Config) { set(c, v) })
		if after != nil {
			after(v)
		}
		return nil
	}}
}

func shortPath(p string) string {
	if h, err := os.UserHomeDir(); err == nil && h != "" && strings.HasPrefix(strings.ToLower(p), strings.ToLower(h)) {
		return "~" + p[len(h):]
	}
	return p
}

func (m *model) settingsRows() []row {
	cfg := m.cfg
	var rows []row
	// the reassurance the user asked for lives in the title, so it shows at any width
	rows = append(rows, row{kind: rowSection, label: "General", detail: "changes are saved automatically"})

	curRefresh, curDisplay, curTime := cfg.RefreshSecs, cfg.Display, cfg.TimeFormat
	rows = append(rows, row{kind: rowChoice, label: "Refresh every", value: refreshLabel(curRefresh), act: func(dir int) tea.Cmd {
		target := cycle(config.RefreshChoices, curRefresh, dir)
		m.change(func(c *config.Config) { c.RefreshSecs = target })
		for id, s := range m.snaps {
			if iv := m.intervalFor(id); iv > 0 {
				m.nextDue[id] = s.FetchedAt.Add(iv)
			} else {
				m.nextDue[id] = farFuture
			}
		}
		return m.startDue(false)
	}})
	rows = append(rows, row{kind: rowChoice, label: "Show values as", value: displayLabel(curDisplay), act: func(dir int) tea.Cmd {
		target := cycle([]string{config.DisplayUsed, config.DisplayRemaining}, curDisplay, dir)
		m.change(func(c *config.Config) { c.Display = target })
		return nil
	}})
	rows = append(rows, row{kind: rowChoice, label: "Reset time", value: curTime, act: func(dir int) tea.Cmd {
		target := cycle([]string{config.TimeRelative, config.TimeAbsolute, config.TimeBoth}, curTime, dir)
		m.change(func(c *config.Config) { c.TimeFormat = target })
		return nil
	}})
	rows = append(rows,
		m.toggleRow("Show the “updated” caption", cfg.ShowUpdated, func(c *config.Config, v bool) { c.ShowUpdated = v }, nil),
		m.toggleRow("Show tools that aren't installed", cfg.ShowMissing, func(c *config.Config, v bool) { c.ShowMissing = v }, nil),
	)

	curMode := cfg.UpdateMode
	rows = append(rows, row{kind: rowSpacer}, row{kind: rowSection, label: "Updates", detail: "limitly " + m.version})
	rows = append(rows,
		row{kind: rowChoice, label: "Install updates", value: updateModeLabel(curMode), act: func(dir int) tea.Cmd {
			target := cycle([]string{config.UpdateOff, config.UpdateNotify, config.UpdateAuto}, curMode, dir)
			m.change(func(c *config.Config) { c.UpdateMode = target })
			m.upd.nextCheck = time.Time{} // look at the next tick
			return nil
		}},
		row{kind: rowNote, label: m.updateNote()},
		row{kind: rowAction, label: "Check for updates now", act: func(int) tea.Cmd { return m.checkUpdateCmd(true) }},
	)
	if m.updateAvailable() && m.upd.installed == "" {
		rows = append(rows, row{kind: rowAction, label: "Install " + m.upd.latest + " now", act: func(int) tea.Cmd { return m.updateNow() }})
	}

	rows = append(rows, row{kind: rowSpacer}, row{kind: rowSection, label: "Data", detail: "kept on this computer"})
	rows = append(rows, m.dataRows()...)

	for _, d := range m.dets {
		id := d.Provider.ID()
		detail := "not detected"
		if d.Found {
			detail = shortPath(d.Bin)
		}
		rows = append(rows, row{kind: rowSpacer}, row{kind: rowSection, label: d.Provider.Name(), detail: detail, accent: accentOf(d.Provider)})
		pc := cfg.Provider(id)
		rows = append(rows,
			m.toggleRow("Show on the dashboard", pc.Enabled,
				func(c *config.Config, v bool) { p := c.Provider(id); p.Enabled = v; c.SetProvider(id, p) },
				func(v bool) {
					if v {
						delete(m.nextDue, id) // fetch right away
					}
				}),
			m.toggleRow("Plan badge", pc.ShowPlan,
				func(c *config.Config, v bool) { p := c.Provider(id); p.ShowPlan = v; c.SetProvider(id, p) }, nil),
			m.toggleRow("Reset timers", pc.ShowReset,
				func(c *config.Config, v bool) { p := c.Provider(id); p.ShowReset = v; c.SetProvider(id, p) }, nil),
			m.toggleRow("Count tokens", pc.Tokens,
				func(c *config.Config, v bool) { p := c.Provider(id); p.Tokens = v; c.SetProvider(id, p) }, func(bool) { m.tokDirty = true }),
		)
		if s, ok := m.snaps[id]; ok && s.HasData() {
			for _, mt := range s.Meters {
				mid := mt.ID
				rows = append(rows, m.toggleRow("Meter: "+mt.Label, !cfg.MeterHidden(id, mid),
					func(c *config.Config, v bool) { c.SetMeterHidden(id, mid, !v) }, nil))
			}
		} else if d.Found {
			rows = append(rows, row{kind: rowNote, label: "meters show up here after the first refresh"})
		}
	}

	rows = append(rows, row{kind: rowSpacer}, row{kind: rowSection, label: "Actions"})
	rows = append(rows,
		row{kind: rowAction, label: "Refresh everything now", act: func(int) tea.Cmd { return m.refreshAll() }},
		row{kind: rowAction, label: "Restore default settings", act: func(int) tea.Cmd {
			m.change(func(c *config.Config) { c.Reset() })
			m.nextDue = map[string]time.Time{}
			m.setToast("Settings restored")
			return m.startDue(false)
		}},
	)
	return rows
}

// withBg keeps a background colour alive across the resets embedded in an
// already styled line.
func withBg(line string, c color.Color) string {
	probe := lipgloss.NewStyle().Background(c).Render("X")
	seq := probe[:strings.Index(probe, "X")]
	line = strings.ReplaceAll(line, "\x1b[m", "\x1b[m"+seq)
	line = strings.ReplaceAll(line, "\x1b[0m", "\x1b[0m"+seq)
	return seq + line + "\x1b[m"
}

func (m *model) settingsBody(w, bodyH int) ([]string, []hit) {
	rows := m.settingsRows()
	bw := min(w-2, 66)
	scrollable := len(rows) > bodyH
	if scrollable {
		bw = min(w-3, 66)
	}
	off := min(max(m.sscroll, 0), max(0, len(rows)-bodyH))
	end := min(off+bodyH, len(rows))

	var lines []string
	var hits []hit
	for i := off; i < end; i++ {
		r := rows[i]
		selected := i == m.sel && r.selectable()
		lines = append(lines, " "+m.renderRow(r, selected, bw))
		if r.selectable() {
			hits = append(hits, hit{x0: 0, x1: bw + 1, y: i - off, kind: hitRow, arg: i})
		}
	}
	for len(lines) < bodyH {
		lines = append(lines, "")
	}
	if scrollable {
		lines = withScrollbar(lines, w, len(rows), off)
	}
	return lines, hits
}

func (m *model) renderRow(r row, selected bool, w int) string {
	switch r.kind {
	case rowSpacer:
		return ""
	case rowSection:
		name := bold(r.label) // General / Actions: no colour
		if r.accent != nil {
			name = boldc(r.label, r.accent) // a provider keeps its identity colour here too
		}
		head := name
		if r.detail != "" {
			head += "  " + dim(r.detail)
		}
		head = clip(head, w)
		if gap := w - width(head) - 1; gap > 2 {
			head += " " + paint(strings.Repeat("─", gap), cTrack)
		}
		return head
	case rowNote:
		return strings.Repeat(" ", 4) + dim(clip(r.label, w-4))
	}

	// Text on the selected row sets its own greys (bright on a dark bar), so it
	// reads whatever the terminal's theme is.
	txt, strong := normal, bold
	if selected {
		txt = func(s string) string { return paint(s, cSelFg) }
		strong = func(s string) string { return boldc(s, cSelFg) }
	}

	marker := " "
	if selected {
		marker = strong("▸")
	}
	var right string
	switch r.kind {
	case rowToggle:
		if r.on {
			right = strong("[✓]")
		} else {
			right = dim("[ ]")
		}
	case rowChoice:
		right = dim("‹ ") + strong(r.value) + dim(" ›")
	case rowAction:
		right = dim("↵")
	}
	label := txt(r.label)
	if selected || r.kind == rowAction {
		label = strong(r.label)
	}
	left := marker + "  "
	room := w - width(left) - width(right) - 2
	label = clip(label, room)
	line := fit(spread(left+label, right, w), w)
	if selected {
		return withBg(line, cSelBg)
	}
	return line
}

// ensureVisible scrolls the settings list so the selection is on screen.
func (m *model) ensureVisible() {
	bodyH := m.h - 3
	if bodyH < 1 {
		return
	}
	if m.sel < m.sscroll {
		m.sscroll = m.sel
	}
	if m.sel >= m.sscroll+bodyH {
		m.sscroll = m.sel - bodyH + 1
	}
	// keep the section header in view when stepping to the first row under it
	rows := m.settingsRows()
	if m.sel-1 >= 0 && m.sel-1 < len(rows) && rows[m.sel-1].kind == rowSection && m.sel-1 < m.sscroll {
		m.sscroll = m.sel - 1
	}
	m.sscroll = max(0, min(m.sscroll, max(0, len(rows)-bodyH)))
}
