package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkDev82/limitly/internal/chart"
	"github.com/MarkDev82/limitly/internal/config"
	"github.com/MarkDev82/limitly/internal/engine"
	"github.com/MarkDev82/limitly/internal/history"
	"github.com/MarkDev82/limitly/internal/tokens"
	"github.com/MarkDev82/limitly/internal/usage"
)

type histRange struct {
	label string
	dur   time.Duration
	days  int // 0: per hour, otherwise one bar per local day
}

var histRanges = []histRange{
	{"24h", 24 * time.Hour, 0},
	{"7d", 7 * 24 * time.Hour, 7},
	{"30d", 30 * 24 * time.Hour, 30},
	{"90d", 90 * 24 * time.Hour, 90},
}

const defaultRange = 1 // 7d

// historyData is what the History tab draws; it is built off the UI goroutine and never
// changes afterwards.
type historyData struct {
	rng     int
	from    time.Time
	to      time.Time
	samples map[string]map[string][]history.Sample // provider → meter → readings (with a little lead-in)
	hours   map[string][]tokens.HourBucket         // provider → token buckets inside the range
	first   map[string]time.Time                   // oldest recorded reading per provider
	heat    [7][24]float64
	heatOK  bool // at least three days of tokens: enough to say when you work
}

type historyLoadedMsg struct{ data *historyData }

type histJob struct{ provider, meter string }

// histReader is what the charts read the recorded readings from (*history.Store; the demo has its own).
type histReader interface {
	Read(provider, meter string, from, to time.Time) ([]history.Sample, error)
	First(provider string) time.Time
}

// tokenSource gives hourly token buckets (*tokens.Index; the demo has its own).
type tokenSource interface {
	Hours(provider string, from, to time.Time) []tokens.HourBucket
}

// reader turns a possibly nil store into an interface that is nil when there is no store.
func reader(s *history.Store) histReader {
	if s == nil {
		return nil
	}
	return s
}

const heatWeeks = 8

func (m *model) setRange(i int) {
	i = (i%len(histRanges) + len(histRanges)) % len(histRanges)
	if i == m.hrange {
		return
	}
	m.hrange = i
	m.hDirty = true
	m.clamp()
}

// maybeHistory starts loading the History tab's data when it is showing and out of date.
func (m *model) maybeHistory() tea.Cmd {
	if m.tab != tabHistory || m.hInflight {
		return nil
	}
	if !m.hDirty && !m.hAt.IsZero() && m.now.Sub(m.hAt) < time.Minute {
		return nil
	}
	m.hDirty, m.hInflight, m.hAt = false, true, m.now
	var jobs []histJob
	for _, d := range m.visibleDets() {
		id := d.Provider.ID()
		snap, ok := m.snaps[id]
		if !d.Found || !ok || !snap.HasData() {
			continue
		}
		for _, mt := range snap.Meters {
			if !m.cfg.MeterHidden(id, mt.ID) {
				jobs = append(jobs, histJob{id, mt.ID})
			}
		}
	}
	var ix tokenSource
	if m.cfg.TrackTokens && m.tix != nil {
		ix = m.tix
	}
	return historyCmd(m.hrange, m.now, jobs, reader(m.hist), ix, m.tokenIDs(), m.location())
}

func historyCmd(rng int, now time.Time, jobs []histJob, st histReader, ix tokenSource, ids map[string]bool, loc *time.Location) tea.Cmd {
	return func() tea.Msg { return historyLoadedMsg{buildHistory(rng, now, jobs, st, ix, ids, loc)} }
}

