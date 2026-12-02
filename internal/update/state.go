package update

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/MarkDev82/limitly/internal/atomicfile"
	"github.com/MarkDev82/limitly/internal/config"
)

// CheckEvery is how often GitHub is asked, across every running limitly.
const CheckEvery = 12 * time.Hour

// State is shared between panels through CacheDir()/update.json.
type State struct {
	CheckedAt   time.Time `json:"checkedAt"`
	Latest      string    `json:"latest,omitempty"`
	LastError   string    `json:"lastError,omitempty"`
	ErrorAt     time.Time `json:"errorAt,omitempty"`
	Installed   string    `json:"installed,omitempty"` // installed by the updater, panel not restarted yet
	Notified    string    `json:"notified,omitempty"`  // newest version the user was already told about
	NoticeShown bool      `json:"noticeShown,omitempty"`
}

func statePath() string { return filepath.Join(config.CacheDir(), "update.json") }

// ReadState returns the saved state (zero value when there is none).
func ReadState() State {
	var s State
	if b, err := atomicfile.ReadFile(statePath()); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

// WriteState saves the state.
func WriteState(s State) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(statePath(), b, 0o644)
}

// Disabled reports whether LIMITLY_NO_UPDATE_CHECK switches the background checks off.
func Disabled() bool {
	v := os.Getenv("LIMITLY_NO_UPDATE_CHECK")
	return v != "" && v != "0"
}
