package config

import (
	"os"
	"path/filepath"
)

// dataDirFor is DataDir for a given OS (split out so every platform is testable).
//
//	windows  %LOCALAPPDATA%\limitly\data
//	darwin   ~/Library/Application Support/limitly
//	others   $XDG_STATE_HOME/limitly or ~/.local/state/limitly
func dataDirFor(goos string) string {
	home, _ := os.UserHomeDir()
	switch goos {
	case "windows":
		base, err := os.UserCacheDir() // %LOCALAPPDATA%
		if err != nil || base == "" {
			base = filepath.Join(os.TempDir(), "limitly-data")
			return base
		}
		return filepath.Join(base, "limitly", "data")
	case "darwin":
		if home == "" {
			return filepath.Join(os.TempDir(), "limitly-data")
		}
		return filepath.Join(home, "Library", "Application Support", "limitly")
	}
	if x := os.Getenv("XDG_STATE_HOME"); x != "" && filepath.IsAbs(x) {
		return filepath.Join(x, "limitly")
	}
	if home == "" {
		return filepath.Join(os.TempDir(), "limitly-data")
	}
	return filepath.Join(home, ".local", "state", "limitly")
}
