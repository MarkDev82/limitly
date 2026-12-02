package tui

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkDev82/limitly/internal/config"
	"github.com/MarkDev82/limitly/internal/update"
)

type fakeUpdater struct {
	latest   string
	can      bool
	why      string
	checks   atomic.Int32
	installs atomic.Int32
	fail     error
}

func (f *fakeUpdater) Check(context.Context, bool) (update.State, error) {
	f.checks.Add(1)
	return update.State{Latest: f.latest, CheckedAt: fixedNow}, nil
}
func (f *fakeUpdater) Install(_ context.Context, tag string) (update.Result, error) {
	f.installs.Add(1)
	if f.fail != nil {
		return update.Result{}, f.fail
	}
	return update.Result{Tag: tag}, nil
}
func (f *fakeUpdater) CanSelfUpdate() (bool, string) { return f.can, f.why }

func updModel(t *testing.T, version, mode string, f *fakeUpdater) *model {
	t.Helper()
	m := fixture(t)
	m.version, m.up = version, f
	m.cfg.UpdateMode = mode
	t.Setenv("LIMITLY_NO_UPDATE_CHECK", "")
	return m
}

// drain runs a command and feeds every update message it produces back into the model.
func drain(m *model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			drain(m, c)
		}
	case updateCheckedMsg, updateInstalledMsg:
		_, next := m.Update(msg)
		drain(m, next)
	}
}

func TestAutoModeInstallsOnceAndExplainsItself(t *testing.T) {
	f := &fakeUpdater{latest: "v0.5.0", can: true}
	m := updModel(t, "v0.4.0", config.UpdateAuto, f)
	drain(m, m.maybeCheckUpdate())
	if f.installs.Load() != 1 || m.upd.installed != "v0.5.0" {
		t.Fatalf("installs=%d installed=%q", f.installs.Load(), m.upd.installed)
	}
	if !strings.Contains(m.toast, "restart") {
		t.Errorf("toast %q", m.toast)
	}
	m.upd.nextCheck = time.Time{}
	drain(m, m.maybeCheckUpdate())
	if f.installs.Load() != 1 {
		t.Errorf("a second check must not install again (%d)", f.installs.Load())
	}
	if !strings.Contains(plain(m), "↻") {
		t.Errorf("the header should say a restart is pending:\n%s", plain(m))
	}
}

func TestNotifyModeOnlyTells(t *testing.T) {
	f := &fakeUpdater{latest: "v0.5.0", can: true}
	m := updModel(t, "v0.4.0", config.UpdateNotify, f)
	drain(m, m.maybeCheckUpdate())
	if f.installs.Load() != 0 {
		t.Fatal("notify mode must not install")
	}
	if !strings.Contains(plain(m), "↑ v0.5.0") {
		t.Errorf("missing chip:\n%s", plain(m))
	}
	if !strings.Contains(m.toast, "press u") {
		t.Errorf("toast %q", m.toast)
	}
	// u installs on demand
	drain(m, m.updateNow())
	if f.installs.Load() != 1 {
		t.Fatalf("u should install, installs=%d", f.installs.Load())
	}
}

func TestNoChecksWhenOffDevOrDisabled(t *testing.T) {
	for name, setup := range map[string]func(*testing.T) *model{
		"off": func(t *testing.T) *model {
			return updModel(t, "v0.4.0", config.UpdateOff, &fakeUpdater{latest: "v0.5.0", can: true})
		},
		"dev": func(t *testing.T) *model {
			return updModel(t, "dev", config.UpdateAuto, &fakeUpdater{latest: "v0.5.0", can: true})
		},
		"pseudo version": func(t *testing.T) *model {
			return updModel(t, "v0.4.1-0.20261202093011-abcdef012345", config.UpdateAuto, &fakeUpdater{latest: "v0.5.0", can: true})
		},
		"env": func(t *testing.T) *model {
			m := updModel(t, "v0.4.0", config.UpdateAuto, &fakeUpdater{latest: "v0.5.0", can: true})
			t.Setenv("LIMITLY_NO_UPDATE_CHECK", "1")
			return m
		},
	} {
		m := setup(t)
		drain(m, m.maybeCheckUpdate())
		if f := m.up.(*fakeUpdater); f.checks.Load() != 0 {
			t.Errorf("%s: %d checks", name, f.checks.Load())
		}
	}
}

