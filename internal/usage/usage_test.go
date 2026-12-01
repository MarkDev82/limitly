package usage

import (
	"testing"
	"time"
)

func TestCountdown(t *testing.T) {
	cases := map[time.Duration]string{
		-time.Second:                          "0s",
		42 * time.Second:                      "42s",
		59*time.Second + 500*time.Millisecond: "59s",
		time.Minute:                           "1m",
		37*time.Minute + 10*time.Second:       "38m",
		time.Hour:                             "1h 00m",
		3*time.Hour + 45*time.Minute:          "3h 45m",
		23*time.Hour + 59*time.Minute:         "23h 59m",
		24 * time.Hour:                        "1d 0h",
		2*24*time.Hour + 19*time.Hour:         "2d 19h",
	}
	for d, want := range cases {
		if got := Countdown(d); got != want {
			t.Errorf("Countdown(%v) = %q want %q", d, got, want)
		}
	}
}

func TestAgo(t *testing.T) {
	cases := map[time.Duration]string{
		time.Second:      "just now",
		30 * time.Second: "30s ago",
		5 * time.Minute:  "5m ago",
		3 * time.Hour:    "3h ago",
		50 * time.Hour:   "2d ago",
	}
	for d, want := range cases {
		if got := Ago(d); got != want {
			t.Errorf("Ago(%v) = %q want %q", d, got, want)
		}
	}
}

func TestEffectiveRollsOver(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	future, past := now.Add(time.Hour), now.Add(-time.Minute)

	m := Meter{UsedPct: 40, ResetsAt: &future}
	if u, rolled := m.Effective(now); u != 40 || rolled {
		t.Errorf("future reset: %v %v", u, rolled)
	}
	m.ResetsAt = &past
	if u, rolled := m.Effective(now); u != 0 || !rolled {
		t.Errorf("past reset should read 0%% and rolled over: %v %v", u, rolled)
	}
	m.ResetsAt = nil
	if u, rolled := m.Effective(now); u != 40 || rolled {
		t.Errorf("no reset time must never roll over: %v %v", u, rolled)
	}
	if u, _ := (Meter{UsedPct: 140}).Effective(now); u != 100 {
		t.Errorf("not clamped: %v", u)
	}
	if u, _ := (Meter{UsedPct: -3}).Effective(now); u != 0 {
		t.Errorf("not clamped: %v", u)
	}
	if got := (Meter{UsedPct: 30}).Remaining(now); got != 70 {
		t.Errorf("Remaining = %v", got)
	}
}

func TestSlug(t *testing.T) {
	cases := map[string]string{"Opus only": "opus_only", "  Weekly · Sonnet ": "weekly_sonnet", "5h!": "5h", "": ""}
	for in, want := range cases {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q want %q", in, got, want)
		}
	}
}

func TestSnapshotHasData(t *testing.T) {
	if (Snapshot{Status: StatusOK}).HasData() {
		t.Error("no meters means no data")
	}
	if !(Snapshot{Status: StatusOK, Meters: []Meter{{}}}).HasData() {
		t.Error("meters should count as data")
	}
	if (Snapshot{Status: StatusError, Meters: []Meter{{}}}).HasData() {
		t.Error("error snapshots carry no data")
	}
}
