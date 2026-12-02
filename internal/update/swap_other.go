//go:build !windows

package update

import "os"

// swap replaces exe atomically; the old inode stays alive for the running process.
func swap(exe, newPath string) error {
	if err := os.Chmod(newPath, 0o755); err != nil {
		return err
	}
	return rename(newPath, exe)
}
