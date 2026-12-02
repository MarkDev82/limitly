//go:build windows

package atomicfile

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Windows refuses to rename over a file another process has open. Write must
// ride that out instead of failing (this is what an antivirus scan, or another
// cleanusage reading the shared cache, looks like).
func TestWriteSurvivesTheTargetBeingBrieflyOpen(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	holder, err := os.Open(p) // Go opens without FILE_SHARE_DELETE, like most readers
	if err != nil {
		t.Fatal(err)
	}
	go func() { time.Sleep(200 * time.Millisecond); holder.Close() }()

	start := time.Now()
	if err := Write(p, []byte("new"), 0o644); err != nil {
		t.Fatalf("Write gave up while the file was only briefly open: %v", err)
	}
	if time.Since(start) < 150*time.Millisecond {
		t.Error("the rename should have had to wait for the reader to let go")
	}
	if b, _ := os.ReadFile(p); string(b) != "new" {
		t.Fatalf("content = %q", b)
	}
}

func TestWriteGivesUpEventuallyIfTheFileStaysOpen(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about two seconds")
	}
	p := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(p, []byte("old"), 0o644)
	holder, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	if err := Write(p, []byte("new"), 0o644); err == nil {
		t.Fatal("expected the write to fail after the retry window")
	}
	if b, _ := os.ReadFile(p); string(b) != "old" {
		t.Fatalf("the old content must survive a failed write, got %q", b)
	}
	entries, _ := os.ReadDir(filepath.Dir(p))
	if len(entries) != 1 {
		t.Fatalf("temp file left behind: %v", entries)
	}
}