// buildHistory is historyCmd's work, without the goroutine.
func buildHistory(rng int, now time.Time, jobs []histJob, st histReader, ix tokenSource, ids map[string]bool, loc *time.Location) *historyData {
	{
		r := histRanges[rng]
		d := &historyData{rng: rng, to: now, from: now.Add(-r.dur),
			samples: map[string]map[string][]history.Sample{}, hours: map[string][]tokens.HourBucket{}, first: map[string]time.Time{}}
		if st != nil {
			for _, j := range jobs {
				s, _ := st.Read(j.provider, j.meter, d.from.Add(-30*time.Minute), now)
				if d.samples[j.provider] == nil {
					d.samples[j.provider] = map[string][]history.Sample{}
					d.first[j.provider] = st.First(j.provider)
				}
				d.samples[j.provider][j.meter] = s
			}
		}
		if ix != nil {
			all := map[int64]float64{}
			heatFrom := now.AddDate(0, 0, -7*heatWeeks)
			for id := range ids {
				d.hours[id] = ix.Hours(id, d.from, now.Add(time.Hour))
				for _, b := range ix.Hours(id, heatFrom, now.Add(time.Hour)) {
					all[b.Hour] += float64(b.Total().New())
				}
			}
			d.heat = tokens.HeatGrid(all, heatFrom, now.Add(time.Hour), loc)
			days := map[string]bool{}
			for h, v := range all {
				if v > 0 {
					days[time.Unix(h*3600, 0).In(loc).Format("2006-01-02")] = true
				}
			}
			d.heatOK = len(days) >= 3
		}
		return d
	}
}

func (m *model) onHistory(msg historyLoadedMsg) {
	m.hInflight = false
	m.hdata = msg.data
}

// ---- drawing ----------------------------------------------------------------

func (m *model) historyBody(w, bodyH int) ([]string, []hit) {
	body := m.scrollBody(tabHistory, w, bodyH, m.historyContent)
	var hits []hit
	if m.scrolls[tabHistory] == 0 {
		_, regions := m.rangeChips()
		for i, r := range regions {
			hits = append(hits, hit{x0: r[0], x1: r[1], y: 1, kind: hitRange, arg: i})
		}
	}
	return body, hits
}

// rangeChips draws "range  24h  [7d]  30d  90d" (the active one in reverse) and says where
// each chip is.
func (m *model) rangeChips() (string, [][2]int) {
	line := " " + dim("range") + " "
	x := 1 + 5 + 1
	var regions [][2]int
	for i, r := range histRanges {
		label := " " + r.label + " "
		s := soft(label)
		if i == m.hrange {
			s = reverse(label)
		}
		line += " " + s
		x++
		regions = append(regions, [2]int{x, x + width(label)})
		x += width(label)
	}
	return line, regions
}

func (m *model) historyContent(w int) []string {
	dets := m.visibleDets()
	if len(dets) == 0 {
		return m.emptyState(w)
	}
	chips, _ := m.rangeChips()
	out := []string{"", chips}
	if m.cfg.RefreshSecs == 0 {
		for _, l := range wrap("auto-refresh is off: history only grows when you refresh (r)", w-4) {
			out = append(out, " "+dim(l))
		}
	}
	out = append(out, m.flowCards(w, wideCardMinW, dets, m.historyCard)...)
	if d := m.hdata; d != nil && d.rng == m.hrange && histRanges[m.hrange].days >= 30 && d.heatOK {
		out = append(out, "")
		cw := min(w-2*cardMargin, cardMaxW)
		for _, l := range box(bold("All tools"), "", m.heatBody(d, cw-4), "", cw, cFrame) {
			out = append(out, strings.Repeat(" ", cardMargin)+l)
		}
	}
	return out
}

func (m *model) historyCard(d engine.Detected, w int) []string {
	return m.cardFor(d, w, m.historyRows, m.historyCaptionFor)
}

func (m *model) historyCaptionFor(id string, snap usage.Snapshot, have bool) string {
	if !have || !snap.HasData() || m.hdata == nil {
		return ""
	}
	first := m.hdata.first[id]
	if first.IsZero() {
		return ""
	}
	keep := "kept " + historyLabel(m.cfg.HistoryDays)
	if m.cfg.HistoryDays == 0 {
		keep = "kept forever"
	}
	if m.now.Sub(first) < 24*time.Hour && first.In(m.location()).YearDay() == m.now.In(m.location()).YearDay() {
		return dim("history since today")
	}
	return dim("recording since " + first.In(m.location()).Format("Jan 2") + " · " + keep)
}

