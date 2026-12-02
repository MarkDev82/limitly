package scripts

import (
	"os"
	"path/filepath"
	"testing"
)

// Windows PowerShell 5.1 reads a BOM-less .ps1 as ANSI, so any non-ASCII byte is mangled.
func TestScriptsAreASCII(t *testing.T) {
	files, _ := filepath.Glob("*.ps1")
	if len(files) == 0 {
		t.Fatal("no scripts found")
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, c := range b {
			if c >= 0x80 {
				t.Errorf("%s: non-ASCII byte at offset %d", f, i)
				break
			}
		}
	}
}
