// Package config loads and saves the user's cleanusage settings.
package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/MarkDev82/clean_usage/internal/atomicfile"
)

const (
	DisplayUsed      = "used"
	DisplayRemaining = "remaining"

	TimeRelative = "relative"
	TimeAbsolute = "absolute"
	TimeBoth     = "both"
)

// RefreshChoices are the selectable auto-refresh intervals in seconds
// (0 = manual only).
var RefreshChoices = []int{60, 120, 180, 300, 600, 900, 0}

// ProviderCfg are the per-provider switches.
type ProviderCfg struct {
	Enabled      bool     `json:"enabled"`
	ShowPlan     bool     `json:"showPlan"`
	ShowReset    bool     `json:"showReset"`
	HiddenMeters []string `json:"hiddenMeters,omitempty"`
}

// Config is the whole settings document.
type Config struct {
	Version     int                    `json:"version"`
	RefreshSecs int                    `json:"refreshSeconds"`
	Display     string                 `json:"display"`
	TimeFormat  string                 `json:"timeFormat"`
	ShowUpdated bool                   `json:"showUpdated"`
	ShowMissing bool                   `json:"showMissing"`
	Providers   map[string]ProviderCfg `json:"providers"`

	path string
}

// DefaultProvider is what a provider gets before the user touches anything.
func DefaultProvider() ProviderCfg {
	return ProviderCfg{Enabled: true, ShowPlan: true, ShowReset: true}
}

// Default returns a fresh configuration.
func Default() *Config {
	return &Config{
		Version:     1,
		RefreshSecs: 180,
		Display:     DisplayUsed,
		TimeFormat:  TimeRelative,
		ShowUpdated: true,
		ShowMissing: false,
		Providers:   map[string]ProviderCfg{},
	}
}

// Home returns the root override directory (CLEANUSAGE_HOME), used by tests
// and portable installs.
func Home() string { return os.Getenv("CLEANUSAGE_HOME") }

// Dir is where config.json lives.
func Dir() string {
	if h := Home(); h != "" {
		return filepath.Join(h, "config")
	}
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		base = filepath.Join(os.TempDir(), "cleanusage-config")
	}
	return filepath.Join(base, "cleanusage")
}

// CacheDir is where snapshots and scratch files live.
func CacheDir() string {
	if h := Home(); h != "" {
		return filepath.Join(h, "cache")
	}
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		base = filepath.Join(os.TempDir(), "cleanusage-cache")
	}
	return filepath.Join(base, "cleanusage")
}

// Path is the full path of config.json.
func Path() string { return filepath.Join(Dir(), "config.json") }

// Load reads config.json. A missing file yields defaults and no error; an
// unreadable/corrupt one yields defaults plus the error so callers can warn.
func Load() (*Config, error) {
	c := Default()
	c.path = Path()
	b, err := os.ReadFile(c.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return c, nil
		}
		return c, err
	}
	if err := json.Unmarshal(b, c); err != nil {
		d := Default()
		d.path = c.path
		return d, err
	}
	c.normalise()
	return c, nil
}

func (c *Config) normalise() {
	if c.Providers == nil {
		c.Providers = map[string]ProviderCfg{}
	}
	if c.Display != DisplayUsed && c.Display != DisplayRemaining {
		c.Display = DisplayUsed
	}
	switch c.TimeFormat {
	case TimeRelative, TimeAbsolute, TimeBoth:
	default:
		c.TimeFormat = TimeRelative
	}
	if !slices.Contains(RefreshChoices, c.RefreshSecs) {
		c.RefreshSecs = 180
	}
}

// Save writes the config atomically.
func (c *Config) Save() error {
	if c.path == "" {
		c.path = Path()
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(c.path, append(b, '\n'), 0o644)
}

// Provider returns the settings of one provider, with defaults applied.
func (c *Config) Provider(id string) ProviderCfg {
	if p, ok := c.Providers[id]; ok {
		return p
	}
	return DefaultProvider()
}

// SetProvider stores the settings of one provider.
func (c *Config) SetProvider(id string, p ProviderCfg) {
	if c.Providers == nil {
		c.Providers = map[string]ProviderCfg{}
	}
	c.Providers[id] = p
}

// MeterHidden reports whether the user hid a given meter.
func (c *Config) MeterHidden(provider, meterID string) bool {
	return slices.Contains(c.Provider(provider).HiddenMeters, meterID)
}

// ToggleMeter flips the visibility of a meter.
func (c *Config) ToggleMeter(provider, meterID string) {
	p := c.Provider(provider)
	if i := slices.Index(p.HiddenMeters, meterID); i >= 0 {
		p.HiddenMeters = slices.Delete(slices.Clone(p.HiddenMeters), i, i+1)
	} else {
		p.HiddenMeters = append(slices.Clone(p.HiddenMeters), meterID)
	}
	c.SetProvider(provider, p)
}

// Interval returns the refresh interval in seconds; 0 means manual.
func (c *Config) Interval() int { return c.RefreshSecs }

// Reset restores every setting to its default.
func (c *Config) Reset() {
	d := Default()
	p := c.path
	*c = *d
	c.path = p
}
