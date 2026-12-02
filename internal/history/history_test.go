package history

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MarkDev82/limitly/internal/usage"
)

var t0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func newStore(t *testing.T) *Store {
	t.Helper()
	return OpenAt(filepath.Join(t.TempDir(), "data"))
}

func snap(at time.Time, pct float64, reset *time.Time) usage.Snapshot {
	return usage.Snapshot{Provider: "claude", Status: usage.StatusOK, FetchedAt: at,
		Meters: []usage.Meter{{ID: "five_hour", UsedPct: pct, ResetsAt: reset, WindowMins: 300}}}
}

func rst(d time.Duration) *time.Time { r := t0.Add(d); return &r }

func mustRecord(t *testing.T, s *Store, sn usage.Snapshot) int {
	t.Helper()
	n, err := s.Record(sn)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func readAll(t *testing.T, s *Store) []Sample {
	t.Helper()
	got, err := s.Read("claude", "five_hour", t0.AddDate(0, -2, 0), t0.AddDate(0, 2, 0))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestRecordReadRoundTrip(t *testing.T) {
	s := newStore(t)
	reset := rst(3 * time.Hour)
	if n := mustRecord(t, s, snap(t0, 43.25, reset)); n != 1 {
		t.Fatalf("wrote %d", n)
	}
	got := readAll(t, s)
	if len(got) != 1 || (got[0].Pct != 43.3 && got[0].Pct != 43.2) || !got[0].T.Equal(t0) || !got[0].ResetsAt.Equal(*reset) {
		t.Fatalf("got %+v", got)
	}
	if got[0].Provider != "claude" || got[0].Meter != "five_hour" {
		t.Fatalf("ids: %+v", got[0])
	}
}

func TestHeartbeatAndChangeRules(t *testing.T) {
	s := newStore(t)
	reset := rst(5 * time.Hour)
	mustRecord(t, s, snap(t0, 10, reset))
	if n := mustRecord(t, s, snap(t0.Add(14*time.Minute), 10, reset)); n != 0 {
		t.Fatalf("an unchanged reading 14 min later wrote %d", n)
	}
	if n := mustRecord(t, s, snap(t0.Add(16*time.Minute), 10, reset)); n != 1 {
		t.Fatalf("an unchanged reading 16 min later wrote %d, want a heartbeat", n)
	}
	if n := mustRecord(t, s, snap(t0.Add(17*time.Minute), 10.04, reset)); n != 0 {
		t.Fatalf("a 0.04 change wrote %d", n)
	}
	if n := mustRecord(t, s, snap(t0.Add(17*time.Minute), 10.1, reset)); n != 1 {
		t.Fatalf("a 0.1 change wrote %d", n)
	}
	newReset := rst(8 * time.Hour)
	if n := mustRecord(t, s, snap(t0.Add(18*time.Minute), 10.1, newReset)); n != 1 {
		t.Fatalf("a changed reset wrote %d", n)
	}
}

// Copilot's reset comes from "resets in N days": it moves with the clock on every reading.
func TestDriftingResetDoesNotWriteEveryRefresh(t *testing.T) {
	s := newStore(t)
	base := t0.Add(29 * 24 * time.Hour)
	for i := 0; i < 5; i++ {
		at := t0.Add(time.Duration(i) * 3 * time.Minute)
		r := base.Add(time.Duration(i)*3*time.Minute + time.Duration(i)*7*time.Second)
		n := mustRecord(t, s, snap(at, 37, &r))
		if (i == 0) != (n == 1) {
			t.Fatalf("reading %d wrote %d", i, n)
		}
	}
}

func TestNothingIsRecordedForUnhealthyReadings(t *testing.T) {
	s := newStore(t)
	bad := snap(t0, 50, rst(time.Hour))
	bad.Warning = "showing the last good reading"
	if mustRecord(t, s, bad) != 0 {
		t.Error("a snapshot with a warning was recorded")
	}
	bad = snap(t0, 50, rst(time.Hour))
	bad.Status = usage.StatusError
	if mustRecord(t, s, bad) != 0 {
		t.Error("an error snapshot was recorded")
	}
	bad = snap(time.Time{}, 50, nil)
	if mustRecord(t, s, bad) != 0 {
		t.Error("a snapshot without a time was recorded")
	}
	bad = snap(t0, 50, rst(-time.Minute)) // the window already ended
	if mustRecord(t, s, bad) != 0 {
		t.Error("an expired window was recorded")
	}
	if len(readAll(t, s)) != 0 {
		t.Error("something got through")
	}
}

func TestSeedAfterReopenAvoidsADuplicate(t *testing.T) {
	s := newStore(t)
	reset := rst(5 * time.Hour)
	mustRecord(t, s, snap(t0, 22, reset))
	s2 := OpenAt(s.root)
	if n := mustRecord(t, s2, snap(t0.Add(2*time.Minute), 22, reset)); n != 0 {
		t.Fatalf("a restarted store wrote %d duplicate(s)", n)
	}
}

func TestTruncatedLineIsIgnoredAndNextSampleIsKept(t *testing.T) {
	s := newStore(t)
	mustRecord(t, s, snap(t0, 10, rst(5*time.Hour)))
	path := filepath.Join(s.dir, monthFile(t0))
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	f.WriteString(`{"t":1764720000,"p":"claude","m":"five_hour","u":4`) // a crash mid-write
	f.Close()
	s2 := OpenAt(s.root)
	mustRecord(t, s2, snap(t0.Add(20*time.Minute), 30, rst(5*time.Hour)))
	got := readAll(t, s2)
	if len(got) != 2 || got[1].Pct != 30 {
		t.Fatalf("the sample after a truncated fragment was lost: %+v", got)
	}
}

func TestUnknownKeysAndJunkLinesAreIgnored(t *testing.T) {
	s := newStore(t)
	os.MkdirAll(s.dir, 0o755)
	body := `{"t":1796115600,"p":"claude","m":"five_hour","u":12,"future":"x"}` + "\n" +
		"not json\n" + `{"t":1796119200,"p":"claude","m":"five_hour"}` + "\n" + "\n" +
		`{"t":1796122800,"p":"claude","m":"five_hour","u":15}` + "\n"
	os.WriteFile(filepath.Join(s.dir, "samples-2026-12.jsonl"), []byte(body), 0o644)
	got := readAll(t, s)
	if len(got) != 2 || got[0].Pct != 12 || got[1].Pct != 15 {
		t.Fatalf("got %+v", got)
	}
}

func TestMonthRollover(t *testing.T) {
	s := newStore(t)
	dec := time.Date(2026, 12, 31, 23, 50, 0, 0, time.UTC)
	mustRecord(t, s, snap(dec, 10, nil))
	mustRecord(t, s, snap(dec.Add(20*time.Minute), 12, nil))
	for _, name := range []string{"samples-2026-12.jsonl", "samples-2027-01.jsonl"} {
		if _, err := os.Stat(filepath.Join(s.dir, name)); err != nil {
			t.Errorf("missing %s", name)
		}
	}
	got, _ := s.Read("claude", "five_hour", dec.Add(-time.Hour), dec.Add(time.Hour))
	if len(got) != 2 {
		t.Fatalf("read across months: %+v", got)
	}
}

func TestReadDeduplicatesNearIdenticalReadings(t *testing.T) {
	s := newStore(t)
	other := OpenAt(s.root) // a second panel
	mustRecord(t, s, snap(t0, 40, nil))
	mustRecord(t, other, snap(t0.Add(5*time.Second), 40, nil))
	mustRecord(t, s, snap(t0.Add(40*time.Second), 40.1, nil))
	if got := readAll(t, s); len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
}

func TestMetersAndStats(t *testing.T) {
	s := newStore(t)
	mustRecord(t, s, usage.Snapshot{Provider: "codex", Status: usage.StatusOK, FetchedAt: t0,
		Meters: []usage.Meter{{ID: "codex:primary", UsedPct: 1}, {ID: "codex:secondary", UsedPct: 2}}})
	mustRecord(t, s, snap(t0, 5, nil))
	keys, _ := s.Meters(t0.Add(-time.Hour))
	if len(keys) != 3 || keys[0].Provider != "claude" {
		t.Fatalf("keys: %+v", keys)
	}
	st, err := s.Stats()
	if err != nil || st.Samples != 3 || st.Meters != 3 || st.Files != 1 || st.Bytes == 0 || !st.First.Equal(t0) {
		t.Fatalf("stats: %+v %v", st, err)
	}
}

func TestForgetErasesTheDataFolderOnly(t *testing.T) {
	s := newStore(t)
	mustRecord(t, s, snap(t0, 5, nil))
	os.MkdirAll(filepath.Join(s.root, "tokens"), 0o755)
	os.WriteFile(filepath.Join(s.root, "tokens", "state.json"), []byte("{}"), 0o644)
	if err := s.Forget(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.root); !os.IsNotExist(err) {
		t.Fatalf("the data folder survived: %v", err)
	}
	if len(readAll(t, s)) != 0 {
		t.Fatal("data came back")
	}
	if err := s.Forget(); err != nil {
		t.Fatalf("forgetting twice: %v", err)
	}
}

// ---- compaction -------------------------------------------------------------

func writeMonth(t *testing.T, s *Store, month string, lines ...string) string {
	t.Helper()
	os.MkdirAll(s.dir, 0o755)
	p := filepath.Join(s.dir, "samples-"+month+".jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func sampleLine(at time.Time, pct int) string {
	return fmt.Sprintf(`{"t":%d,"p":"claude","m":"five_hour","u":%d}`, at.Unix(), pct)
}

func TestCompactCompressesOldMonthsAndKeepsRecentOnes(t *testing.T) {
	s := newStore(t)
	now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	old := writeMonth(t, s, "2026-08", sampleLine(time.Date(2026, 8, 3, 10, 0, 0, 0, time.UTC), 11))
	recent := writeMonth(t, s, "2026-11", sampleLine(time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC), 22))
	cur := writeMonth(t, s, "2026-12", sampleLine(now, 33))
	for i := 0; i < 2; i++ { // idempotent
		if err := s.Compact(now, 0); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("an old month was not compressed")
	}
	if _, err := os.Stat(old + ".gz"); err != nil {
		t.Error("no .gz for the old month")
	}
	for _, p := range []string{recent, cur} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s should stay plain", filepath.Base(p))
		}
	}
	got, _ := s.Read("claude", "five_hour", time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), now.Add(time.Hour))
	if len(got) != 3 || got[0].Pct != 11 {
		t.Fatalf("after compaction: %+v", got)
	}
	zr, _ := os.Open(old + ".gz")
	if _, err := gzip.NewReader(zr); err != nil {
		t.Errorf("the .gz is not valid: %v", err)
	}
	zr.Close()
}

