package tokens

import (
	"bytes"
	"context"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/MarkDev82/limitly/internal/atomicfile"
	"github.com/MarkDev82/limitly/internal/config"
)

// HourBucket is the token use of one UTC hour, by model.
type HourBucket struct {
	Hour   int64 // Unix seconds / 3600
	Models map[string]Counts
}

// Time is the start of the hour.
func (b HourBucket) Time() time.Time { return time.Unix(b.Hour*3600, 0).UTC() }

// Total adds up every model.
func (b HourBucket) Total() Counts {
	var t Counts
	for _, c := range b.Models {
		t = t.Add(c)
	}
	return t
}

// RefreshInfo says what a Refresh did (for the panel's toasts and `limitly doctor`).
type RefreshInfo struct {
	Scanned  []string // providers whose logs were read
	Reused   []string // providers another panel had just scanned: only the files were reloaded
	ReadOnly []string // providers whose data was written by a newer limitly: left alone
	Warnings []string
	Scans    map[string]ScanInfo
	Took     time.Duration
}

// Index keeps the hourly token buckets of every provider, in memory and on disk.
type Index struct {
	dir     string
	sources []Source
	now     func() time.Time
	minGap  time.Duration // a provider another panel scanned less than this ago is not scanned again

	mu      sync.Mutex
	keep    int // days of data kept; 0 = all
	data    map[string]hours
	loaded  map[string]bool
	replace map[string]bool
	warn    []string
}

// Open returns the index stored in the user's data folder.
func Open(sources ...Source) *Index { return OpenAt(config.DataDir(), sources...) }

// OpenAt returns an index whose files live in <root>/tokens.
func OpenAt(root string, sources ...Source) *Index {
	return &Index{dir: root + string(os.PathSeparator) + "tokens", sources: sources, now: time.Now, minGap: 2 * time.Minute,
		data: map[string]hours{}, loaded: map[string]bool{}, replace: map[string]bool{}}
}

// SetKeepDays limits how far back data is read and kept (0 = forever).
func (ix *Index) SetKeepDays(days int) {
	ix.mu.Lock()
	ix.keep = days
	ix.mu.Unlock()
}

// Rebuild makes the next Refresh read every log again for a provider and REPLACE the numbers
// of the hours those logs still cover (hours whose logs are gone keep what they had).
func (ix *Index) Rebuild(provider string) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	for _, s := range ix.sources {
		if s.ID() == provider {
			s.Reset()
		}
	}
	ix.replace[provider] = true
}

// load brings the files of a provider into memory (taking the larger value of every field).
func (ix *Index) load(provider string) {
	if ix.data[provider] == nil {
		ix.data[provider] = hours{}
	}
	for _, m := range ix.monthsOnDisk(provider) {
		h, err := ix.readMonth(provider, m)
		if err != nil {
			ix.warn = append(ix.warn, err.Error())
			continue
		}
		mergeMax(ix.data[provider], h)
	}
	ix.loaded[provider] = true
}

// Hours returns the buckets of a provider that overlap [from, to), oldest first.
func (ix *Index) Hours(provider string, from, to time.Time) []HourBucket {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if !ix.loaded[provider] {
		ix.load(provider)
	}
	var out []HourBucket
	for h, models := range ix.data[provider] {
		start := h * 3600
		if start+3600 <= from.Unix() || start >= to.Unix() {
			continue
		}
		cp := make(map[string]Counts, len(models))
		for k, v := range models {
			cp[k] = v
		}
		out = append(out, HourBucket{Hour: h, Models: cp})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Hour < out[j].Hour })
	return out
}

// Info returns what is saved about a provider's last pass.
func (ix *Index) Info(provider string) (version int, first, passAt time.Time) {
	st := ix.readState()[provider]
	return st.Algo, st.First, st.PassAt
}

