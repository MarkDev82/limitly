package atomicfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteCreatesDirsOverwritesAndLeavesNoTemp(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a", "b", "f.json")
	if err := Write(p, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Write(p, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil || string(b) != "two" {
		t.Fatalf("content = %q err = %v", b, err)
	}
	entries, _ := os.ReadDir(filepath.Dir(p))
	if len(entries) != 1 {
		t.Fatalf("temp files left behind: %v", entries)
	}
}

func TestWriteFailsCleanlyWhenDirIsAFile(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Write(filepath.Join(blocker, "f.json"), []byte("x"), 0o644); err == nil {
		t.Fatal("expected an error")
	}
}
