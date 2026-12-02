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

// histRange is one range of the History tab and how it is cut into columns.
type histRange struct {
	label string
	dur   time.Duration
	n     int  // columns
	span  int  // days per column (unused for the hourly range)
	hours bool // one column per hour
	unit  string
}

var histRanges = []histRange{
	{"24h", 24 * time.Hour, 24, 1, true, "hour"},
	{"7d", 7 * 24 * time.Hour, 7, 1, false, "day"},
	{"30d", 30 * 24 * time.Hour, 10, 3, false, "3 days"},
	{"90d", 91 * 24 * time.Hour, 13, 7, false, "week"},
}

const defaultRange = 1 // 7d

// historyData is what the History tab draws; it is built off the UI goroutine and never
// changes afterwards.
type historyData struct {
	rng   int
	from  time.Time
	to    time.Time
	hours map[string][]tokens.HourBucket // provider -> token buckets inside the range
}

type historyLoadedMsg struct{ data *historyData }

// histReader is what the forecast reads the recorded readings from (*history.Store; the demo has its own).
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
	var ix tokenSource
	if m.cfg.TrackTokens && m.tix != nil {
		ix = m.tix
	}
	rng, now, ids := m.hrange, m.now, m.tokenIDs()
	return func() tea.Msg { return historyLoadedMsg{buildHistory(rng, now, ix, ids)} }
}

// buildHistory reads the hourly token buckets of the range.
func buildHistory(rng int, now time.Time, ix tokenSource, ids map[string]bool) *historyData {
	r := histRanges[rng]
	d := &historyData{rng: rng, to: now, from: now.Add(-r.dur), hours: map[string][]tokens.HourBucket{}}
	if ix != nil {
		for id := range ids {
			d.hours[id] = ix.Hours(id, d.from, now.Add(time.Hour))
		}
	}
	return d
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
		for _, l := range wrap("auto-refresh is off: token counts only advance when you refresh (r)", w-4) {
			out = append(out, " "+dim(l))
		}
	}
	return append(out, m.flowCards(w, wideCardMinW, dets, m.historyCard)...)
}

func (m *model) historyCard(d engine.Detected, w int) []string {
	return m.cardFor(d, w, m.historyRows, func(string, usage.Snapshot, bool) string { return "" })
}

const yAxisW = 5

func (m *model) historyRows(id string, snap usage.Snapshot, pc config.ProviderCfg, inner int) []string {
	d := m.hdata
	switch {
	case !m.cfg.TrackTokens || !pc.Tokens:
		return []string{dim("token counting is off (Settings → Data)")}
	case !tokens.HasSource(id):
		return []string{dim("token history is not available for this tool")}
	case d == nil || d.rng != m.hrange:
		return []string{dim("reading history…")}
	case len(d.hours[id]) == 0:
		return []string{dim("no tokens counted in this range")}
	}
	return m.tokenChart(d, id, inner)
}

// column is one bar of the chart: its value and the label under it.
type column struct {
	v     float64
	label string
}

// tokenColumns cuts the range into its columns: 24 hours, 7 days, 10 stretches of 3 days or 13
// weeks, the current one last.
func (m *model) tokenColumns(d *historyData, id string) []column {
	r := histRanges[d.rng]
	loc := m.location()
	cols := make([]column, r.n)
	if r.hours {
		cur := d.to.Unix() / 3600
		for i := range cols {
			cols[i].label = time.Unix((cur-int64(r.n-1-i))*3600, 0).In(loc).Format("15")
		}
		for _, b := range d.hours[id] {
			if age := cur - b.Hour; age >= 0 && age < int64(r.n) {
				cols[r.n-1-int(age)].v += float64(b.Total().New())
			}
		}
		return cols
	}
	now := d.to.In(loc)
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	for i := range cols {
		first := midnight.AddDate(0, 0, -((r.n-1-i)*r.span + r.span - 1)) // the oldest day of this column
		if r.span == 1 {
			cols[i].label = first.Format("Mon")
		} else {
			cols[i].label = first.Format("Jan 2")
		}
	}
	for _, b := range d.hours[id] {
		t := b.Time().In(loc)
		day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
		ago := int(math.Round(midnight.Sub(day).Hours() / 24))
		if ago >= 0 && ago < r.n*r.span {
			cols[r.n-1-ago/r.span].v += float64(b.Total().New())
		}
	}
	return cols
}

var eighths = []rune{' ', '▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

// tokenChart draws one bar per column with the tokens on the left axis and a label under the
// bars (every few columns when they are narrow); the last label is always "now".
func (m *model) tokenChart(d *historyData, id string, inner int) []string {
	cols := m.tokenColumns(d, id)
	r := histRanges[d.rng]
	sum, best := 0.0, 0.0
	for _, c := range cols {
		sum += c.v
		best = math.Max(best, c.v)
	}
	if sum == 0 {
		return []string{dim("no tokens counted in this range")}
	}
	stat := fmt.Sprintf("tokens per %s · total %s · best %s", r.unit, chart.Count(sum), chart.Count(best))
	plotW := inner - yAxisW
	cell := plotW / len(cols)
	if cell < 1 {
		return []string{" " + dim(clip(stat, max(1, inner-1)))}
	}
	rows := 5
	if plotW < 48 {
		rows = 4
	}
	nm := chart.NiceMax(best)
	out := []string{" " + dim(clip(stat, max(1, inner-1)))}
	barW := cell
	if cell >= 2 {
		barW = cell - 1
	}
	for row := 0; row < rows; row++ {
		lab := strings.Repeat(" ", yAxisW)
		switch row {
		case 0:
			lab = fmt.Sprintf("%4s ", chart.Count(nm))
		case rows - 1:
			lab = fmt.Sprintf("%4s ", "0")
		}
		var b strings.Builder
		for _, c := range cols {
			// the bar is rows*8 eighths tall at nm; how many of them fall in this row
			e := int(math.Round(c.v / nm * float64(rows*8)))
			if c.v > 0 && e == 0 {
				e = 1
			}
			e -= (rows - 1 - row) * 8
			ch := ' '
			switch {
			case e >= 8:
				ch = eighths[8]
			case e > 0:
				ch = eighths[e]
			}
			b.WriteString(strings.Repeat(string(ch), barW) + strings.Repeat(" ", cell-barW))
		}
		out = append(out, dim(lab)+b.String())
	}
	// labels: the widest decides how many columns to skip, counted back from "now"
	lw := 3
	for _, c := range cols {
		lw = max(lw, width(c.label))
	}
	stride := (lw + 1 + cell - 1) / cell
	axis := make([]rune, len(cols)*cell)
	for i := range axis {
		axis[i] = ' '
	}
	for i := len(cols) - 1; i >= 0; i -= stride {
		lbl := cols[i].label
		if i == len(cols)-1 {
			lbl = "now"
		}
		start := i*cell + barW - len([]rune(lbl)) // labels end under the right edge of their bar
		if start < 0 {
			continue
		}
		for k, ch := range []rune(lbl) {
			if start+k < len(axis) {
				axis[start+k] = ch
			}
		}
	}
	out = append(out, dim(strings.Repeat(" ", yAxisW)+strings.TrimRight(string(axis), " ")))
	return out
}