// Refresh scans the logs of every provider want accepts and merges the result into the index.
func (ix *Index) Refresh(ctx context.Context, want func(provider string) bool) (RefreshInfo, error) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	start := ix.now().UTC()
	info := RefreshInfo{Scans: map[string]ScanInfo{}}
	defer func() { info.Took = time.Since(start) }()
	if err := os.MkdirAll(ix.dir, 0o755); err != nil {
		return info, err
	}
	for _, src := range ix.sources {
		p := src.ID()
		if want != nil && !want(p) {
			continue
		}
		if isCancelled(ctx) {
			return info, ctx.Err()
		}
		saved := ix.readState()[p]
		switch {
		case saved.Algo > algo:
			ix.load(p)
			info.ReadOnly = append(info.ReadOnly, p)
			continue
		case saved.Algo == algo && !ix.replace[p] && !saved.PassAt.IsZero() && start.Sub(saved.PassAt) < ix.minGap && start.After(saved.PassAt.Add(-ix.minGap)):
			ix.load(p)
			info.Reused = append(info.Reused, p)
			continue
		}
		if err := ix.pass(ctx, src, saved, start, &info); err != nil {
			if isCancelled(ctx) {
				return info, ctx.Err()
			}
			info.Warnings = append(info.Warnings, p+": "+err.Error())
		}
	}
	info.Warnings = append(info.Warnings, ix.warn...)
	ix.warn = nil
	return info, nil
}

// pass scans one provider and saves the result.
func (ix *Index) pass(ctx context.Context, src Source, saved provState, start time.Time, info *RefreshInfo) error {
	p := src.ID()
	replace := ix.replace[p] || (saved.Algo != 0 && saved.Algo < algo)
	ix.load(p) // what is on disk now, including what another panel just wrote

	var since time.Time
	if !replace && !saved.ScannedThrough.IsZero() {
		since = floorHour(saved.ScannedThrough).Add(-24 * time.Hour)
	}
	if ix.keep > 0 {
		if lim := floorHour(start).AddDate(0, 0, -ix.keep); since.Before(lim) {
			since = lim
		}
	}
	events, sinfo, err := src.Scan(ctx, since)
	info.Scans[p] = sinfo
	if err != nil {
		return err
	}
	if sinfo.Found {
		info.Scanned = append(info.Scanned, p)
	}

	buckets := hours{}
	var oldest time.Time
	for _, e := range events {
		h := hourOf(e.Time)
		if buckets[h] == nil {
			buckets[h] = map[string]Counts{}
		}
		buckets[h][e.Model] = buckets[h][e.Model].Add(e.C)
		if oldest.IsZero() || e.Time.Before(oldest) {
			oldest = e.Time
		}
	}

	first := saved.First
	touched := map[string]bool{}
	if replace {
		cut := int64(1<<62 - 1)
		if !oldest.IsZero() {
			cut = hourOf(oldest)
			first = floorHour(oldest)
		}
		for h := range ix.data[p] {
			if h >= cut {
				touched[monthOf(h)] = true
				delete(ix.data[p], h)
			}
		}
	} else if first.IsZero() && !oldest.IsZero() {
		first = floorHour(oldest)
	}
	for h, models := range buckets {
		touched[monthOf(h)] = true
		if replace {
			ix.data[p][h] = models
		} else {
			if ix.data[p][h] == nil {
				ix.data[p][h] = map[string]Counts{}
			}
			for m, c := range models {
				ix.data[p][h][m] = maxCounts(ix.data[p][h][m], c)
			}
		}
	}

	// month files first, then the state: if we die in between, the next pass repeats what
	// was not confirmed
	replaceFrom := int64(1<<62 - 1)
	if replace && !oldest.IsZero() {
		replaceFrom = hourOf(oldest)
	}
	for month := range touched {
		if err := ix.saveMonth(p, month, replace, replaceFrom); err != nil {
			return err
		}
	}
	all := ix.readState()
	all[p] = provState{Algo: algo, ScannedThrough: start.Add(-time.Hour), PassAt: start, First: first}
	if err := ix.writeState(all); err != nil {
		return err
	}
	delete(ix.replace, p)
	return nil
}

// saveMonth writes one month of one provider, merging with whatever is on disk right now.
func (ix *Index) saveMonth(provider, month string, replace bool, replaceFrom int64) error {
	disk, err := ix.readMonth(provider, month)
	if err != nil {
		disk = hours{} // a damaged file is overwritten by what we know
	}
	for h, models := range disk {
		if replace && h >= replaceFrom {
			continue // these hours were just recounted: the old values are the ones to drop
		}
		if ix.data[provider][h] == nil {
			ix.data[provider][h] = map[string]Counts{}
		}
		for m, c := range models {
			ix.data[provider][h][m] = maxCounts(ix.data[provider][h][m], c)
		}
	}
	out := encodeMonth(provider, month, ix.data[provider])
	old, rerr := os.ReadFile(ix.monthPath(provider, month))
	if rerr == nil && bytes.Equal(old, out) {
		return nil
	}
	return atomicfile.Write(ix.monthPath(provider, month), out, 0o644)
}
