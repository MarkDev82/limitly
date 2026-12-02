//go:build windows

package atomicfile

import (
	"errors"

	"golang.org/x/sys/windows"
)

// transient reports whether a rename failed only because another process
// currently has the file open.
func transient(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
		errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
		errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}
