// Package tui is the interactive panel (Bubble Tea).
package tui

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkDev82/limitly/internal/cache"
	"github.com/MarkDev82/limitly/internal/config"
	"github.com/MarkDev82/limitly/internal/engine"
	"github.com/MarkDev82/limitly/internal/forecast"
	"github.com/MarkDev82/limitly/internal/history"
	"github.com/MarkDev82/limitly/internal/provider"
	"github.com/MarkDev82/limitly/internal/tokens"
	"github.com/MarkDev82/limitly/internal/update"
	"github.com/MarkDev82/limitly/internal/usage"
)

type tab int

const (
	tabUsage tab = iota
	tabTokens
	tabHistory
	tabSettings
	numTabs
)

// tabLabels are the header labels: the full name, then a three-letter form for narrow windows.
var tabLabels = [numTabs]struct{ full, short string }{
	{"Usage", "Use"}, {"Tokens", "Tok"}, {"History", "His"}, {"Settings", "Set"},
}

// allTabs lists every tab in header order (tests walk it).
var allTabs = []tab{tabUsage, tabTokens, tabHistory, tabSettings}

// tabByName maps the names `limitly render` accepts to tabs.
func tabByName(s string) (tab, bool) {
	for t := tab(0); t < numTabs; t++ {
		if strings.EqualFold(tabLabels[t].full, s) {
			return t, true
		}
	}
	return 0, false
}

const (
	minW = 36
	minH = 8
)

type (
	tickMsg    time.Time
	spinMsg    struct{}
	fetchedMsg struct {
		id   string
		snap usage.Snapshot
	}
)

type model struct {
	version string
	cfg     *config.Config
	dets    []engine.Detected

	snaps    map[string]usage.Snapshot
	inflight map[string]bool
	nextDue  map[string]time.Time
	fails    map[string]int
	seenMod  map[string]time.Time

	now      time.Time
	w, h     int
	tab      tab
	scrolls  [numTabs]int // first visible line per tab (Settings uses sscroll)
	sel      int          // settings: selected row index
	sscroll  int          // settings: first visible row
	spinning bool
	spin     int
	ticks    int
	toast    string
	toastEnd time.Time

	// pending are settings changes whose save failed; they are retried until
	// they land (and once more on the way out).
	pending []func(*config.Config)
	// cfgSeen is the settings file's timestamp last looked at (zero: compare
	// content on the next tick). Another window's change is detected by
	// inequality, never "newer than", and Reload compares content anyway.
	cfgSeen time.Time

	up  updater // nil in tests that do not care about updates
	upd updState

	// hist records every reading (nil in tests that must not touch the disk).
	hist        *history.Store
	nextCompact time.Time
	forgetAt    time.Time     // when "Forget recorded data" was armed
	tix         *tokens.Index // nil in tests that must not read the tools' logs
	tokDirty    bool
	hrange      int // index into histRanges
	hdata       *historyData
	hAt         time.Time
	hDirty      bool
	hInflight   bool
	tokView     map[string]tokenStats
	tokReady    bool // the first pass over the logs has finished
	tokInflight bool
	tokAt       time.Time
	tokFirstAt  time.Time
	loc         *time.Location // nil: the computer's own zone (tests inject one)
	cfgLabel    string         // the settings path shown in the Settings footer; empty: the real one (the demo fixes it)
	updNote     string         // the line under "Install updates" instead of the real one (the demo: a made-up copy is up to date)

	// forecasts of the Tokens tab: computed off the UI goroutine, kept per provider and meter.
	forecast   map[string]map[string]forecast.Result
	prevState  map[string]map[string]forecast.State // last verdict shown (hysteresis)
	firstSeen  map[string]time.Time
	fcAt       time.Time
	fcDirty    bool
	fcInflight bool
	fcGen      int
}

// New builds the panel model. Cached snapshots are loaded immediately so the
// first frame already has data.
func New(version string, cfg *config.Config) tea.Model {
	m := newModel(version, cfg, engine.DetectAll())
	m.loadCache()
	m.up = realUpdater{update.New(version)}
	m.hist = history.Open()
	m.tix = tokens.Open(tokens.Sources()...)
	m.nextCompact = time.Now().Add(30 * time.Second)
	m.upd.nextCheck = time.Now().Add(8 * time.Second)
	return m
}

// newModel builds a model around an explicit provider list (tests inject fakes).
func newModel(version string, cfg *config.Config, dets []engine.Detected) *model {
	return &model{
		version:  version,
		cfg:      cfg,
		dets:     dets,
		snaps:    map[string]usage.Snapshot{},
		inflight: map[string]bool{},
		nextDue:  map[string]time.Time{},
		fails:    map[string]int{},
		seenMod:  map[string]time.Time{},
		now:      time.Now(),
		hrange:   defaultRange,
	}
}

