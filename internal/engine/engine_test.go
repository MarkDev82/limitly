package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/MarkDev82/clean_usage/internal/cache"
	"github.com/MarkDev82/clean_usage/internal/usage"
)

type fake struct {
	id    string
	snap  usage.Snapshot
	err   error
	calls int
}

func (f *fake) ID() string             { return f.id }
func (f *fake) Name() string           { return strings.ToUpper(f.id) }
func (f *fake) Accent() string         { return "#808080" }
func (f *fake) Detect() (string, bool) { return "/bin/" + f.id, true }
func (f *fake) Fetch(context.Context, string) (usage.Snapshot, error) {
	f.calls++
	return f.snap, f.err
}

func good(id string) usage.Snapshot {
	return usage.Snapshot{Provider: id, Status: usage.StatusOK, Plan: "Pro", FetchedAt: time.Now().Add(-time.Hour),
		Meters: []usage.Meter{{ID: "m", Label: "M", UsedPct: 10}}}
}

func TestFetchNotInstalled(t *testing.T) {
	f := &fake{id: "x"}
	s := Fetch(context.Background(), Detected{Provider: f, Found: false}, nil)
	if s.Status != usage.StatusNotInstalled || f.calls != 0 {
		t.Fatalf("status=%v calls=%d: a missing tool must not be run", s.Status, f.calls)
	}
}

func TestFetchSuccessStampsProviderAndTime(t *testing.T) {
	f := &fake{id: "x", snap: usage.Snapshot{Status: usage.StatusOK, Meters: []usage.Meter{{ID: "m"}}}}
	before := time.Now()
	s := Fetch(context.Background(), Detected{Provider: f, Found: true}, nil)
	if s.Provider != "x" || s.FetchedAt.Before(before) {
		t.Fatalf("snapshot not stamped: %+v", s)
	}
}

func TestFetchErrorKeepsLastGoodData(t *testing.T) {
	f := &fake{id: "x", err: errors.New("boom\nwith   newlines")}
	prev := good("x")
	s := Fetch(context.Background(), Detected{Provider: f, Found: true}, &prev)
	if !s.HasData() || s.Plan != "Pro" {
		t.Fatalf("last good data was dropped: %+v", s)
	}
	if s.Warning != "boom with newlines" {
		t.Errorf("warning = %q", s.Warning)
	}
	if !s.FetchedAt.Equal(prev.FetchedAt) {
		t.Error("stale data must keep its original timestamp so its age stays honest")
	}
}

func TestFetchErrorWithoutHistoryIsAnErrorSnapshot(t *testing.T) {
	f := &fake{id: "x", err: errors.New(strings.Repeat("a", 500))}
	s := Fetch(context.Background(), Detected{Provider: f, Found: true}, nil)
	if s.Status != usage.StatusError || s.HasData() {
		t.Fatalf("expected an error snapshot, got %+v", s)
	}
	if len(s.Message) > 200 {
		t.Errorf("message not shortened: %d chars", len(s.Message))
	}
}

func TestFetchAllRunsInParallelAndPersists(t *testing.T) {
	t.Setenv("CLEANUSAGE_HOME", t.TempDir())
	a := &fake{id: "a", snap: good("a")}
	b := &fake{id: "b", err: errors.New("down")}
	snaps := FetchAll(context.Background(), []Detected{{Provider: a, Found: true}, {Provider: b, Found: true}})
	if len(snaps) != 2 || snaps[0].Provider != "a" || snaps[1].Status != usage.StatusError {
		t.Fatalf("unexpected results: %+v", snaps)
	}
	if s, ok := cache.Read("a"); !ok || !s.HasData() {
		t.Error("successful result not cached")
	}
	// the failed provider had no history; a later failure must reuse the cached good data
	cache.Write(good("b"))
	again := FetchAll(context.Background(), []Detected{{Provider: b, Found: true}})
	if !again[0].HasData() || again[0].Warning == "" {
		t.Errorf("cached data should be kept with a warning: %+v", again[0])
	}
}

func TestCached(t *testing.T) {
	t.Setenv("CLEANUSAGE_HOME", t.TempDir())
	cache.Write(good("a"))
	out := Cached([]Detected{
		{Provider: &fake{id: "a"}, Found: true},
		{Provider: &fake{id: "b"}, Found: true},  // no cache: omitted
		{Provider: &fake{id: "c"}, Found: false}, // missing tool: reported
	})
	if len(out) != 2 || out[0].Provider != "a" || out[1].Status != usage.StatusNotInstalled {
		t.Fatalf("unexpected: %+v", out)
	}
}
