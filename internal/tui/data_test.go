package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MarkDev82/limitly/internal/config"
	"github.com/MarkDev82/limitly/internal/engine"
	"github.com/MarkDev82/limitly/internal/history"
	"github.com/MarkDev82/limitly/internal/usage"
)

func rowNamed(t *testing.T, m *model, prefix string) row {
	t.Helper()
	for _, r := range m.settingsRows() {
		if strings.HasPrefix(r.label, prefix) {
			return r
		}
	}
	t.Fatalf("no settings row starting with %q", prefix)
	return row{}
}

func TestForgetNeedsASecondPressWithinSixSeconds(t *testing.T) {
	m := fixture(t)
	m.hist = history.OpenAt(config.DataDir())
	if _, err := m.hist.Record(snapAt(fixedNow)); err != nil {
		t.Fatal(err)
	}
	dir := config.DataDir()
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("the fixture did not write any data")
	}

	rowNamed(t, m, "Forget recorded data").act(0)
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("one press erased the data")
	}
	if !strings.Contains(rowNamed(t, m, "Forget").label, "press again") {
		t.Fatal("the row does not say it is armed")
	}

	// too late: arming expired, so the next press only arms again
	m.now = m.now.Add(7 * time.Second)
	if strings.Contains(rowNamed(t, m, "Forget").label, "press again") {
		t.Fatal("the row stays armed after 6 s")
	}
	rowNamed(t, m, "Forget").act(0)
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("a late second press erased the data")
	}

	m.now = m.now.Add(2 * time.Second)
	rowNamed(t, m, "Forget").act(0)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the second press did not erase the data folder: %v", err)
	}
	// the settings file is not in the data folder
	if filepath.Dir(config.Path()) == dir {
		t.Fatal("config shares the data folder")
	}
}

func snapAt(at time.Time) usage.Snapshot {
	return usage.Snapshot{Provider: "claude", Status: usage.StatusOK, FetchedAt: at,
		Meters: []usage.Meter{{ID: "five_hour", UsedPct: 10, WindowMins: 300}}}
}

func TestFetchRecordsOnlyWhenAStoreIsGiven(t *testing.T) {
	t.Setenv("LIMITLY_HOME", t.TempDir())
	st := history.OpenAt(config.DataDir())
	d := engine.Detected{Provider: recProv{fakeProv{"claude", "Claude Code"}}, Bin: "/fake/claude", Found: true}

	fetchCmd(d, nil, nil)() // recording off
	if s, _ := st.Stats(); s.Samples != 0 {
		t.Fatalf("recorded %d samples without a store", s.Samples)
	}
	fetchCmd(d, nil, st)()
	if s, _ := st.Stats(); s.Samples != 1 {
		t.Fatalf("recorded %d samples, want 1", s.Samples)
	}
}

// recProv answers every fetch with a healthy reading.
type recProv struct{ fakeProv }

func (recProv) Fetch(context.Context, string) (usage.Snapshot, error) {
	return snapAt(time.Now()), nil
}

func TestKeepHistoryChoiceCycles(t *testing.T) {
	m := fixture(t)
	for _, want := range []int{0, 30, 90, 365} { // 365 → forever → 30 → 90 → 365
		rowNamed(t, m, "Keep history for").act(1)
		if m.cfg.HistoryDays != want {
			t.Fatalf("historyDays = %d, want %d", m.cfg.HistoryDays, want)
		}
	}
}

func TestRecordToggleAndNoStoreByDefaultInTests(t *testing.T) {
	m := fixture(t)
	if m.hist != nil {
		t.Fatal("newModel must not open the real data folder")
	}
	if m.maybeCompact() != nil {
		t.Fatal("compaction without a store")
	}
	rowNamed(t, m, "Record usage history").act(0)
	if m.cfg.RecordHistory {
		t.Fatal("the toggle did not switch recording off")
	}
}

func TestTokenSettingsRows(t *testing.T) {
	m := fixture(t)
	rowNamed(t, m, "Count tokens from local logs").act(0)
	if m.cfg.TrackTokens {
		t.Fatal("the master switch did not turn counting off")
	}
	// one switch per tool, inside its own section
	n := 0
	for _, r := range m.settingsRows() {
		if r.label == "Count tokens" {
			n++
		}
	}
	if n != len(m.dets) {
		t.Fatalf("%d per-tool switches for %d tools", n, len(m.dets))
	}
	for _, r := range m.settingsRows() {
		if r.label == "Count tokens" {
			r.act(-1)
			break
		}
	}
	if m.cfg.Provider("claude").Tokens {
		t.Fatal("the tool's switch did not turn counting off")
	}
	rowNamed(t, m, "Rebuild token statistics").act(0) // no index in tests: must not crash
	if !m.tokDirty {
		t.Fatal("a rebuild must ask for a new pass")
	}
}
