// Package history records every usage reading so the History tab and the forecasts have
// something to look back on. It stores only percentages, reset times, provider and meter
// ids and the time of the reading: nothing about what anyone typed or asked.
//
// Files: samples-YYYY-MM.jsonl (UTC month), one JSON object per line, appended with a
// single write. Months older than two months are compressed to .jsonl.gz.
package history

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/MarkDev82/limitly/internal/config"
	"github.com/MarkDev82/limitly/internal/usage"
)

// Heartbeat is the longest the store goes without writing a reading of a meter: one sample
// every 15 minutes even when nothing changed, so a flat line means "looked, no change"
// and a gap means "nobody was looking".
const Heartbeat = 15 * time.Minute

// dedupeWindow: two readings of one meter this close with the same value are one reading
// (two panels that measured at the same moment).
const dedupeWindow = 20 * time.Second

// seedBytes is how much of the end of a month file is read to learn the last reading of
// every meter after a restart.
const seedBytes = 64 << 10

// Sample is one reading of one meter.
type Sample struct {
	T        time.Time
	Provider string
	Meter    string
	Pct      float64
	ResetsAt time.Time // zero = unknown
}

// Key names one meter of one provider.
type Key struct{ Provider, Meter string }

type line struct {
	T int64   `json:"t"`
	P string  `json:"p"`
	M string  `json:"m"`
	U float64 `json:"u"`
	R int64   `json:"r,omitempty"`
}

// openFile is os.Open; tests replace it to simulate a file vanishing mid-read.
var openFile = os.Open

// Store reads and writes the history files of one data directory.
type Store struct {
	root string // DataDir
	dir  string // root/history

	mu     sync.Mutex
	last   map[Key]Sample
	seeded bool
}

// Open returns the store of the user's data directory.
func Open() *Store { return OpenAt(config.DataDir()) }

// OpenAt returns a store rooted at dir (the folder that holds history/ and tokens/).
func OpenAt(root string) *Store {
	return &Store{root: root, dir: filepath.Join(root, "history"), last: map[Key]Sample{}}
}

// Dir is the folder the sample files are in.
func (s *Store) Dir() string { return s.dir }

func monthFile(t time.Time) string {
	t = t.UTC()
	return "samples-" + t.Format("2006-01") + ".jsonl"
}

func roundPct(v float64) float64 { return math.Round(v*10) / 10 }

func toSample(provider string, m usage.Meter, fetched time.Time) Sample {
	smp := Sample{T: fetched, Provider: provider, Meter: m.ID, Pct: roundPct(math.Min(100, math.Max(0, m.UsedPct)))}
	if m.ResetsAt != nil && !m.ResetsAt.IsZero() {
		smp.ResetsAt = *m.ResetsAt
	}
	return smp
}

// resetChanged reports whether the announced reset time really moved. A reset derived from
// "resets in 29 days" (Copilot) drifts with every reading: it moves exactly as much as the
// clock, so it does not count.
func resetChanged(prev, cur Sample) bool {
	switch {
	case prev.ResetsAt.IsZero() && cur.ResetsAt.IsZero():
		return false
	case prev.ResetsAt.IsZero() || cur.ResetsAt.IsZero():
		return true
	}
	dR := cur.ResetsAt.Sub(prev.ResetsAt)
	dT := cur.T.Sub(prev.T)
	return abs(dR) > time.Minute && abs(dR-dT) > time.Minute
}

