// Command sitegen writes the files of the website (the site/ folder) from the app itself: the
// terminal frames are drawn by the real panel with made-up data, so what the site shows is what
// the code draws. The output is committed; Vercel only serves it.
//
//	go run ./scripts/sitegen            write site/
//	go run ./scripts/sitegen -check     fail if the files in site/ are out of date
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// buildSite returns every generated file, keyed by its path under the site folder.
func buildSite() (map[string][]byte, error) {
	return renderFrames()
}

// generatedDirs are folders whose whole content is generated: a file there that the generator
// no longer produces is stale and is removed (or reported by -check).
var generatedDirs = []string{"assets/frames"}

func main() {
	out := flag.String("out", "site", "the site folder")
	check := flag.Bool("check", false, "do not write: fail if the files are out of date")
	flag.Parse()

	files, err := buildSite()
	if err != nil {
		fmt.Fprintln(os.Stderr, "sitegen:", err)
		os.Exit(1)
	}
	stale := compareSite(files, *out)
	if *check {
		if len(stale) > 0 {
			fmt.Fprintln(os.Stderr, "sitegen: the site is out of date, run: go run ./scripts/sitegen\n  "+strings.Join(stale, "\n  "))
			os.Exit(1)
		}
		fmt.Println("sitegen: the site is up to date")
		return
	}
	for _, p := range stale {
		full := filepath.Join(*out, filepath.FromSlash(p))
		if b, ok := files[p]; ok {
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				fmt.Fprintln(os.Stderr, "sitegen:", err)
				os.Exit(1)
			}
			if err := os.WriteFile(full, b, 0o644); err != nil {
				fmt.Fprintln(os.Stderr, "sitegen:", err)
				os.Exit(1)
			}
			fmt.Println("wrote", filepath.ToSlash(full))
		} else if err := os.Remove(full); err == nil {
			fmt.Println("removed", filepath.ToSlash(full))
		}
	}
	if len(stale) == 0 {
		fmt.Println("sitegen: nothing to change")
	}
}

// compareSite lists the paths whose content on disk differs from the generated one (CRLF counts
// as LF, so a Windows checkout compares equal), and the files of generated folders that are no
// longer generated.
func compareSite(files map[string][]byte, dir string) []string {
	var stale []string
	for p, want := range files {
		got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
		if err != nil || !bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), want) {
			stale = append(stale, p)
		}
	}
	for _, g := range generatedDirs {
		filepath.WalkDir(filepath.Join(dir, filepath.FromSlash(g)), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			rel, e := filepath.Rel(dir, path)
			if e != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			if _, ok := files[rel]; !ok {
				stale = append(stale, rel)
			}
			return nil
		})
	}
	sort.Strings(stale)
	return stale
}
