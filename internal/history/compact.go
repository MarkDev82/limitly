package history

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/MarkDev82/limitly/internal/atomicfile"
)

// Compact keeps the data folder small: months that ended more than two months ago are
// compressed, and months entirely older than keepDays (0 = keep forever) are deleted, in both
// the history and the token statistics. It is safe to run in several panels at once and to
// run again: the .gz is written first and the plain file removed only afterwards, so a
// failure at any point leaves the data readable (Read tolerates both copies).
func (s *Store) Compact(now time.Time, keepDays int) error {
	now = now.UTC()
	var cutoff time.Time
	if keepDays > 0 {
		cutoff = now.AddDate(0, 0, -keepDays)
	}
	var firstErr error
	note := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}

	ents, err := os.ReadDir(s.dir)
	if err != nil && !os.IsNotExist(err) {
		note(err)
	}
	for _, e := range ents {
		mt, ok := parseMonthName(e.Name())
		if !ok {
			continue
		}
		end := mt.AddDate(0, 1, 0)
		path := filepath.Join(s.dir, e.Name())
		switch {
		case !cutoff.IsZero() && end.Before(cutoff):
			note(removeIfExists(path))
		case !strings.HasSuffix(e.Name(), ".gz") && end.AddDate(0, 2, 0).Before(now):
			note(compressFile(path))
		}
	}

	// token statistics: <provider>-YYYY-MM.json
	if !cutoff.IsZero() {
		tents, _ := os.ReadDir(filepath.Join(s.root, "tokens"))
		for _, e := range tents {
			name := e.Name()
			if !strings.HasSuffix(name, ".json") || len(name) < len("-2006-01.json") {
				continue
			}
			mt, err := time.Parse("2006-01", strings.TrimSuffix(name, ".json")[len(name)-len(".json")-7:])
			if err != nil {
				continue
			}
			if mt.AddDate(0, 1, 0).Before(cutoff) {
				note(removeIfExists(filepath.Join(s.root, "tokens", name)))
			}
		}
	}
	return firstErr
}

func removeIfExists(p string) error {
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func compressFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // another panel got there first
		}
		return err
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := atomicfile.Write(path+".gz", buf.Bytes(), 0o644); err != nil {
		return err
	}
	// on Windows a reader may hold the plain file open: that is not an error, the next
	// Compact tries again and Read de-duplicates the two copies meanwhile
	_ = removeIfExists(path)
	return nil
}