func TestCompactRetentionDeletesOnlyWhatIsOlderThanKeepDays(t *testing.T) {
	s := newStore(t)
	now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	writeMonth(t, s, "2025-01", sampleLine(time.Date(2025, 1, 3, 0, 0, 0, 0, time.UTC), 1))
	writeMonth(t, s, "2026-08", sampleLine(time.Date(2026, 8, 3, 0, 0, 0, 0, time.UTC), 2))
	writeMonth(t, s, "2026-11", sampleLine(time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC), 3))
	tok := filepath.Join(s.root, "tokens")
	os.MkdirAll(tok, 0o755)
	os.WriteFile(filepath.Join(tok, "claude-2026-01.json"), []byte("{}"), 0o644)
	os.WriteFile(filepath.Join(tok, "claude-2026-11.json"), []byte("{}"), 0o644)
	os.WriteFile(filepath.Join(tok, "state.json"), []byte("{}"), 0o644)
	if err := s.Compact(now, 90); err != nil {
		t.Fatal(err)
	}
	ents, _ := os.ReadDir(s.dir)
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	if strings.Join(names, ",") != "samples-2026-11.jsonl" {
		t.Errorf("history left: %v", names)
	}
	if _, err := os.Stat(filepath.Join(tok, "claude-2026-01.json")); !os.IsNotExist(err) {
		t.Error("an old token month survived")
	}
	for _, keep := range []string{"claude-2026-11.json", "state.json"} {
		if _, err := os.Stat(filepath.Join(tok, keep)); err != nil {
			t.Errorf("%s should stay: %v", keep, err)
		}
	}
	// forever
	writeMonth(t, s, "2020-01", sampleLine(time.Date(2020, 1, 3, 0, 0, 0, 0, time.UTC), 1))
	s.Compact(now, 0)
	if _, err := os.Stat(filepath.Join(s.dir, "samples-2020-01.jsonl.gz")); err != nil {
		t.Error("keepDays=0 must never delete")
	}
}