const yAxisW = 5

func (m *model) historyRows(id string, snap usage.Snapshot, pc config.ProviderCfg, inner int) []string {
	d := m.hdata
	if d == nil || d.rng != m.hrange {
		return []string{dim("reading history…")}
	}
	var vis []usage.Meter
	for _, mt := range snap.Meters {
		if !m.cfg.MeterHidden(id, mt.ID) {
			vis = append(vis, mt)
		}
	}
	if len(vis) == 0 {
		return []string{dim("All meters are hidden (Settings).")}
	}
	any := false
	for _, mt := range vis {
		if len(d.samples[id][mt.ID]) > 0 {
			any = true
		}
	}
	if !any && len(d.hours[id]) == 0 {
		return wrapWith("no history yet — samples are recorded each time limitly refreshes", inner, dim)
	}
	plotW := inner - yAxisW
	rows := 4
	if plotW < 48 {
		rows = 3
	}
	var out []string
	for _, mt := range vis {
		out = append(out, m.meterChart(d, id, mt, inner, plotW, rows)...)
	}
	out = append(out, m.tokenChart(d, id, inner, plotW, rows)...)
	if len(out) > 0 {
		out = append(out, dim(strings.Repeat(" ", yAxisW)+chart.Axis(max(plotW, 1), m.axisLabels(d))))
	}
	return out
}

func (m *model) meterChart(d *historyData, id string, mt usage.Meter, inner, plotW, rows int) []string {
	samples := d.samples[id][mt.ID]
	cols := max(plotW, 1)
	vals := history.Bin(samples, d.from, d.to, cols, history.BinHold)
	peak, hits := history.PeakAndHits(vals)
	stat := "no readings in this range"
	seen := false
	for _, v := range vals {
		if !math.IsNaN(v) {
			seen = true
		}
	}
	if seen {
		stat = fmt.Sprintf("peak %.0f%%", peak)
		if hits > 0 {
			stat += fmt.Sprintf(" · limit hit %d×", hits)
		}
	}
	title := soft(clip(mt.Label, max(1, inner-width(stat)-2)))
	if plotW < 16 { // too narrow for a chart: one line with a sparkline, or only words
		line := soft(clip(mt.Label, max(4, inner/2))) + "  " + dim(stat)
		if room := inner - width(line) - 1; room >= 6 {
			spark := chart.Sparkline(chart.Resample(vals, min(room, 24), chart.AggMax), 100)
			line = soft(clip(mt.Label, max(4, inner/2))) + " " + spark + " " + dim(stat)
		}
		return []string{clip(line, inner)}
	}
	out := []string{spread(title, dim(stat), inner)}
	for r, l := range chart.Area(vals, 100, rows) {
		lab := strings.Repeat(" ", yAxisW)
		switch r {
		case 0:
			lab = "100% "
		case rows - 1:
			lab = "  0% "
		}
		out = append(out, dim(lab)+l)
	}
	return out
}

// barCells spreads n values over exactly plotW cells so the bars line up with the shared time
// axis: every value gets the same number of cells (the last of a wide group stays blank as a gap).
func barCells(vals []float64, plotW int) []float64 {
	n := len(vals)
	if n == 0 || plotW < 1 {
		return nil
	}
	if n >= plotW {
		return chart.Resample(vals, plotW, chart.AggSum)
	}
	out := make([]float64, plotW)
	for x := range out {
		i := x * n / plotW
		next := ((i + 1) * plotW) / n // first cell of the next group
		if next-i*plotW/n >= 3 && x == next-1 {
			out[x] = 0 // gap between bars
			continue
		}
		out[x] = vals[i]
	}
	return out
}

