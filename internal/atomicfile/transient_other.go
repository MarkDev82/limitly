//go:build !windows

package atomicfile

// transient: rename(2) over a file that is open elsewhere just works on unix.
func transient(error) bool { return false }