func abs(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func shouldWrite(prev Sample, have bool, cur Sample) bool {
	if !have {
		return true
	}
	return math.Abs(cur.Pct-prev.Pct) >= 0.05 || resetChanged(prev, cur) || cur.T.Sub(prev.T) >= Heartbeat
}

// Record stores the meters of a fresh snapshot that changed (or are due a heartbeat) and
// returns how many samples were written. Snapshots that are not a live, healthy reading
// (an error, a cached copy shown with a warning, a window that already ended) record nothing.
func (s *Store) Record(snap usage.Snapshot) (int, error) {
	if snap.Status != usage.StatusOK || snap.Warning != "" || snap.FetchedAt.IsZero() || snap.Provider == "" {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seed(snap.FetchedAt)

	byFile := map[string]*bytes.Buffer{}
	var order []string
	var written []Sample
	for _, m := range snap.Meters {
		if m.ID == "" || math.IsNaN(m.UsedPct) {
			continue
		}
		if m.ResetsAt != nil && !m.ResetsAt.IsZero() && !m.ResetsAt.After(snap.FetchedAt) {
			continue // the window already ended: the percentage belongs to the one before
		}
		cur := toSample(snap.Provider, m, snap.FetchedAt)
		k := Key{cur.Provider, cur.Meter}
		prev, have := s.last[k]
		if !shouldWrite(prev, have, cur) {
			continue
		}
		name := monthFile(cur.T)
		buf := byFile[name]
		if buf == nil {
			buf = &bytes.Buffer{}
			byFile[name] = buf
			order = append(order, name)
		}
		buf.Write(encode(cur))
		written = append(written, cur)
	}
	if len(written) == 0 {
		return 0, nil
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return 0, err
	}
	var firstErr error
	n := 0
	for _, name := range order {
		if err := s.append(filepath.Join(s.dir, name), byFile[name].Bytes()); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, w := range written {
			if monthFile(w.T) == name {
				s.last[Key{w.Provider, w.Meter}] = w
				n++
			}
		}
	}
	return n, firstErr
}

func encode(smp Sample) []byte {
	l := line{T: smp.T.Unix(), P: smp.Provider, M: smp.Meter, U: smp.Pct}
	if !smp.ResetsAt.IsZero() {
		l.R = smp.ResetsAt.Unix()
	}
	b, _ := json.Marshal(l)
	return append(b, '\n')
}

// append writes data with one Write call in append mode. If a crash left the file ending in
// half a line, a newline goes first so the new sample does not glue onto the fragment.
func (s *Store) append(path string, data []byte) error {
	if fi, err := os.Stat(path); err == nil && fi.Size() > 0 {
		if f, err := openFile(path); err == nil {
			var last [1]byte
			if _, err := f.ReadAt(last[:], fi.Size()-1); err == nil && last[0] != '\n' {
				data = append([]byte{'\n'}, data...)
			}
			f.Close()
		}
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// seed learns the last reading of every meter from the end of this and the previous month's
// file, once per process, so a restart does not write a duplicate straight away.
func (s *Store) seed(at time.Time) {
	if s.seeded {
		return
	}
	s.seeded = true
	for _, t := range []time.Time{at.AddDate(0, -1, 0), at} {
		f, err := openFile(filepath.Join(s.dir, monthFile(t)))
		if err != nil {
			continue
		}
		fi, err := f.Stat()
		if err == nil {
			off := max(0, fi.Size()-seedBytes)
			buf := make([]byte, fi.Size()-off)
			n, _ := f.ReadAt(buf, off)
			buf = buf[:n]
			if off > 0 {
				if i := bytes.IndexByte(buf, '\n'); i >= 0 {
					buf = buf[i+1:]
				}
			}
			eachLine(bytes.NewReader(buf), func(b []byte) {
				if smp, ok := decode(b); ok {
					k := Key{smp.Provider, smp.Meter}
					if p, have := s.last[k]; !have || !smp.T.Before(p.T) {
						s.last[k] = smp
					}
				}
			})
		}
		f.Close()
	}
}

func decode(b []byte) (Sample, bool) {
	var l struct {
		T *int64   `json:"t"`
		P *string  `json:"p"`
		M *string  `json:"m"`
		U *float64 `json:"u"`
		R int64    `json:"r"`
	}
	if json.Unmarshal(b, &l) != nil || l.T == nil || l.P == nil || l.M == nil || l.U == nil {
		return Sample{}, false
	}
	if math.IsNaN(*l.U) || math.IsInf(*l.U, 0) {
		return Sample{}, false
	}
	smp := Sample{T: time.Unix(*l.T, 0).UTC(), Provider: *l.P, Meter: *l.M, Pct: *l.U}
	if l.R > 0 {
		smp.ResetsAt = time.Unix(l.R, 0).UTC()
	}
	return smp, true
}

// eachLine calls fn for every line, skipping ones longer than 64 KiB (never a real sample).
func eachLine(r io.Reader, fn func([]byte)) {
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		b, err := br.ReadSlice('\n')
		switch {
		case err == nil:
			fn(bytes.TrimRight(b, "\r\n"))
		case errors.Is(err, bufio.ErrBufferFull):
			for errors.Is(err, bufio.ErrBufferFull) {
				_, err = br.ReadSlice('\n')
			}
			if err != nil {
				return
			}
		default:
			if len(b) > 0 { // a final line with no newline: possibly cut short, only trusted if it parses
				fn(bytes.TrimRight(b, "\r\n"))
			}
			return
		}
	}
}

// monthsBetween lists the first day of every UTC month that overlaps [from, to].
func monthsBetween(from, to time.Time) []time.Time {
	from, to = from.UTC(), to.UTC()
	var out []time.Time
	for m := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, time.UTC); !m.After(to); m = m.AddDate(0, 1, 0) {
		out = append(out, m)
	}
	return out
}

// readMonth feeds fn every valid sample of a month, from both the plain and compressed file.
func (s *Store) readMonth(month time.Time, fn func(Sample)) {
	base := filepath.Join(s.dir, monthFile(month))
	for _, p := range []string{base, base + ".gz"} {
		f, err := openFile(p)
		if err != nil {
			continue // missing is normal (never recorded, or compacted a moment ago)
		}
		var r io.Reader = f
		var gz *gzip.Reader
		if strings.HasSuffix(p, ".gz") {
			if gz, err = gzip.NewReader(f); err != nil {
				f.Close()
				continue
			}
			r = gz
		}
		eachLine(r, func(b []byte) {
			if smp, ok := decode(b); ok {
				fn(smp)
			}
		})
		f.Close()
	}
}

// Read returns the readings of one meter with from <= T <= to, oldest first. Readings of the
// same value less than 20 seconds apart (two panels at once, or the plain and compressed copy
// of one month) are returned once.
func (s *Store) Read(provider, meter string, from, to time.Time) ([]Sample, error) {
	var out []Sample
	for _, m := range monthsBetween(from.Add(-time.Hour), to) {
		s.readMonth(m, func(smp Sample) {
			if smp.Provider == provider && smp.Meter == meter && !smp.T.Before(from) && !smp.T.After(to) {
				out = append(out, smp)
			}
		})
	}
	return dedupe(out), nil
}

func dedupe(in []Sample) []Sample {
	sort.SliceStable(in, func(i, j int) bool { return in[i].T.Before(in[j].T) })
	out := in[:0]
	for _, smp := range in {
		if n := len(out); n > 0 && smp.Pct == out[n-1].Pct && smp.T.Sub(out[n-1].T) < dedupeWindow {
			continue
		}
		out = append(out, smp)
	}
	return out
}

// Meters lists the provider/meter pairs that have readings since the given time.
func (s *Store) Meters(since time.Time) ([]Key, error) {
	seen := map[Key]bool{}
	for _, m := range monthsBetween(since, time.Now().Add(48*time.Hour)) {
		s.readMonth(m, func(smp Sample) {
			if !smp.T.Before(since) {
				seen[Key{smp.Provider, smp.Meter}] = true
			}
		})
	}
	out := make([]Key, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		return out[i].Meter < out[j].Meter
	})
	return out, nil
}

// Stats summarises what is on disk (for `limitly doctor`).
type Stats struct {
	Files, Samples, Meters int
	Bytes                  int64
	First, Last            time.Time
}

// Stats reads every file once.
func (s *Store) Stats() (Stats, error) {
	var st Stats
	ents, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return st, nil
		}
		return st, err
	}
	keys := map[Key]bool{}
	months := map[string]time.Time{}
	for _, e := range ents {
		name := e.Name()
		mt, ok := parseMonthName(name)
		if !ok {
			continue
		}
		st.Files++
		if fi, err := e.Info(); err == nil {
			st.Bytes += fi.Size()
		}
		months[mt.Format("2006-01")] = mt
	}
	for _, mt := range months {
		s.readMonth(mt, func(smp Sample) {
			st.Samples++
			keys[Key{smp.Provider, smp.Meter}] = true
			if st.First.IsZero() || smp.T.Before(st.First) {
				st.First = smp.T
			}
			if smp.T.After(st.Last) {
				st.Last = smp.T
			}
		})
	}
	st.Meters = len(keys)
	return st, nil
}