func TestCannotSelfUpdateOnlyTellsWhy(t *testing.T) {
	f := &fakeUpdater{latest: "v0.5.0", can: false, why: "installed with go install"}
	m := updModel(t, "v0.4.0", config.UpdateAuto, f)
	drain(m, m.maybeCheckUpdate())
	if f.installs.Load() != 0 || !strings.Contains(m.toast, "go install") {
		t.Fatalf("installs=%d toast=%q", f.installs.Load(), m.toast)
	}
}

func TestUKeyWithoutNewsSaysUpToDate(t *testing.T) {
	m := updModel(t, "v0.4.0", config.UpdateNotify, &fakeUpdater{latest: "v0.4.0", can: true})
	drain(m, m.maybeCheckUpdate())
	press(m, "u")
	if !strings.Contains(m.toast, "up to date") {
		t.Fatalf("toast %q", m.toast)
	}
}

func TestFailureIsToldAndNotRetriedSoon(t *testing.T) {
	f := &fakeUpdater{latest: "v0.5.0", can: true, fail: context.DeadlineExceeded}
	m := updModel(t, "v0.4.0", config.UpdateAuto, f)
	drain(m, m.maybeCheckUpdate())
	if !strings.Contains(m.toast, "update failed") || m.upd.nextCheck.Before(m.now.Add(5*time.Hour)) {
		t.Fatalf("toast=%q next=%v", m.toast, m.upd.nextCheck)
	}
}

func TestChecksNeverHappenInsideUpdateOrView(t *testing.T) {
	f := &fakeUpdater{latest: "v0.5.0", can: true}
	m := updModel(t, "v0.4.0", config.UpdateAuto, f)
	m.screen()
	m.Update(tickMsg(fixedNow))
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if f.checks.Load() != 0 {
		t.Fatal("network work must only run inside a tea.Cmd")
	}
}

func TestFramesFitWithUpdateChip(t *testing.T) {
	m := updModel(t, "v0.4.0", config.UpdateNotify, &fakeUpdater{latest: "v0.5.0", can: true})
	drain(m, m.maybeCheckUpdate())
	for _, installed := range []string{"", "v0.5.0"} {
		m.upd.installed = installed
		for w := 20; w <= 150; w += 5 {
			for h := 6; h <= 40; h += 7 {
				m.w, m.h = w, h
				m.clamp()
				lines, hits := m.screen()
				for i, l := range lines {
					if width(l) > w {
						t.Fatalf("%dx%d line %d too wide: %q", w, h, i, ansi.Strip(l))
					}
				}
				for _, ht := range hits {
					if ht.x1 > w || ht.x0 < 0 {
						t.Fatalf("%dx%d hit out of bounds %+v", w, h, ht)
					}
				}
			}
		}
	}
}

func TestChipClickActsLikeU(t *testing.T) {
	f := &fakeUpdater{latest: "v0.5.0", can: true}
	m := updModel(t, "v0.4.0", config.UpdateNotify, f)
	drain(m, m.maybeCheckUpdate())
	_, hits := m.screen()
	for _, h := range hits {
		if h.kind == hitUpdate {
			_, cmd := m.onClick(tea.MouseClickMsg(tea.Mouse{X: h.x0, Y: h.y, Button: tea.MouseLeft}))
			drain(m, cmd)
			if f.installs.Load() != 1 {
				t.Fatalf("installs=%d", f.installs.Load())
			}
			return
		}
	}
	t.Fatal("no clickable update chip")
}

func TestRightArrowDoesNotRunActions(t *testing.T) {
	m := fixture(t)
	m.tab = tabSettings
	rows := m.settingsRows()
	for i, r := range rows {
		if r.kind == rowAction && strings.HasPrefix(r.label, "Restore") {
			m.sel = i
		}
	}
	m.change(func(c *config.Config) { c.RefreshSecs = 600 })
	press(m, "right")
	if m.cfg.RefreshSecs != 600 {
		t.Fatal("the right arrow restored the defaults")
	}
}

func TestUpdateSettingsRowsExist(t *testing.T) {
	m := updModel(t, "v0.4.0", config.UpdateAuto, &fakeUpdater{latest: "v0.5.0", can: true})
	m.upd.latest = "v0.5.0"
	m.upd.canUpdate = true
	var labels []string
	for _, r := range m.settingsRows() {
		labels = append(labels, r.label)
	}
	all := strings.Join(labels, "|")
	for _, want := range []string{"Updates", "Install updates", "Check for updates now", "Install v0.5.0 now"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing row %q in %s", want, all)
		}
	}
}
