// Package config loads and saves the user's limitly settings.
//
// Several panels can be open at once (one per terminal), so every change goes
// through Update, which re-reads the file, applies just that change and writes
// the result: one window never overwrites another window's settings with a
// stale copy of the whole file.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/MarkDev82/limitly/internal/atomicfile"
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

// ErrCorrupt is wrapped by Load when config.json exists but cannot be parsed.
// The unreadable file is kept next to it as config.json.bad.
var ErrCorrupt = errors.New("settings file was unreadable")

var errBadJSON = errors.New("invalid json")

// ProviderCfg are the per-provider switches.
type ProviderCfg struct {
	Enabled      bool     `json:"enabled"`
	ShowPlan     bool     `json:"showPlan"`
	ShowReset    bool     `json:"showReset"`
	HiddenMeters []string `json:"hiddenMeters,omitempty"`
}

// UnmarshalJSON starts from the defaults, so a hand-written entry such as
// {"enabled": false} does not silently switch the other options off.
func (p *ProviderCfg) UnmarshalJSON(b []byte) error {
	type plain ProviderCfg
	d := plain(DefaultProvider())
	if err := json.Unmarshal(b, &d); err != nil {
		return err
	}
	*p = ProviderCfg(d)
	return nil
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

// Home returns the root override directory (LIMITLY_HOME), used by tests
// and portable installs.
func Home() string { return os.Getenv("LIMITLY_HOME") }

// Dir is where config.json lives.
func Dir() string {
	if h := Home(); h != "" {
		return filepath.Join(h, "config")
	}
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		base = filepath.Join(os.TempDir(), "limitly-config")
	}
	return filepath.Join(base, "limitly")
}

// CacheDir is where snapshots and scratch files live.
func CacheDir() string {
	if h := Home(); h != "" {
		return filepath.Join(h, "cache")
	}
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		base = filepath.Join(os.TempDir(), "limitly-cache")
	}
	return filepath.Join(base, "limitly")
}

// Path is the full path of config.json.
func Path() string { return filepath.Join(Dir(), "config.json") }

// ModTime is when config.json last changed (zero if it does not exist).
func ModTime() time.Time {
	fi, err := os.Stat(Path())
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}

func readFile(path string) (*Config, error) {
	b, err := atomicfile.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c, err := readFileBytes(b)
	if err != nil {
		return nil, err
	}
	c.path = path
	return c, nil
}

func readFileBytes(b []byte) (*Config, error) {
	c := Default()
	// tolerate a UTF-8 byte-order mark (older Notepad adds one)
	if err := json.Unmarshal(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), c); err != nil {
		return nil, fmt.Errorf("%w: %v", errBadJSON, err)
	}
	c.normalise()
	return c, nil
}

// Check reports whether config.json can be read, without touching it (Load
// moves an unreadable file aside; diagnostics must not).
func Check() error {
	_, err := readFile(Path())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// backup keeps an unreadable settings file as config.json.bad instead of
// letting the next save overwrite it silently.
func backup(path string) {
	bad := path + ".bad"
	_ = os.Remove(bad)
	_ = os.Rename(path, bad)
}

// legacyPath is where the settings lived while the tool was called cleanusage.
func legacyPath() string {
	if h := Home(); h != "" {
		return filepath.Join(h, "legacy", "config.json")
	}
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		return ""
	}
	return filepath.Join(base, "cleanusage", "config.json")
}

// migrateLegacy brings the settings of the old name over once: only when there
// are no settings under the new name yet. The old file is left where it is.
func migrateLegacy() {
	if _, err := os.Stat(Path()); err == nil {
		return
	}
	old := legacyPath()
	if old == "" {
		return
	}
	b, err := os.ReadFile(old)
	if err != nil {
		return
	}
	if _, err := readFileBytes(b); err != nil {
		return // do not carry a broken file over
	}
	_ = atomicfile.Write(Path(), b, 0o644)
}

// Load reads config.json. A missing file yields defaults and no error. An
// unparseable one is kept as config.json.bad and yields defaults plus an error
// wrapping ErrCorrupt, so callers can tell the user.
func Load() (*Config, error) {
	migrateLegacy()
	path := Path()
	c, err := readFile(path)
	switch {
	case err == nil:
		return c, nil
	case errors.Is(err, os.ErrNotExist):
		d := Default()
		d.path = path
		return d, nil
	case errors.Is(err, errBadJSON):
		backup(path)
		d := Default()
		d.path = path
		return d, fmt.Errorf("%w; the bad copy was kept as %s", ErrCorrupt, filepath.Base(path)+".bad")
	default:
		d := Default()
		d.path = path
		return d, err
	}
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

func (c *Config) clone() *Config {
	d := *c
	d.Providers = make(map[string]ProviderCfg, len(c.Providers))
	for k, v := range c.Providers {
		v.HiddenMeters = slices.Clone(v.HiddenMeters)
		d.Providers[k] = v
	}
	return &d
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

// Update applies fn to the freshest settings on disk and saves the result, so
// changes made meanwhile by another window are kept. fn must assign explicit
// values (never flip the loaded one): the user chose a value from what they saw.
// c is replaced by the merged result even when the save fails, so the UI keeps
// showing what the user asked for; the error says the disk copy is behind.
func (c *Config) Update(fn func(*Config)) error {
	if c.path == "" {
		c.path = Path()
	}
	base, err := readFile(c.path)
	switch {
	case err == nil:
	case errors.Is(err, os.ErrNotExist):
		base = c.clone() // nothing on disk yet: this window's state is the truth
	case errors.Is(err, errBadJSON):
		backup(c.path)
		base = c.clone()
	default:
		// The file exists but cannot be read right now (another process holds
		// it, a permission hiccup). Never write this window's possibly stale
		// copy over it: that is the very overwrite Update exists to prevent.
		// Apply the change in memory only and report it, so the caller keeps
		// it pending and retries.
		fn(c)
		c.normalise()
		return fmt.Errorf("settings file busy, not saved yet: %w", err)
	}
	base.path = c.path
	fn(base)
	base.normalise()
	err = base.Save()
	*c = *base
	return err
}

// Reload re-reads config.json and adopts it when its content differs from c
// (a change made by another window). It compares content, not timestamps.
func (c *Config) Reload() (changed bool, err error) {
	fresh, err := readFile(c.path)
	if err != nil {
		return false, err
	}
	a, _ := json.Marshal(c)
	b, _ := json.Marshal(fresh)
	if bytes.Equal(a, b) {
		return false, nil
	}
	fresh.path = c.path
	*c = *fresh
	return true, nil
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

// SetMeterHidden shows or hides a meter (idempotent).
func (c *Config) SetMeterHidden(provider, meterID string, hidden bool) {
	p := c.Provider(provider)
	i := slices.Index(p.HiddenMeters, meterID)
	switch {
	case hidden && i < 0:
		p.HiddenMeters = append(slices.Clone(p.HiddenMeters), meterID)
	case !hidden && i >= 0:
		p.HiddenMeters = slices.Delete(slices.Clone(p.HiddenMeters), i, i+1)
	default:
		return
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