func TestMonthPresentTwiceIsReadOnceAndNextCompactFinishesTheJob(t *testing.T) {
	s := newStore(t)
	now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	p := writeMonth(t, s, "2026-08", sampleLine(time.Date(2026, 8, 3, 10, 0, 0, 0, time.UTC), 11))
	data, _ := os.ReadFile(p)
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write(data)
	zw.Close()
	os.WriteFile(p+".gz", buf.Bytes(), 0o644) // both copies exist
	got, _ := s.Read("claude", "five_hour", time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), now)
	if len(got) != 1 {
		t.Fatalf("a month present twice was read %d times", len(got))
	}
	s.Compact(now, 0)
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Error("the next Compact should finish the job")
	}
}

func TestReadSurvivesAFileVanishingAfterTheListing(t *testing.T) {
	s := newStore(t)
	mustRecord(t, s, snap(t0, 40, nil))
	old := openFile
	defer func() { openFile = old }()
	openFile = func(name string) (*os.File, error) {
		if strings.HasSuffix(name, ".jsonl") {
			return nil, os.ErrNotExist
		}
		return old(name)
	}
	if got := readAll(t, s); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

// ---- concurrency ------------------------------------------------------------

func TestConcurrentRecordsKeepEveryLineValid(t *testing.T) {
	root := filepath.Join(t.TempDir(), "data")
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			s := OpenAt(root)
			for i := 0; i < 200; i++ {
				sn := usage.Snapshot{Provider: fmt.Sprintf("p%d", g), Status: usage.StatusOK, FetchedAt: t0.Add(time.Duration(i) * time.Minute),
					Meters: []usage.Meter{{ID: "m", UsedPct: float64(i % 100)}}}
				if _, err := s.Record(sn); err != nil {
					t.Error(err)
					return
				}
			}
		}(g)
	}
	wg.Wait()
	assertAllLinesValid(t, root, 8*200)
}

