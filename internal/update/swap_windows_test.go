//go:build windows

package update

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestSwapRollsBackAndReportsStuck(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "limitly.exe")
	cand := filepath.Join(dir, "limitly.update-1.exe")
	os.WriteFile(exe, []byte("OLD"), 0o755)
	os.WriteFile(cand, []byte("NEW"), 0o755)
	real := rename
	defer func() { rename = real }()

	// second rename fails, undo works: limitly.exe is still there
	calls := 0
	rename = func(a, b string) error {
		calls++
		if calls == 2 {
			return errors.New("boom")
		}
		return os.Rename(a, b)
	}
	if err := swap(exe, cand); err == nil {
		t.Fatal("want an error")
	}
	if b, _ := os.ReadFile(exe); string(b) != "OLD" {
		t.Fatalf("exe after rollback: %q", b)
	}

	// second rename AND the undo fail: both files are kept and the error says how to recover
	calls = 0
	rename = func(a, b string) error {
		calls++
		if calls >= 2 {
			return errors.New("boom")
		}
		return os.Rename(a, b)
	}
	err := swap(exe, cand)
	var stuck *ErrSwapStuck
	if !errors.As(err, &stuck) {
		t.Fatalf("want ErrSwapStuck, got %v", err)
	}
	if _, e := os.Stat(stuck.Old); e != nil {
		t.Error("the old file must be kept")
	}
	if _, e := os.Stat(cand); e != nil {
		t.Error("the new file must be kept")
	}
}

// A running .exe can be renamed but its .old cannot be deleted until it exits.
func TestSwapWhileRunning(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "limitly.exe")
	src, _ := os.Executable()
	b, _ := os.ReadFile(src)
	os.WriteFile(exe, b, 0o755)
	child := exec.Command(exe, "-test.run=TestNothingAtAll", "-test.timeout=60s")
	child.Env = append(os.Environ(), "LIMITLY_SLEEP_CHILD=1")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { child.Process.Kill(); child.Wait() })
	time.Sleep(300 * time.Millisecond)
	cand := filepath.Join(dir, "limitly.update-2.exe")
	os.WriteFile(cand, []byte("NEWCONTENT"), 0o755)
	if err := swap(exe, cand); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "NEWCONTENT" {
		t.Fatal("exe not replaced")
	}
	if os.Remove(exe+".old") == nil {
		t.Fatal("the running image's .old should not be deletable")
	}
	child.Process.Kill()
	child.Wait()
	Cleanup(exe)
	if _, err := os.Stat(exe + ".old"); err == nil {
		t.Fatal("Cleanup should remove .old once the process is gone")
	}
}
