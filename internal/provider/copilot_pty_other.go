//go:build !windows

package provider

import (
	"context"
	"errors"
)

// ptySupported: driving the Copilot TUI needs a pseudo-terminal, implemented
// for Windows (ConPTY) only so far.
const ptySupported = false

func copilotUsageScreen(context.Context, string, string, string) (string, error) {
	return "", errors.New("pseudo-terminal not implemented on this platform")
}
