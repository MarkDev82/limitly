package tokens

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

var base = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC) // "now" of the index tests

func newIndex(t *testing.T, root, data string, src ...Source) *Index {
	t.Helper()
	ix := OpenAt(data, src...)
	ix.now = func() time.Time { return base }
	ix.minGap = 0
	return ix
}

func refresh(t *testing.T, ix *Index) RefreshInfo {
	t.Helper()
	info, err := ix.Refresh(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func sumAll(ix *Index, provider string) Counts {
	var c Counts
	for _, b := range ix.Hours(provider, time.Unix(0, 0), base.AddDate(1, 0, 0)) {
		c = c.Add(b.Total())
	}
	return c
}

// logs writes a Claude log with n messages spread over the hours before `base`.
func logs(t *testing.T, root string, n int) string {
	t.Helper()
	p := filepath.Join(root, "proj", "s.jsonl")
	var sb strings.Builder
	for i := 0; i < n; i++ {
		ts := base.Add(-time.Duration(n-i) * 30 * time.Minute).Format("2006-01-02T15:04:05.000Z")
		sb.WriteString(cl(fmt.Sprintf("m%d", i), "claude-opus-5", ts, 10, 20, 100, 5))
	}
	write(t, p, sb.String())
	return p
}

func monthFiles(t *testing.T, data string) map[string]string {
	t.Helper()
	out := map[string]string{}
	ents, _ := os.ReadDir(filepath.Join(data, "tokens"))
	for _, e := range ents {
		if e.Name() == "state.json" {
			continue
		}
		b, _ := os.ReadFile(filepath.Join(data, "tokens", e.Name()))
		out[e.Name()] = string(b)
	}
	return out
}

func TestRefreshIsIdempotent(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	logs(t, root, 12)
	ix := newIndex(t, root, data, NewClaude(root))
	refresh(t, ix)
	first := monthFiles(t, data)
	want := sumAll(ix, "claude")
	if want.N != 12 || want.Out != 240 {
		t.Fatalf("first pass total %+v", want)
	}
	for i := 0; i < 3; i++ {
		refresh(t, ix)
	}
	if fmt.Sprint(first) != fmt.Sprint(monthFiles(t, data)) {
		t.Fatal("repeating a pass changed the files")
	}
	if sumAll(ix, "claude") != want {
		t.Fatal("repeating a pass changed the totals")
	}
}

func TestDeletedLogsNeverSubtract(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	p := logs(t, root, 6)
	ix := newIndex(t, root, data, NewClaude(root))
	refresh(t, ix)
	want := sumAll(ix, "claude")
	os.Remove(p)
	refresh(t, ix)
	if got := sumAll(ix, "claude"); got != want {
		t.Fatalf("deleting the log changed the total: %+v → %+v", want, got)
	}
	// and a brand new process still sees them
	ix2 := newIndex(t, root, data, NewClaude(root))
	if got := sumAll(ix2, "claude"); got != want {
		t.Fatalf("reopened index lost data: %+v", got)
	}
}

func TestGrowingALogGrowsTheTotalByExactlyWhatWasAdded(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	p := logs(t, root, 6)
	ix := newIndex(t, root, data, NewClaude(root))
	refresh(t, ix)
	before := sumAll(ix, "claude")
	add := cl("late1", "claude-opus-5", base.Add(-10*time.Minute).Format("2006-01-02T15:04:05.000Z"), 7, 11, 13, 17) +
		cl("late2", "claude-sonnet-5-5", base.Add(-5*time.Minute).Format("2006-01-02T15:04:05.000Z"), 1, 2, 3, 4)
	appendTo(t, p, add)
	refresh(t, ix)
	delta := Counts{In: 8, Out: 13, CR: 16, CW: 21, N: 2}
	if got := sumAll(ix, "claude"); got != before.Add(delta) {
		t.Fatalf("same process: %+v, want %+v", got, before.Add(delta))
	}
	// a new process (new Index, new Source) over the same files agrees
	ix2 := newIndex(t, root, data, NewClaude(root))
	refresh(t, ix2)
	if got := sumAll(ix2, "claude"); got != before.Add(delta) {
		t.Fatalf("reopened: %+v", got)
	}
}

func TestRebuildRepairsAnInflatedBucket(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	logs(t, root, 6)
	ix := newIndex(t, root, data, NewClaude(root))
	refresh(t, ix)
	want := sumAll(ix, "claude")

	// inflate one hour by hand
	files := monthFiles(t, data)
	var name string
	for n := range files {
		name = n
	}
	var d monthDoc
	json.Unmarshal([]byte(files[name]), &d)
	for h, models := range d.Hours {
		for m, c := range models {
			c.O += 1_000_000
			models[m] = c
		}
		d.Hours[h] = models
		break
	}
	b, _ := json.Marshal(d)
	os.WriteFile(filepath.Join(data, "tokens", name), b, 0o644)

	ix2 := newIndex(t, root, data, NewClaude(root))
	refresh(t, ix2)
	if sumAll(ix2, "claude") == want {
		t.Fatal("a normal pass must keep the larger stored value (it is a max-merge)")
	}
	ix2.Rebuild("claude")
	refresh(t, ix2)
	if got := sumAll(ix2, "claude"); got != want {
		t.Fatalf("Rebuild did not repair the bucket: %+v, want %+v", got, want)
	}
}

func TestRebuildKeepsHoursWhoseLogsAreGone(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	logs(t, root, 6)
	ix := newIndex(t, root, data, NewClaude(root))
	refresh(t, ix)
	// an older hour, whose log no longer exists, is already stored
	old := base.AddDate(0, 0, -20)
	doc := monthDoc{V: 1, Provider: "claude", Hours: map[string]map[string]cnt{
		fmt.Sprint(hourOf(old)): {"claude-opus-5": {I: 1, O: 2, R: 3, W: 4, N: 1}},
	}}
	b, _ := json.Marshal(doc)
	os.WriteFile(ix.monthPath("claude", monthOf(hourOf(old))), b, 0o644)

	ix2 := newIndex(t, root, data, NewClaude(root))
	ix2.Rebuild("claude")
	refresh(t, ix2)
	found := false
	for _, bk := range ix2.Hours("claude", old.Add(-time.Hour), old.Add(time.Hour)) {
		if bk.Total().Out == 2 {
			found = true
		}
	}
	if !found {
		t.Fatal("Rebuild erased an hour whose log is gone")
	}
}

func TestANewerAlgorithmOnDiskIsLeftAlone(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	logs(t, root, 4)
	ix := newIndex(t, root, data, NewClaude(root))
	refresh(t, ix)
	before := monthFiles(t, data)
	stateBefore, _ := os.ReadFile(filepath.Join(data, "tokens", "state.json"))

	algo = 0 // this binary is older than what wrote the files
	defer func() { algo = Algo }()
	appendTo(t, filepath.Join(root, "proj", "s.jsonl"), cl("new", "claude-opus-5", base.Add(-time.Minute).Format("2006-01-02T15:04:05.000Z"), 1, 1, 1, 1))
	info := refresh(t, newIndex(t, root, data, NewClaude(root)))
	if len(info.ReadOnly) != 1 || info.ReadOnly[0] != "claude" {
		t.Fatalf("ReadOnly = %v", info.ReadOnly)
	}
	if fmt.Sprint(before) != fmt.Sprint(monthFiles(t, data)) {
		t.Fatal("an older writer changed the files")
	}
	stateAfter, _ := os.ReadFile(filepath.Join(data, "tokens", "state.json"))
	if string(stateBefore) != string(stateAfter) {
		t.Fatal("an older writer changed state.json")
	}
}

func TestANewAlgorithmReplacesTheNumbersOfExistingLogs(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	logs(t, root, 6)
	ix := newIndex(t, root, data, NewClaude(root))
	refresh(t, ix)
	want := sumAll(ix, "claude")
	// inflate by hand, as an old counting bug would have
	for name, content := range monthFiles(t, data) {
		var d monthDoc
		json.Unmarshal([]byte(content), &d)
		for h, models := range d.Hours {
			for m, c := range models {
				c.O *= 10
				models[m] = c
			}
			d.Hours[h] = models
		}
		b, _ := json.Marshal(d)
		os.WriteFile(filepath.Join(data, "tokens", name), b, 0o644)
	}
	algo = Algo + 1 // a corrected counting rule ships
	defer func() { algo = Algo }()
	ix2 := newIndex(t, root, data, NewClaude(root))
	refresh(t, ix2)
	if got := sumAll(ix2, "claude"); got != want {
		t.Fatalf("the new algorithm should have replaced the inflated numbers: %+v want %+v", got, want)
	}
	if v, _, _ := ix2.Info("claude"); v != Algo+1 {
		t.Fatalf("saved algo = %d", v)
	}
}

type spySource struct {
	Source
	sinces []time.Time
}

func (s *spySource) Scan(c context.Context, since time.Time) ([]Event, ScanInfo, error) {
	s.sinces = append(s.sinces, since)
	return s.Source.Scan(c, since)
}

func TestTheScanWindowStartsAnHourAndADayBeforeTheLastPass(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	logs(t, root, 4)
	spy := &spySource{Source: NewClaude(root)}
	ix := newIndex(t, root, data, spy)
	refresh(t, ix)
	if !spy.sinces[0].IsZero() {
		t.Fatalf("the first pass is complete: since = %v", spy.sinces[0])
	}
	ix.now = func() time.Time { return base.Add(6 * time.Hour) }
	refresh(t, ix)
	want := floorHour(base.Add(-time.Hour)).Add(-24 * time.Hour)
	if !spy.sinces[1].Equal(want) {
		t.Fatalf("since = %v, want %v", spy.sinces[1], want)
	}
}

func TestAnotherPanelsRecentPassIsReusedNotRepeated(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	logs(t, root, 4)
	spy := &spySource{Source: NewClaude(root)}
	a := newIndex(t, root, data, NewClaude(root))
	a.minGap = 2 * time.Minute
	refresh(t, a)
	b := newIndex(t, root, data, spy)
	b.minGap = 2 * time.Minute
	info := refresh(t, b)
	if len(spy.sinces) != 0 || len(info.Reused) != 1 {
		t.Fatalf("scans=%d reused=%v", len(spy.sinces), info.Reused)
	}
	if sumAll(b, "claude").N != 4 {
		t.Fatal("the reused data was not loaded")
	}
}

func TestDamagedDataFileIsReportedAndRepaired(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	logs(t, root, 4)
	ix := newIndex(t, root, data, NewClaude(root))
	refresh(t, ix)
	want := sumAll(ix, "claude")
	for name := range monthFiles(t, data) {
		os.WriteFile(filepath.Join(data, "tokens", name), []byte("{ not json"), 0o644)
	}
	ix2 := newIndex(t, root, data, NewClaude(root))
	info := refresh(t, ix2)
	if len(info.Warnings) == 0 {
		t.Fatal("a damaged file must be reported")
	}
	if got := sumAll(ix2, "claude"); got != want {
		t.Fatalf("the data was not rebuilt from the logs: %+v", got)
	}
}

func TestNewMonthMakesANewFile(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	write(t, filepath.Join(root, "p", "s.jsonl"),
		cl("a", "claude-opus-5", "2026-11-30T23:30:00.000Z", 1, 1, 1, 1)+cl("b", "claude-opus-5", "2026-12-01T00:30:00.000Z", 1, 1, 1, 1))
	ix := newIndex(t, root, data, NewClaude(root))
	refresh(t, ix)
	files := monthFiles(t, data)
	if _, ok := files["claude-2026-11.json"]; !ok {
		t.Errorf("no November file: %v", keys(files))
	}
	if _, ok := files["claude-2026-12.json"]; !ok {
		t.Errorf("no December file: %v", keys(files))
	}
}

func keys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestKeepDaysDoesNotStoreOlderEvents(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	write(t, filepath.Join(root, "p", "s.jsonl"),
		cl("old", "claude-opus-5", "2026-01-10T10:00:00.000Z", 1, 1, 1, 1)+cl("new", "claude-opus-5", "2026-11-30T10:00:00.000Z", 1, 1, 1, 1))
	ix := newIndex(t, root, data, NewClaude(root))
	ix.SetKeepDays(30)
	refresh(t, ix)
	if got := sumAll(ix, "claude"); got.N != 1 {
		t.Fatalf("an event older than the retention was stored: %+v", got)
	}
}

func TestHoursQueryRange(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	logs(t, root, 8) // every half hour for four hours before base
	ix := newIndex(t, root, data, NewClaude(root))
	refresh(t, ix)
	all := ix.Hours("claude", base.Add(-24*time.Hour), base)
	if len(all) < 4 {
		t.Fatalf("%d buckets", len(all))
	}
	for i := 1; i < len(all); i++ {
		if all[i].Hour <= all[i-1].Hour {
			t.Fatal("buckets are not in order")
		}
	}
	one := ix.Hours("claude", all[1].Time(), all[1].Time().Add(time.Hour))
	if len(one) != 1 || one[0].Hour != all[1].Hour {
		t.Fatalf("a one-hour range returned %d buckets", len(one))
	}
	if len(ix.Hours("claude", base.Add(time.Hour), base.Add(2*time.Hour))) != 0 {
		t.Fatal("a future range must be empty")
	}
}

// ---- concurrency --------------------------------------------------------------

func TestConcurrentIndexesOverTheSameFolder(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	logs(t, root, 40)
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ix := newIndex(t, root, data, NewClaude(root))
			for j := 0; j < 3; j++ {
				if _, err := ix.Refresh(ctx, nil); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	assertValid(t, data, 40)
}

func assertValid(t *testing.T, data string, wantN int32) {
	t.Helper()
	ix := newIndex(t, "", data, NewClaude(t.TempDir()))
	got := sumAll(ix, "claude")
	if got.N != wantN || got.Out != int64(wantN)*20 {
		t.Fatalf("totals after concurrent passes: %+v, want N=%d", got, wantN)
	}
	if len(ix.warn) != 0 {
		t.Fatalf("damaged files: %v", ix.warn)
	}
}

func TestTwoProcessesRefreshTogether(t *testing.T) {
	if os.Getenv("LIMITLY_TOKENS_CHILD") != "" {
		return
	}
	root, data := t.TempDir(), t.TempDir()
	logs(t, root, 40)
	var cmds []*exec.Cmd
	for i := 0; i < 2; i++ {
		c := exec.Command(os.Args[0], "-test.run=^TestTokensHelper$")
		c.Env = append(os.Environ(), "LIMITLY_TOKENS_CHILD=1", "LIMITLY_TOKENS_ROOT="+root, "LIMITLY_TOKENS_DATA="+data)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("child failed: %v\n%s", err, out)
		}
		cmds = append(cmds, c)
	}
	assertValid(t, data, 40)
}

func TestTokensHelper(t *testing.T) {
	if os.Getenv("LIMITLY_TOKENS_CHILD") == "" {
		return
	}
	root, data := os.Getenv("LIMITLY_TOKENS_ROOT"), os.Getenv("LIMITLY_TOKENS_DATA")
	ix := newIndex(t, root, data, NewClaude(root))
	for i := 0; i < 5; i++ {
		if _, err := ix.Refresh(ctx, nil); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStateFileIsWrittenAfterTheDataFiles(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	logs(t, root, 4)
	ix := newIndex(t, root, data, NewClaude(root))
	// state.json missing = "never scanned": a pass after a crash between the two writes repeats everything
	refresh(t, ix)
	want := sumAll(ix, "claude")
	os.Remove(filepath.Join(data, "tokens", "state.json"))
	ix2 := newIndex(t, root, data, NewClaude(root))
	refresh(t, ix2)
	if got := sumAll(ix2, "claude"); got != want {
		t.Fatalf("recovery after a crash lost or duplicated data: %+v want %+v", got, want)
	}
}

// ---- privacy ------------------------------------------------------------------

func TestNothingFromTheLogsButNumbersIsStored(t *testing.T) {
	const canary = "SECRET-CANARY"
	root, data := t.TempDir(), t.TempDir()
	proj := filepath.Join(root, "C--Users-"+canary+"-project")
	ts := base.Add(-time.Hour).Format("2006-01-02T15:04:05.000Z")
	write(t, filepath.Join(proj, "s.jsonl"),
		fmt.Sprintf(`{"type":"user","message":{"content":"please read %s"}}`+"\n", canary)+
			cl("m1", "leak "+canary+" here", ts, 1, 2, 3, 4)+
			fmt.Sprintf(`{"type":"assistant","timestamp":"%s","cwd":"/home/%s","message":{"id":"m2","model":"claude-opus-5","content":[{"type":"text","text":"%s"}],"usage":{"input_tokens":1,"output_tokens":1,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`+"\n", ts, canary, canary))
	cxRoot := filepath.Join(t.TempDir(), "sessions")
	write(t, filepath.Join(cxRoot, "rollout-x.jsonl"), cxCtx("gpt-6")+cxTok(ts, 10, 5, 0, 3))
	ix := newIndex(t, root, data, NewClaude(root), NewCodex(cxRoot))
	info := refresh(t, ix)
	check := func(what, s string) {
		if strings.Contains(s, canary) {
			t.Errorf("%s contains the decoy text", what)
		}
	}
	filepath.WalkDir(data, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			check(p, string(b)+p)
		}
		return nil
	})
	check("RefreshInfo", fmt.Sprintf("%+v", info))
	for _, b := range ix.Hours("claude", time.Unix(0, 0), base.Add(time.Hour)) {
		check("buckets", fmt.Sprintf("%+v", b))
	}
}

func TestHeatGridLocalTimeAndMonday(t *testing.T) {
	madrid := time.FixedZone("CET", 3600)
	h := map[int64]float64{
		time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC).Unix() / 3600:  5,
		time.Date(2026, 12, 6, 23, 0, 0, 0, time.UTC).Unix() / 3600: 7,  // Sunday 23:00 UTC = Monday 00:00 local
		time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC).Unix() / 3600:  99, // before the range
	}
	g := HeatGrid(h, time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), madrid)
	if g[1][9] != 5 {
		t.Errorf("Tuesday 09h = %v", g[1][9])
	}
	if g[0][0] != 7 {
		t.Errorf("Monday 00h = %v", g[0][0])
	}
	wd, hr, ok := Busiest(g)
	if !ok || wd != 0 || hr != 0 {
		t.Errorf("busiest %d %d %v", wd, hr, ok)
	}
	if _, _, ok := Busiest([7][24]float64{}); ok {
		t.Error("an empty grid has no busiest cell")
	}
}

func TestCountsNewExcludesCacheReads(t *testing.T) {
	c := Counts{In: 10, Out: 20, CR: 1000, CW: 5}
	if c.New() != 35 {
		t.Fatalf("new = %d", c.New())
	}
	if math.IsNaN(float64(c.New())) {
		t.Fatal("nan")
	}
}
