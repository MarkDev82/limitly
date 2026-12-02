//go:build windows

package update

import (
	"fmt"
	"os"
	"time"
)

// swap puts newPath in place of exe. A running .exe CAN be renamed on Windows, so the old
// file is moved aside (it is deleted at the next start: it cannot be while it runs).
func swap(exe, newPath string) error {
	old := exe + ".old"
	if _, err := os.Stat(old); err == nil && os.Remove(old) != nil {
		old = fmt.Sprintf("%s.old-%d", exe, time.Now().UnixNano()) // an earlier .old is still locked by another panel
	}
	if err := rename(exe, old); err != nil {
		return err
	}
	if err := rename(newPath, exe); err != nil {
		if uerr := rename(old, exe); uerr != nil { // undo failed too: limitly.exe is missing
			return &ErrSwapStuck{Old: old, New: newPath, Exe: exe, Cause: err}
		}
		return err
	}
	return nil
}