func (m *model) loadCache() {
	for _, d := range m.dets {
		id := d.Provider.ID()
		if !d.Found {
			m.snaps[id] = usage.Snapshot{Provider: id, Status: usage.StatusNotInstalled}
			continue
		}
		if s, ok := cache.Read(id); ok {
			m.snaps[id] = s
			m.seenMod[id] = cache.ModTime(id)
			if s.Status == usage.StatusOK {
				if iv := m.intervalFor(id); iv > 0 {
					m.nextDue[id] = s.FetchedAt.Add(iv)
				} else {
					m.nextDue[id] = farFuture
				}
			}
		}
	}
}

var farFuture = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)

func (m *model) interval() time.Duration {
	return time.Duration(m.cfg.Interval()) * time.Second
}

// intervalFor is the refresh interval of one provider: the user's choice, but
// never shorter than what an expensive provider asks for. Manual stays manual.
func (m *model) intervalFor(id string) time.Duration {
	iv := m.interval()
	if iv == 0 {
		return 0
	}
	for _, d := range m.dets {
		if d.Provider.ID() != id {
			continue
		}
		if t, ok := d.Provider.(provider.Throttled); ok && iv < t.MinInterval() {
			return t.MinInterval()
		}
	}
	return iv
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(tickCmd(), m.startDue(false))
}

func tickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func spinCmd() tea.Cmd {
	return tea.Tick(90*time.Millisecond, func(time.Time) tea.Msg { return spinMsg{} })
}

func fetchCmd(d engine.Detected, prev *usage.Snapshot, rec *history.Store) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
		defer cancel()
		s := engine.Fetch(ctx, d, prev)
		_ = cache.Write(s)
		if rec != nil {
			_, _ = rec.Record(s) // the reading is already on screen: a full disk must not matter
		}
		return fetchedMsg{id: d.Provider.ID(), snap: s}
	}
}

func (m *model) anyInflight() bool {
	for _, v := range m.inflight {
		if v {
			return true
		}
	}
	return false
}

// startDue launches a fetch for every enabled, detected provider whose time has
// come (force ignores the schedule).
func (m *model) startDue(force bool) tea.Cmd {
	var cmds []tea.Cmd
	for _, d := range m.dets {
		id := d.Provider.ID()
		if !d.Found || !m.cfg.Provider(id).Enabled || m.inflight[id] {
			continue
		}
		if !force {
			due, ok := m.nextDue[id]
			if _, have := m.snaps[id]; have && ok && m.now.Before(due) {
				continue
			}
			// manual mode: only fetch when there is nothing to show yet
			if m.cfg.Interval() == 0 {
				if s, have := m.snaps[id]; have && s.Status != usage.StatusNotInstalled {
					continue
				}
			}
		}
		m.inflight[id] = true
		var prev *usage.Snapshot
		if s, ok := m.snaps[id]; ok && s.HasData() {
			prev = &s
		}
		var rec *history.Store
		if m.cfg.RecordHistory {
			rec = m.hist
		}
		cmds = append(cmds, fetchCmd(d, prev, rec))
	}
	if len(cmds) > 0 && !m.spinning {
		m.spinning = true
		cmds = append(cmds, spinCmd())
	}
	return tea.Batch(cmds...)
}

// refreshAll is the manual refresh (r / click).
func (m *model) refreshAll() tea.Cmd {
	m.dets = engine.DetectAll() // pick up tools installed while we were running
	for _, d := range m.dets {
		if !d.Found {
			id := d.Provider.ID()
			m.snaps[id] = usage.Snapshot{Provider: id, Status: usage.StatusNotInstalled}
		}
	}
	m.setToast("Refreshing…")
	return m.startDue(true)
}

func (m *model) setToast(s string) { m.setToastFor(s, 2500*time.Millisecond) }

func (m *model) setToastFor(s string, d time.Duration) {
	m.toast = s
	m.toastEnd = time.Now().Add(d)
}

// change applies a settings change. It goes through config.Update, which
// re-reads the file first, so another open window's changes are merged rather
// than overwritten. If the save fails the change is kept and retried.
func (m *model) change(fn func(*config.Config)) {
	todo := append(slices.Clone(m.pending), fn)
	err := m.cfg.Update(func(c *config.Config) {
		for _, f := range todo {
			f(c)
		}
	})
	m.cfgSeen = time.Time{} // look at the file again on the next tick
	if err != nil {
		m.pending = todo
		m.setToastFor("couldn't save settings: "+shortErr(err)+" (retrying)", 6*time.Second)
		return
	}
	m.pending = nil
	m.setToast("✓ saved")
}

