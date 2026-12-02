package tui

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkDev82/limitly/internal/config"
	"github.com/MarkDev82/limitly/internal/history"
)

// maybeCompact tidies the data folder about 30 seconds after start and then once a day, in
// the background. Failures are invisible on purpose: the next run tries again.
func (m *model) maybeCompact() tea.Cmd {
	if m.hist == nil || m.nextCompact.IsZero() || time.Now().Before(m.nextCompact) {
		return nil
	}
	m.nextCompact = time.Now().Add(24 * time.Hour)
	st, days := m.hist, m.cfg.HistoryDays
	return func() tea.Msg {
		_ = st.Compact(time.Now(), days)
		return nil
	}
}

const forgetWindow = 6 * time.Second

// forgetArmed reports whether "Forget recorded data" was pressed once, recently enough that
// pressing it again confirms. It compares stored times, so no timer is involved.
func (m *model) forgetArmed() bool {
	return !m.forgetAt.IsZero() && m.now.Sub(m.forgetAt) <= forgetWindow && !m.now.Before(m.forgetAt)
}

func historyLabel(days int) string {
	switch days {
	case 0:
		return "forever"
	case 365:
		return "1 year"
	}
	return fmt.Sprintf("%d days", days)
}

// dataRows are the Settings rows about what limitly records.
func (m *model) dataRows() []row {
	cur := m.cfg.HistoryDays
	rows := []row{
		m.toggleRow("Record usage history", m.cfg.RecordHistory, func(c *config.Config, v bool) { c.RecordHistory = v }, nil),
		m.toggleRow("Count tokens from local logs", m.cfg.TrackTokens, func(c *config.Config, v bool) { c.TrackTokens = v }, func(bool) { m.tokDirty = true }),
		{kind: rowChoice, label: "Keep history for", value: historyLabel(cur), act: func(dir int) tea.Cmd {
			target := cycle(config.HistoryChoices, cur, dir)
			m.change(func(c *config.Config) { c.HistoryDays = target })
			return nil
		}},
	}
	label := "Forget recorded data"
	if m.forgetArmed() {
		label += " — press again"
	}
	rows = append(rows,
		row{kind: rowAction, label: "Rebuild token statistics", act: func(int) tea.Cmd {
			if m.tix != nil {
				for _, d := range m.dets {
					m.tix.Rebuild(d.Provider.ID())
				}
			}
			m.tokDirty = true
			m.setToast("Recounting tokens from the logs that still exist")
			return nil
		}},
		row{kind: rowNote, label: "recounts from the logs that still exist; hours whose logs are gone keep their numbers"},
	)
	rows = append(rows, row{kind: rowAction, label: label, act: func(int) tea.Cmd {
		if !m.forgetArmed() {
			m.forgetAt = m.now
			m.setToastFor("press again within 6 s to erase all recorded history and token statistics", forgetWindow)
			return nil
		}
		m.forgetAt = time.Time{}
		st := m.hist
		if st == nil {
			st = history.Open()
		}
		if err := st.Forget(); err != nil {
			m.setToast("could not erase: " + shortErr(err))
		} else {
			m.setToast("Recorded data erased")
		}
		return nil
	}})
	return rows
}