// parseMonthName understands samples-YYYY-MM.jsonl and samples-YYYY-MM.jsonl.gz.
func parseMonthName(name string) (time.Time, bool) {
	rest, ok := strings.CutPrefix(name, "samples-")
	if !ok {
		return time.Time{}, false
	}
	rest = strings.TrimSuffix(rest, ".gz")
	rest, ok = strings.CutSuffix(rest, ".jsonl")
	if !ok || len(rest) != 7 {
		return time.Time{}, false
	}
	t, err := time.Parse("2006-01", rest)
	return t, err == nil
}

// Forget deletes everything recorded under the data directory (history, token statistics and
// their state). Settings live elsewhere and are untouched.
func (s *Store) Forget() error {
	if len(filepath.Clean(s.root)) < 8 {
		return errors.New("refusing to erase a data folder with a suspicious path")
	}
	s.mu.Lock()
	s.last, s.seeded = map[Key]Sample{}, false
	s.mu.Unlock()
	err := os.RemoveAll(s.root)
	if err == nil || os.IsNotExist(err) {
		return nil
	}
	return err
}

// First returns the time of the oldest reading of a provider (zero if there is none).
func (s *Store) First(provider string) time.Time {
	ents, err := os.ReadDir(s.dir)
	if err != nil {
		return time.Time{}
	}
	months := map[string]time.Time{}
	for _, e := range ents {
		if mt, ok := parseMonthName(e.Name()); ok {
			months[mt.Format("2006-01")] = mt
		}
	}
	var order []time.Time
	for _, mt := range months {
		order = append(order, mt)
	}
	sort.Slice(order, func(i, j int) bool { return order[i].Before(order[j]) })
	for _, mt := range order {
		var first time.Time
		s.readMonth(mt, func(smp Sample) {
			if smp.Provider == provider && (first.IsZero() || smp.T.Before(first)) {
				first = smp.T
			}
		})
		if !first.IsZero() {
			return first
		}
	}
	return time.Time{}
}