// syncConfig adopts settings another window changed, so every open panel agrees.
func (m *model) syncConfig() {
	if len(m.pending) > 0 {
		return // our own unsaved change goes first
	}
	mt := config.ModTime()
	if !m.cfgSeen.IsZero() && mt.Equal(m.cfgSeen) {
		return
	}
	changed, err := m.cfg.Reload()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			m.cfgSeen = mt // nothing saved yet: nothing to adopt
		}
		return // unreadable right now: not "seen", look again on the next tick
	}
	m.cfgSeen = mt
	if changed {
		m.clamp()
		m.setToast("settings updated from another window")
	}
}

// flush makes one last attempt to save changes that failed earlier.
func (m *model) flush() {
	if len(m.pending) > 0 {
		m.change(func(*config.Config) {})
	}
}

// backoff decides when to ask again after a fetch.
func (m *model) backoff(id string, s usage.Snapshot) time.Duration {
	base := m.intervalFor(id)
	if base == 0 {
		return time.Until(farFuture)
	}
	switch s.Status {
	case usage.StatusLoggedOut, usage.StatusNoLimits:
		if base < 5*time.Minute {
			base = 5 * time.Minute
		}
	}
	if s.Status == usage.StatusError || s.Warning != "" {
		n := m.fails[id]
		if n > 3 {
			n = 3
		}
		base <<= n
		if base > 15*time.Minute {
			base = 15 * time.Minute
		}
	}
	return base
}

// syncCache adopts fresher data written by another limitly instance, so
// several open panels share one set of CLI calls.
func (m *model) syncCache() {
	for _, d := range m.dets {
		id := d.Provider.ID()
		if !d.Found || m.inflight[id] {
			continue
		}
		mt := cache.ModTime(id)
		if mt.IsZero() || !mt.After(m.seenMod[id]) {
			continue
		}
		m.seenMod[id] = mt
		s, ok := cache.Read(id)
		if !ok || !s.FetchedAt.After(m.snaps[id].FetchedAt) {
			continue
		}
		m.snaps[id] = s
		if iv := m.intervalFor(id); iv > 0 {
			if due := s.FetchedAt.Add(iv); due.After(m.nextDue[id]) {
				m.nextDue[id] = due
			}
		}
	}
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.clamp()
		return m, nil

	case tickMsg:
		m.now = time.Time(msg)
		m.ticks++
		if m.ticks%3 == 0 {
			m.syncCache()
		}
		if m.ticks%2 == 0 {
			m.syncConfig()
		}
		if len(m.pending) > 0 && m.ticks%5 == 0 {
			m.change(func(*config.Config) {}) // retry the failed save
		}
		if m.toast != "" && time.Now().After(m.toastEnd) {
			m.toast = ""
		}
		return m, tea.Batch(tickCmd(), m.startDue(false), m.maybeCheckUpdate(), m.maybeCompact(), m.maybeForecast(), m.maybeTokens(), m.maybeHistory())

	case historyLoadedMsg:
		m.onHistory(msg)
		return m, nil

	case tokensLoadedMsg:
		m.onTokens(msg)
		if m.tab == tabHistory {
			m.hDirty = true
		}
		return m, nil

	case forecastLoadedMsg:
		m.onForecast(msg)
		return m, nil

	case updateCheckedMsg:
		return m, m.onUpdateChecked(msg)

	case updateInstalledMsg:
		m.onUpdateInstalled(msg)
		return m, nil

	case spinMsg:
		m.spin++
		if m.anyInflight() {
			return m, spinCmd()
		}
		m.spinning = false
		return m, nil

	case fetchedMsg:
		m.inflight[msg.id] = false
		if m.tab == tabTokens {
			m.fcDirty = true
		}
		if m.tab == tabHistory {
			m.hDirty = true
		}
		m.snaps[msg.id] = msg.snap
		m.seenMod[msg.id] = cache.ModTime(msg.id)
		if msg.snap.Status == usage.StatusError || msg.snap.Warning != "" {
			m.fails[msg.id]++
		} else {
			m.fails[msg.id] = 0
		}
		m.nextDue[msg.id] = time.Now().Add(m.backoff(msg.id, msg.snap))
		m.clamp()
		return m, nil

	case tea.KeyPressMsg:
		return m.onKey(msg)
	case tea.MouseClickMsg:
		return m.onClick(msg)
	case tea.MouseWheelMsg:
		return m.onWheel(msg)
	}
	return m, nil
}

func (m *model) View() tea.View {
	lines, _ := m.screen()
	v := tea.NewView(joinLines(lines))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "limitly"
	return v
}

func joinLines(lines []string) string {
	n := 0
	for _, l := range lines {
		n += len(l) + 1
	}
	b := make([]byte, 0, n)
	for i, l := range lines {
		if i > 0 {
			b = append(b, '\n')
		}
		b = append(b, l...)
	}
	return string(b)
}
