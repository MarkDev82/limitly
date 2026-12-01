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

	"github.com/MarkDev82/clean_usage/internal/config"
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
	indent int
	// act runs the row. dir is 0 for enter/space/click and -1/+1 for ←/→.
	act func(dir int) tea.Cmd
}

func (r row) selectable() bool {
	return r.kind == rowToggle || r.kind == rowChoice || r.kind == rowAction
}

func (m *model) save() {
	if err := m.cfg.Save(); err != nil {
		m.setToast("couldn't save settings: " + shortErr(err))
	}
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

func (m *model) toggle(label string, indent int, get func() bool, set func(bool)) row {
	return row{kind: rowToggle, label: label, indent: indent, on: get(), act: func(dir int) tea.Cmd {
		switch {
		case dir < 0:
			set(false)
		case dir > 0:
			set(true)
		default:
			set(!get())
		}
		m.save()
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
	var rows []row
	rows = append(rows, row{kind: rowSection, label: "General", accent: cBrand})

	rows = append(rows, row{kind: rowChoice, label: "Refresh every", value: refreshLabel(m.cfg.RefreshSecs), act: func(dir int) tea.Cmd {
		m.cfg.RefreshSecs = cycle(config.RefreshChoices, m.cfg.RefreshSecs, dir)
		m.save()
		for id, s := range m.snaps {
			if iv := m.interval(); iv > 0 {
				m.nextDue[id] = s.FetchedAt.Add(iv)
			} else {
				m.nextDue[id] = farFuture
			}
		}
		return m.startDue(false)
	}})
	rows = append(rows, row{kind: rowChoice, label: "Show values as", value: map[string]string{
		config.DisplayUsed: "used", config.DisplayRemaining: "left"}[m.cfg.Display], act: func(dir int) tea.Cmd {
		m.cfg.Display = cycle([]string{config.DisplayUsed, config.DisplayRemaining}, m.cfg.Display, dir)
		m.save()
		return nil
	}})
	rows = append(rows, row{kind: rowChoice, label: "Reset time", value: m.cfg.TimeFormat, act: func(dir int) tea.Cmd {
		m.cfg.TimeFormat = cycle([]string{config.TimeRelative, config.TimeAbsolute, config.TimeBoth}, m.cfg.TimeFormat, dir)
		m.save()
		return nil
	}})
	rows = append(rows,
		m.toggle("Show the “updated” caption", 0, func() bool { return m.cfg.ShowUpdated }, func(v bool) { m.cfg.ShowUpdated = v }),
		m.toggle("Show tools that aren't installed", 0, func() bool { return m.cfg.ShowMissing }, func(v bool) { m.cfg.ShowMissing = v }),
	)

	for _, d := range m.dets {
		id := d.Provider.ID()
		detail := "not detected"
		if d.Found {
			detail = shortPath(d.Bin)
		}
		rows = append(rows, row{kind: rowSpacer}, row{kind: rowSection, label: d.Provider.Name(), detail: detail, accent: accent(id)})
		rows = append(rows,
			m.toggle("Show on the dashboard", 0,
				func() bool { return m.cfg.Provider(id).Enabled },
				func(v bool) {
					pc := m.cfg.Provider(id)
					pc.Enabled = v
					m.cfg.SetProvider(id, pc)
					if v {
						delete(m.nextDue, id)
					}
				}),
			m.toggle("Plan badge", 0,
				func() bool { return m.cfg.Provider(id).ShowPlan },
				func(v bool) { pc := m.cfg.Provider(id); pc.ShowPlan = v; m.cfg.SetProvider(id, pc) }),
			m.toggle("Reset timers", 0,
				func() bool { return m.cfg.Provider(id).ShowReset },
				func(v bool) { pc := m.cfg.Provider(id); pc.ShowReset = v; m.cfg.SetProvider(id, pc) }),
		)
		if s, ok := m.snaps[id]; ok && s.HasData() {
			for _, mt := range s.Meters {
				mid := mt.ID
				rows = append(rows, m.toggle("Meter: "+mt.Label, 0,
					func() bool { return !m.cfg.MeterHidden(id, mid) },
					func(v bool) {
						if v == m.cfg.MeterHidden(id, mid) {
							m.cfg.ToggleMeter(id, mid)
						}
					}))
			}
		} else if d.Found {
			rows = append(rows, row{kind: rowNote, label: "meters show up here after the first refresh"})
		}
	}

	rows = append(rows, row{kind: rowSpacer}, row{kind: rowSection, label: "Actions", accent: cBrand})
	rows = append(rows,
		row{kind: rowAction, label: "Refresh everything now", act: func(int) tea.Cmd { return m.refreshAll() }},
		row{kind: rowAction, label: "Restore default settings", act: func(int) tea.Cmd {
			m.cfg.Reset()
			m.save()
			m.nextDue = map[string]time.Time{}
			m.setToast("Settings restored")
			return m.startDue(false)
		}},
	)
	// toggles get their default activation for the very first selectable row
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
		head := boldc(r.label, r.accent)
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

	marker := " "
	if selected {
		marker = boldc("▸", cBrand)
	}
	label := r.label
	var right string
	switch r.kind {
	case rowToggle:
		if r.on {
			right = paint("[✓]", cGood)
		} else {
			right = dim("[ ]")
		}
	case rowChoice:
		right = dim("‹ ") + boldc(r.value, cBrand) + dim(" ›")
	case rowAction:
		label = paint(r.label, cBrand)
		right = dim("↵")
	}
	left := marker + " " + strings.Repeat(" ", r.indent+1)
	room := w - width(left) - width(right) - 2
	label = clip(label, room)
	if selected && r.kind != rowAction {
		label = lipgloss.NewStyle().Bold(true).Render(label)
	}
	line := spread(left+label, right, w)
	line = fit(line, w)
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
