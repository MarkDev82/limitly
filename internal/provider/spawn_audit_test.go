package provider

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAllChildProcessesGoThroughInternalProc(t *testing.T) {
	forbidden := []string{
		"exec.Command(",
		"exec.CommandContext(",
		"os.StartProcess(",
		"github.com/UserExistsError/conpty",
	}
	for _, root := range []string{"../../cmd", "../../internal"} {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			norm := filepath.ToSlash(p)
			if strings.Contains(norm, "/internal/proc/") {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			src := string(b)
			for _, pat := range forbidden {
				if strings.Contains(src, pat) {
					t.Errorf("%s contains %q: all child processes must go through internal/proc so they run without a window", norm, pat)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
