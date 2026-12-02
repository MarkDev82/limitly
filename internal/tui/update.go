package tui

import (
	"context"
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkDev82/limitly/internal/config"
	"github.com/MarkDev82/limitly/internal/safetext"
	"github.com/MarkDev82/limitly/internal/update"
)

// updater is what the panel needs from the update package; tests replace it.
type updater interface {
	Check(ctx context.Context, force bool) (update.State, error)
	Install(ctx context.Context, tag string) (update.Result, error)
	CanSelfUpdate() (bool, string)
}

type realUpdater struct{ c *update.Client }

func (r realUpdater) Check(ctx context.Context, force bool) (update.State, error) {
	return r.c.Check(ctx, force)
}
func (r realUpdater) Install(ctx context.Context, tag string) (update.Result, error) {
	return r.c.Install(ctx, tag, update.Options{})
}
func (r realUpdater) CanSelfUpdate() (bool, string) { return r.c.CanSelfUpdate() }

type updState struct {
	latest     string // newest release known
	installed  string // installed during this run, restart pending
	err        string
	why        string // why this copy cannot update itself
	canUpdate  bool
	checking   bool
	installing bool
	nextCheck  time.Time
	checkedAt  time.Time
}

type (
	updateCheckedMsg struct {
		st  update.State
		err error
	}
	updateInstalledMsg struct {
		tag string
		res update.Result
		err error
	}
)

func (m *model) updateAvailable() bool { return update.Newer(m.version, m.upd.latest) }

// maybeCheckUpdate starts a background check when one is due (never inside View).
func (m *model) maybeCheckUpdate() tea.Cmd {
	if m.up == nil || m.cfg.UpdateMode == config.UpdateOff || update.Disabled() || !update.IsRelease(m.version) ||
		m.upd.checking || m.upd.installing || m.now.Before(m.upd.nextCheck) {
		return nil
	}
	return m.checkUpdateCmd(false)
}

func (m *model) checkUpdateCmd(force bool) tea.Cmd {
	if m.up == nil || m.upd.checking {
		return nil
	}
	m.upd.checking = true
	up := m.up
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		st, err := up.Check(ctx, force)
		return updateCheckedMsg{st, err}
	}
}

func (m *model) installUpdateCmd(tag string) tea.Cmd {
	if m.up == nil || m.upd.installing {
		return nil
	}
	m.upd.installing = true
	m.setToastFor("downloading "+tag+"…", 4*time.Second)
	up := m.up
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		res, err := up.Install(ctx, tag)
		return updateInstalledMsg{tag, res, err}
	}
}

// saveUpdateState writes a state change off the UI thread.
func saveUpdateState(fn func(*update.State)) tea.Cmd {
	return func() tea.Msg {
		st := update.ReadState()
		fn(&st)
		_ = update.WriteState(st)
		return nil
	}
}

func (m *model) onUpdateChecked(msg updateCheckedMsg) tea.Cmd {
	m.upd.checking = false
	if msg.err != nil {
		m.upd.err = safetext.Clean(msg.err.Error(), 120)
		m.upd.nextCheck = m.now.Add(time.Hour)
		return nil
	}
	m.upd.err = ""
	m.upd.latest = msg.st.Latest
	m.upd.checkedAt = msg.st.CheckedAt
	m.upd.nextCheck = m.now.Add(update.CheckEvery)
	if !m.updateAvailable() {
		return nil
	}
	m.upd.canUpdate, m.upd.why = m.up.CanSelfUpdate()
	if m.upd.installed != "" && !update.Newer(m.upd.installed, m.upd.latest) {
		return nil // already installed, waiting for a restart
	}
	tag := m.upd.latest
	if m.cfg.UpdateMode == config.UpdateAuto && m.upd.canUpdate {
		cmds := []tea.Cmd{m.installUpdateCmd(tag)}
		if !msg.st.NoticeShown {
			m.setToastFor("limitly updates itself — change this in Settings → Updates", 9*time.Second)
			cmds = append(cmds, saveUpdateState(func(s *update.State) { s.NoticeShown = true }))
		}
		return tea.Batch(cmds...)
	}
	if msg.st.Notified != tag {
		if m.upd.canUpdate {
			m.setToastFor("limitly "+tag+" is available — press u to update", 8*time.Second)
		} else {
			m.setToastFor("limitly "+tag+" is available ("+m.upd.why+")", 8*time.Second)
		}
		return saveUpdateState(func(s *update.State) { s.Notified = tag })
	}
	return nil
}

func (m *model) onUpdateInstalled(msg updateInstalledMsg) {
	m.upd.installing = false
	switch {
	case errors.Is(msg.err, update.ErrBusy):
		m.upd.nextCheck = m.now.Add(5 * time.Minute)
	case msg.err != nil:
		m.upd.err = safetext.Clean(msg.err.Error(), 120)
		m.setToastFor("update failed: "+m.upd.err, 8*time.Second)
		m.upd.nextCheck = m.now.Add(6 * time.Hour)
	case msg.res.Already:
		// another panel got there first
	default:
		m.upd.installed = msg.res.Tag
		m.upd.err = ""
		m.setToastFor("updated to "+msg.res.Tag+" — restart limitly to use it", 8*time.Second)
	}
}

// updateNow is the `u` key and a click on the update chip.
func (m *model) updateNow() tea.Cmd {
	switch {
	case m.upd.installed != "":
		m.setToast("restart limitly to use " + m.upd.installed)
	case m.upd.installing:
		m.setToast("already updating…")
	case !m.updateAvailable():
		m.setToast("limitly is up to date (" + m.version + ")")
	case !m.upd.canUpdate && m.up != nil:
		ok, why := m.up.CanSelfUpdate()
		m.upd.canUpdate, m.upd.why = ok, why
		if !ok {
			m.setToastFor("this copy cannot update itself: "+why, 8*time.Second)
			return nil
		}
		return m.installUpdateCmd(m.upd.latest)
	default:
		return m.installUpdateCmd(m.upd.latest)
	}
	return nil
}

// updateNote is the line under the "Install updates" setting.
func (m *model) updateNote() string {
	switch {
	case m.updNote != "":
		return m.updNote
	case m.upd.installed != "":
		return "installed " + m.upd.installed + " — restart to use it"
	case m.upd.installing:
		return "downloading…"
	case m.upd.err != "":
		return "update check failed: " + m.upd.err
	case m.updateAvailable() && !m.upd.canUpdate && m.upd.why != "":
		return m.upd.latest + " is available; this copy can't update itself: " + m.upd.why
	case m.updateAvailable():
		return m.upd.latest + " is available"
	case m.upd.latest != "":
		return "up to date (" + m.version + ")"
	case !update.IsRelease(m.version):
		return "development build: not updated automatically"
	}
	return "not checked yet"
}

func updateModeLabel(mode string) string {
	switch mode {
	case config.UpdateOff:
		return "off"
	case config.UpdateNotify:
		return "notify only"
	}
	return "automatic"
}