func (m *model) tokenSeries(d *historyData, id string) (vals []float64, perDay bool) {
	r := histRanges[d.rng]
	loc := m.location()
	if r.days == 0 {
		vals = make([]float64, 24)
		cur := d.to.Unix() / 3600
		for _, b := range d.hours[id] {
			if age := cur - b.Hour; age >= 0 && age < 24 {
				vals[23-age] += float64(b.Total().New())
			}
		}
		return vals, false
	}
	vals = make([]float64, r.days)
	today := d.to.In(loc)
	midnight := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, loc)
	for _, b := range d.hours[id] {
		t := b.Time().In(loc)
		day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
		ago := int(math.Round(midnight.Sub(day).Hours() / 24))
		if ago >= 0 && ago < r.days {
			vals[r.days-1-ago] += float64(b.Total().New())
		}
	}
	return vals, true
}

func (m *model) tokenChart(d *historyData, id string, inner, plotW, rows int) []string {
	if len(d.hours[id]) == 0 || plotW < 16 {
		return nil
	}
	vals, perDay := m.tokenSeries(d, id)
	sum, best := 0.0, 0.0
	for _, v := range vals {
		sum += v
		best = math.Max(best, v)
	}
	if sum == 0 {
		return nil
	}
	title, unit := "Tokens per hour (new: input + output)", "busiest hour"
	if perDay {
		title, unit = "Tokens per day (new: input + output)", "best day"
	}
	stat := "total " + chart.Count(sum) + " · " + unit + " " + chart.Count(best)
	nm := chart.NiceMax(best)
	out := []string{spread(soft(clip(title, max(1, inner-width(stat)-2))), dim(stat), inner)}
	for r, l := range chart.Area(barCells(vals, plotW), nm, rows) {
		lab := strings.Repeat(" ", yAxisW)
		switch r {
		case 0:
			lab = fmt.Sprintf("%4s ", chart.Count(nm))
		case rows - 1:
			lab = fmt.Sprintf("%4s ", "0")
		}
		out = append(out, dim(lab)+l)
	}
	return out
}

// axisLabels are the evenly spaced time labels under the charts; the last one is always "now".
func (m *model) axisLabels(d *historyData) []string {
	loc := m.location()
	r := histRanges[d.rng]
	var step time.Duration
	var layout string
	var n int
	switch r.label {
	case "24h":
		step, layout, n = 4*time.Hour, "15:04", 6
	case "7d":
		step, layout, n = 24*time.Hour, "Mon", 7
	case "30d":
		step, layout, n = 6*24*time.Hour, "Jan 2", 5
	default:
		step, layout, n = 15*24*time.Hour, "Jan 2", 6
	}
	var out []string
	for k := 0; k < n; k++ {
		t := d.from.Add(time.Duration(k) * step).In(loc)
		if r.label == "24h" {
			t = t.Truncate(time.Hour)
		}
		out = append(out, t.Format(layout))
	}
	return append(out, "now")
}

func (m *model) heatBody(d *historyData, inner int) []string {
	cellW := 1
	if inner >= 53 {
		cellW = 2
	}
	wd, hr, ok := tokens.Busiest(d.heat)
	right := ""
	if ok {
		right = fmt.Sprintf("busiest: %s %02d:00", [7]string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}[wd], hr)
	}
	title := "When you work · tokens, last 8 weeks (local time)"
	if width(title)+width(right)+2 > inner {
		title = "When you work · last 8 weeks"
	}
	out := []string{spread(soft(title), dim(right), inner)}
	hdr := "     "
	for h := 0; h < 24; h += 3 {
		hdr += fmt.Sprintf("%-*s", 3*cellW, fmt.Sprintf("%02d", h))
	}
	out = append(out, dim(clip(hdr, inner)))
	maxV := 0.0
	for _, row := range d.heat {
		for _, v := range row {
			maxV = math.Max(maxV, v)
		}
	}
	for i, name := range []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"} {
		out = append(out, dim(fmt.Sprintf("%-4s ", name))+chart.Heat(d.heat[i][:], maxV, cellW))
	}
	return append(out, "", dim("     none   ░▒▓█  busiest"))
}
