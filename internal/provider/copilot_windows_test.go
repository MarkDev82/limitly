//go:build windows

package provider

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/MarkDev82/clean_usage/internal/usage"
)

func fetchFake(t *testing.T, mode string) (usage.Snapshot, error, time.Duration) {
	t.Helper()
	t.Setenv("FAKE_COPILOT_TUI", mode)
	t.Setenv("CLEANUSAGE_HOME", t.TempDir())
	t.Setenv("COPILOT_HOME", t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 70*time.Second)
	defer cancel()
	start := time.Now()
	s, err := (&Copilot{}).Fetch(ctx, os.Args[0])
	return s, err, time.Since(start)
}

// The whole scraper in a real ConPTY: trust question, typing /usage, reading the screen.
func TestCopilotScrapeThroughARealPseudoConsole(t *testing.T) {
	for _, mode := range []string{"trust", "notrust"} {
		s, err, took := fetchFake(t, mode)
		if err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		if s.Status != usage.StatusOK || len(s.Meters) != 1 || s.Meters[0].UsedPct != 12 {
			t.Fatalf("%s: snapshot = %+v", mode, s)
		}
		if len(s.Details) != 1 || s.Details[0].Value != "24 / 200" {
			t.Errorf("%s: details = %+v", mode, s.Details)
		}
		if took > 30*time.Second {
			t.Errorf("%s: took %v", mode, took)
		}
	}
}

func TestCopilotNotSignedInIsReportedNotFailed(t *testing.T) {
	old := copilotLoginWait
	copilotLoginWait = 1500 * time.Millisecond
	defer func() { copilotLoginWait = old }()
	s, err, _ := fetchFake(t, "loggedout")
	if err != nil {
		t.Fatal(err)
	}
	if s.Status != usage.StatusLoggedOut || s.Message == "" {
		t.Fatalf("snapshot = %+v", s)
	}
}
