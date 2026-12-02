// Package atomicfile writes files so readers (including other limitly
// instances) never observe a half-written file.
package atomicfile

import (
	"os"
	"path/filepath"
	"time"
)

// Write creates dir if needed, writes data to a temp file in the same
// directory and renames it over path.
func Write(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	cleanup := func() { _ = os.Remove(name) }
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Chmod(name, perm); err != nil {
		cleanup()
		return err
	}
	if err := rename(name, path); err != nil {
		cleanup()
		return err
	}
	return nil
}

// retryFor bounds how long a rename keeps retrying; readRetryFor does the same
// for reads.
const (
	retryFor     = 2 * time.Second
	readRetryFor = time.Second
)

// ReadFile is os.ReadFile that rides out the brief "file in use" errors Windows
// reports while another process (another panel renaming a new copy into place,
// an antivirus scan) has the file open.
func ReadFile(path string) ([]byte, error) {
	deadline := time.Now().Add(readRetryFor)
	delay := 5 * time.Millisecond
	for {
		b, err := os.ReadFile(path)
		if err == nil || !transient(err) || time.Now().After(deadline) {
			return b, err
		}
		time.Sleep(delay)
		if delay < 100*time.Millisecond {
			delay *= 2
		}
	}
}

// rename moves from over to. On Windows the destination can be held open for a
// moment by another process (an antivirus scan, another limitly reading the
// file), which makes the rename fail with "Access is denied" or a sharing
// violation; those errors are retried with a short back-off.
func rename(from, to string) error {
	deadline := time.Now().Add(retryFor)
	delay := 5 * time.Millisecond
	for {
		err := os.Rename(from, to)
		if err == nil || !transient(err) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(delay)
		if delay < 100*time.Millisecond {
			delay *= 2
		}
	}
}

// Rename is os.Rename that rides out the brief sharing errors Windows reports while an
// antivirus or another process holds a file.
func Rename(from, to string) error { return rename(from, to) }
