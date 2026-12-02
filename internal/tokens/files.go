package tokens

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/MarkDev82/limitly/internal/fsx"
)

// recent is how much older than `since` a file may be and still be looked at: a file last
// written before that cannot hold an event from the window we are scanning.
const recent = 2 * time.Hour

// fileState is what a source remembers about one log between scans.
type fileState struct {
	size int64
	mod  time.Time
	off  int64
	seen bool
	x    any // source-specific per-file state
}

// listFiles returns every regular file under root (to depth levels) accepted by keep.
func listFiles(root string, depth int, keep func(rel string, d fs.DirEntry) bool) ([]string, bool) {
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		return nil, false
	}
	var out []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() {
			if rel != "." && strings.Count(rel, string(filepath.Separator))+1 > depth {
				return filepath.SkipDir
			}
			return nil
		}
		if keep(rel, d) {
			out = append(out, p)
		}
		return nil
	})
	return out, true
}

// tail reads the new complete lines of every file in paths.
//
//	states   what is remembered, updated in place; files that vanished are forgotten
//	fresh    makes the per-file state of a file seen for the first time (or reread from 0)
//	line     is called for each new complete line
func tail(ctx context.Context, paths []string, since time.Time, states map[string]*fileState,
	info *ScanInfo, fresh func() any, line func(path string, st *fileState, b []byte)) {
	for _, st := range states {
		st.seen = false
	}
	for _, p := range paths {
		if isCancelled(ctx) {
			return
		}
		fi, err := os.Stat(p)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		if !since.IsZero() && fi.ModTime().Before(since.Add(-recent)) {
			continue
		}
		info.Files++
		st := states[p]
		if st == nil || fi.Size() < st.off { // new, or rewritten shorter: start over
			st = &fileState{}
			if fresh != nil {
				st.x = fresh()
			}
			states[p] = st
		}
		st.seen = true
		if fi.Size() == st.size && fi.ModTime().Equal(st.mod) {
			continue
		}
		f, err := fsx.Open(p)
		if err != nil {
			info.Errors = append(info.Errors, baseName(p)+": "+shortErr(err))
			continue
		}
		next, skipped, err := fsx.ReadLines(f, st.off, maxLine, func(b []byte) {
			info.Lines++
			line(p, st, b)
		})
		f.Close()
		info.Skipped += skipped
		if err != nil {
			info.Errors = append(info.Errors, baseName(p)+": "+shortErr(err))
		}
		st.off, st.size, st.mod = next, fi.Size(), fi.ModTime()
	}
	for p, st := range states {
		if !st.seen {
			delete(states, p)
		}
	}
}

// readSmall reads a whole small file (limit bytes at most).
func readSmall(p string, limit int64) ([]byte, error) {
	f, err := fsx.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

// shortErr keeps an error to its cause, without the path (which can name a project).
func shortErr(err error) string {
	if pe, ok := err.(*os.PathError); ok {
		err = pe.Err
	}
	s := strings.Join(strings.Fields(err.Error()), " ")
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}

func statRegular(p string) (os.FileInfo, error) {
	fi, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, os.ErrInvalid
	}
	return fi, nil
}
