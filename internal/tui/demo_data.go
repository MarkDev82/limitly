package tui

import (
	"math"
	"sort"
	"time"

	"github.com/MarkDev82/limitly/internal/history"
	"github.com/MarkDev82/limitly/internal/tokens"
	"github.com/MarkDev82/limitly/internal/usage"
)

// demoStore is made-up recorded data: readings of every demo meter and hourly token buckets
// for ninety days. It stands in for the history store and the token index, so screenshots and
// `limitly render --demo` never touch (or show) anything real.
type demoStore struct {
	samples map[string]map[string][]history.Sample
	hours   map[string][]tokens.HourBucket
}

// prng is a tiny deterministic generator: the same demo every time.
type prng uint64

func (r *prng) next() float64 {
	*r ^= *r << 13
	*r ^= *r >> 7
	*r ^= *r << 17
	return float64(*r>>11) / float64(1<<53)
}

// hash01 maps a few integers to a stable number in [0, 1).
func hash01(a, b, c int) float64 {
	r := prng(uint64(a)*0x9E3779B97F4A7C15 ^ uint64(b+7)*0xC2B2AE3D27D4EB4F ^ uint64(c+13)*0x165667B19E3779F9 | 1)
	for i := 0; i < 3; i++ {
		r.next()
	}
	return r.next()
}