func assertAllLinesValid(t *testing.T, root string, want int) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "history", monthFile(t0)))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, l := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		if l == "" {
			continue // harmless (readers skip it): two writers racing on the "last byte is a newline" check can leave one
		}
		var x line
		if err := json.Unmarshal([]byte(l), &x); err != nil || x.T == 0 {
			t.Fatalf("broken line %q: %v", l, err)
		}
		n++
	}
	if n != want {
		t.Fatalf("%d lines, want %d", n, want)
	}
}

func TestTwoProcessesAppendWithoutMixingBytes(t *testing.T) {
	if os.Getenv("LIMITLY_HISTORY_CHILD") != "" {
		return
	}
	root := filepath.Join(t.TempDir(), "data")
	var cmds []*exec.Cmd
	for i := 0; i < 2; i++ {
		c := exec.Command(os.Args[0], "-test.run=^TestHelperRecorder$")
		c.Env = append(os.Environ(), "LIMITLY_HISTORY_CHILD="+fmt.Sprint(i+1), "LIMITLY_HISTORY_ROOT="+root)
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		cmds = append(cmds, c)
	}
	for _, c := range cmds {
		if err := c.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	assertAllLinesValid(t, root, 2*300)
}

// TestHelperRecorder is the body of the child processes of the test above (a no-op otherwise).
func TestHelperRecorder(t *testing.T) {
	id := os.Getenv("LIMITLY_HISTORY_CHILD")
	if id == "" {
		return
	}
	s := OpenAt(os.Getenv("LIMITLY_HISTORY_ROOT"))
	for i := 0; i < 300; i++ {
		sn := usage.Snapshot{Provider: "proc" + id, Status: usage.StatusOK, FetchedAt: t0.Add(time.Duration(i) * time.Minute),
			Meters: []usage.Meter{{ID: "m", UsedPct: float64(i % 100)}}}
		if _, err := s.Record(sn); err != nil {
			t.Fatal(err)
		}
	}
}

func TestResetChangedTable(t *testing.T) {
	a := Sample{T: t0, ResetsAt: t0.Add(5 * time.Hour)}
	cases := []struct {
		name string
		cur  Sample
		want bool
	}{
		{"same", Sample{T: t0.Add(time.Minute), ResetsAt: a.ResetsAt}, false},
		{"drifts with the clock", Sample{T: t0.Add(time.Hour), ResetsAt: a.ResetsAt.Add(time.Hour + 20*time.Second)}, false},
		{"jumps", Sample{T: t0.Add(time.Minute), ResetsAt: a.ResetsAt.Add(5 * time.Hour)}, true},
		{"becomes unknown", Sample{T: t0.Add(time.Minute)}, true},
	}
	for _, c := range cases {
		if got := resetChanged(a, c.cur); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if resetChanged(Sample{}, Sample{T: t0}) {
		t.Error("two unknowns are not a change")
	}
}
