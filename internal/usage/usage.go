// Package usage is the provider-agnostic data model shared by every adapter,
// the on-disk cache, the CLI output and the TUI.
//
// Everything is normalised to "percent used" (0..100) so that tools which
// report "remaining" (Antigravity) and tools which report "used" (Claude
// Code, Codex) can be rendered by the same code.
package usage

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// Status describes whether a provider produced usable limit data.
type Status string

const (
	StatusOK           Status = "ok"
	StatusNotInstalled Status = "not_installed"
	StatusLoggedOut    Status = "logged_out"
	StatusNoLimits     Status = "no_limits" // e.g. API-key auth: nothing to meter
	StatusError        Status = "error"
)

// Meter is one rate-limit window of a provider.
type Meter struct {
	ID         string     `json:"id"`
	Label      string     `json:"label"`
	Group      string     `json:"group,omitempty"`    // meters of one group are drawn together
	UsedPct    float64    `json:"usedPct"`            // 0..100
	ResetsAt   *time.Time `json:"resetsAt,omitempty"` // nil: idle window / unknown
	WindowMins int        `json:"windowMins,omitempty"`
	Note       string     `json:"note,omitempty"`
}

// Detail is a free-form "label: value" line shown under the meters.
type Detail struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Snapshot is everything known about one provider at one point in time.
type Snapshot struct {
	Provider  string    `json:"provider"`
	Plan      string    `json:"plan,omitempty"`
	Status    Status    `json:"status"`
	Message   string    `json:"message,omitempty"`
	Meters    []Meter   `json:"meters,omitempty"`
	Details   []Detail  `json:"details,omitempty"`
	Source    string    `json:"source,omitempty"`
	FetchedAt time.Time `json:"fetchedAt"`

	// Warning is set when the latest refresh failed but an older, still
	// useful snapshot is being shown instead.
	Warning string `json:"warning,omitempty"`
}

// HasData reports whether the snapshot carries meters worth drawing.
func (s Snapshot) HasData() bool { return s.Status == StatusOK && len(s.Meters) > 0 }

// Age is how old the data is.
func (s Snapshot) Age(now time.Time) time.Duration {
	if s.FetchedAt.IsZero() {
		return 0
	}
	return now.Sub(s.FetchedAt)
}

// Effective returns the percentage that should be displayed at `now`.
// When the reset time has already passed the window has rolled over, so the
// stale percentage would be misleading: report 0 and flag it.
func (m Meter) Effective(now time.Time) (used float64, rolledOver bool) {
	used = clamp(m.UsedPct, 0, 100)
	if m.ResetsAt != nil && !m.ResetsAt.IsZero() && !now.Before(*m.ResetsAt) {
		return 0, true
	}
	return used, false
}

// Remaining is the complement of Effective.
func (m Meter) Remaining(now time.Time) float64 {
	u, _ := m.Effective(now)
	return 100 - u
}

// UntilReset returns the time left until the window resets and whether a
// reset time is known.
func (m Meter) UntilReset(now time.Time) (time.Duration, bool) {
	if m.ResetsAt == nil || m.ResetsAt.IsZero() {
		return 0, false
	}
	d := m.ResetsAt.Sub(now)
	if d < 0 {
		d = 0
	}
	return d, true
}

// WindowLabel turns a window length in minutes into a human label.
func WindowLabel(mins int) string {
	switch {
	case mins <= 0:
		return "Limit"
	case mins == 300:
		return "Session (5h)"
	case mins == 24*60:
		return "Daily"
	case mins >= 6*24*60 && mins <= 8*24*60: // ~7 days
		return "Weekly"
	case mins >= 28*24*60 && mins <= 31*24*60:
		return "Monthly"
	case mins%(24*60) == 0:
		return fmt.Sprintf("%dd limit", mins/(24*60))
	case mins%60 == 0:
		return fmt.Sprintf("%dh limit", mins/60)
	default:
		return fmt.Sprintf("%dm limit", mins)
	}
}

// Countdown formats a duration the way the TUI shows it: "42s", "37m",
// "1h 12m", "2d 19h".
func Countdown(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(math.Ceil(d.Minutes())))
	case d < 24*time.Hour:
		h := int(d.Hours())
		m := int(d.Minutes()) % 60
		return fmt.Sprintf("%dh %02dm", h, m)
	default:
		days := int(d.Hours()) / 24
		h := int(d.Hours()) % 24
		return fmt.Sprintf("%dd %dh", days, h)
	}
}

// Ago formats how long ago something happened: "just now", "42s ago",
// "5m ago", "3h ago", "2d ago".
func Ago(d time.Duration) string {
	if d < 5*time.Second {
		return "just now"
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours())/24)
	}
}

// Slug builds a stable lower-case ID from a human label.
func Slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('_')
				dash = true
			}
		}
	}
	return strings.TrimRight(b.String(), "_")
}

func clamp(v, lo, hi float64) float64 {
	if math.IsNaN(v) {
		return lo
	}
	return math.Max(lo, math.Min(hi, v))
}