func (d *demoStore) Read(provider, meter string, from, to time.Time) ([]history.Sample, error) {
	var out []history.Sample
	for _, s := range d.samples[provider][meter] {
		if !s.T.Before(from) && !s.T.After(to) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (d *demoStore) First(provider string) time.Time {
	var first time.Time // the earliest over all meters: the answer must not depend on the map order
	for _, ms := range d.samples[provider] {
		if len(ms) > 0 && (first.IsZero() || ms[0].T.Before(first)) {
			first = ms[0].T
		}
	}
	return first
}

func (d *demoStore) Hours(provider string, from, to time.Time) []tokens.HourBucket {
	var out []tokens.HourBucket
	for _, b := range d.hours[provider] {
		if b.Time().Add(time.Hour).After(from) && b.Time().Before(to) {
			out = append(out, b)
		}
	}
	return out
}

const demoDays = 90

// buildDemoStore invents the last ninety days around the snapshots of the demo model, so the
// newest reading of every meter is exactly what the Usage tab shows.
func buildDemoStore(m *model, now time.Time) *demoStore {
	d := &demoStore{samples: map[string]map[string][]history.Sample{}, hours: map[string][]tokens.HourBucket{}}
	loc := m.location()
	seedN := 0
	for _, det := range m.dets {
		id := det.Provider.ID()
		snap := m.snaps[id]
		for _, mt := range snap.Meters {
			seedN++
			if d.samples[id] == nil {
				d.samples[id] = map[string][]history.Sample{}
			}
			d.samples[id][mt.ID] = demoMeterSeries(id, mt, snap.FetchedAt, now, loc, seedN)
		}
		d.hours[id] = demoHours(id, now, loc)
	}
	return d
}

func demoMeterSeries(id string, mt usage.Meter, fetched, now time.Time, loc *time.Location, seed int) []history.Sample {
	win := time.Duration(mt.WindowMins) * time.Minute
	if win <= 0 {
		win = 30 * 24 * time.Hour
	}
	reset := now.Add(win / 2)
	if mt.ResetsAt != nil {
		reset = *mt.ResetsAt
	}
	short := win <= 24*time.Hour
	start0 := reset.Add(-win) // start of the current window
	var out []history.Sample
	step := 15 * time.Minute
	for t := now.Add(-demoDays * 24 * time.Hour).Truncate(step); t.Before(fetched); t = t.Add(step) {
		k := int(math.Floor(float64(t.Sub(start0)) / float64(win)))
		startK := start0.Add(time.Duration(k) * win)
		frac := float64(t.Sub(startK)) / float64(win)
		lt := t.In(loc)
		day := lt.YearDay() + lt.Year()*400
		closedAtNight := lt.Hour() >= 2 && lt.Hour() < 8 && hash01(seed, day, 1) < 0.5
		hole := hash01(seed, day, 2) < 0.12 && lt.Hour() >= 11 && lt.Hour() < 14 // an afternoon with limitly closed
		if closedAtNight || hole {
			continue
		}
		var pct float64
		switch {
		case k == 0:
			// the live window: end exactly at what the Usage tab shows
			nowFrac := float64(fetched.Sub(start0)) / float64(win)
			if nowFrac <= 0 {
				nowFrac = 0.001
			}
			if short {
				pct = mt.UsedPct * math.Min(1, frac/0.6) / math.Min(1, nowFrac/0.6)
			} else {
				pct = mt.UsedPct * math.Pow(frac/nowFrac, 0.9)
			}
		default:
			peak := 30 + 70*hash01(seed, k, 3)
			if short {
				if hash01(seed, k, 4) < 0.35 || lt.Weekday() == time.Sunday {
					peak = 0 // a window with no work in it
				}
				if lt.Hour() < 8 || lt.Hour() > 23 {
					peak *= 0.2
				}
				pct = peak * math.Min(1, frac/0.6)
			} else {
				pct = peak * math.Pow(frac, 0.9)
			}
		}
		pct = math.Round(math.Min(100, math.Max(0, pct)))
		out = append(out, history.Sample{T: t, Provider: id, Meter: mt.ID, Pct: pct, ResetsAt: startK.Add(win)})
	}
	last := mt.UsedPct
	out = append(out, history.Sample{T: fetched, Provider: id, Meter: mt.ID, Pct: last, ResetsAt: reset})
	sort.SliceStable(out, func(i, j int) bool { return out[i].T.Before(out[j].T) })
	return out
}

func demoHours(id string, now time.Time, loc *time.Location) []tokens.HourBucket {
	scale := map[string]float64{"claude": 1, "codex": 0.55, "agy": 0.35, "grok": 0.03, "copilot": 0.02}[id]
	models := map[string][]struct {
		name  string
		share float64
	}{
		"claude":  {{"claude-opus-5", 0.71}, {"claude-sonnet-5-5", 0.25}, {"claude-haiku-5-5", 0.04}},
		"codex":   {{"gpt-6-luna", 1}},
		"agy":     {{"gemini-4-carbon-high", 1}},
		"grok":    {{"grok-5", 1}},
		"copilot": {{"gpt-6-luna", 1}},
	}[id]
	seed := int(id[0]) * 31
	cur := now.Unix() / 3600
	var out []tokens.HourBucket
	for h := cur - demoDays*24; h <= cur; h++ {
		t := time.Unix(h*3600, 0).In(loc)
		hr, wd := t.Hour(), t.Weekday()
		w := 0.0
		switch {
		case wd == time.Saturday || wd == time.Sunday:
			if hr >= 11 && hr <= 17 {
				w = 0.25
			}
		case hr >= 9 && hr <= 19:
			w = 1
			if hr >= 14 && hr <= 16 {
				w = 1.7
			}
		case hr >= 20 && hr <= 22:
			w = 0.3
		}
		w *= 0.3 + 1.4*hash01(seed, int(h), 5)
		if cur-h > 36 && hash01(seed, int(h/24), 6) < 0.12 {
			w = 0 // a day off (never in the last day and a half, so today always has something to show)
		}
		if w == 0 {
			continue
		}
		newTok := scale * w * 160_000
		b := tokens.HourBucket{Hour: h, Models: map[string]tokens.Counts{}}
		for _, md := range models {
			n := newTok * md.share
			b.Models[md.name] = tokens.Counts{In: int64(n * 0.15), Out: int64(n * 0.6), CW: int64(n * 0.25), CR: int64(n * 6), N: int32(1 + n/20000)}
		}
		out = append(out, b)
	}
	return out
}
