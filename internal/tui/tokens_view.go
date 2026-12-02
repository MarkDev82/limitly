package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkDev82/limitly/internal/chart"
	"github.com/MarkDev82/limitly/internal/config"
	"github.com/MarkDev82/limitly/internal/engine"
	"github.com/MarkDev82/limitly/internal/forecast"
	"github.com/MarkDev82/limitly/internal/history"
	"github.com/MarkDev82/limitly/internal/usage"
)

// wideCardMinW is the narrowest a card of the Tokens and History tabs may be (they hold
// more per card, so two columns only start at 134 columns).
const wideCardMinW = 64

// forecastJob is everything the background estimate needs about one meter, copied out of
// the model so the goroutine never touches shared state.
type forecastJob struct {
	provider, meter string
	windowMins      int
	resetsAt        time.Time
	live            history.Sample // the reading on screen (zero T: none usable)
	stale           bool
	prev            forecast.State
}

type forecastLoadedMsg struct {
	gen   int
	res   map[string]map[string]forecast.Result
	first map[string]time.Time // oldest recorded reading per provider
}

// forecastJobs lists the meters the Tokens tab will show.
func (m *model) forecastJobs() []forecastJob {
	var jobs []forecastJob
	for _, d := range m.visibleDets() {
		id := d.Provider.ID()
		snap, ok := m.snaps[id]
		if !d.Found || !ok || !snap.HasData() {
			continue
		}
		for _, mt := range snap.Meters {
			if m.cfg.MeterHidden(id, mt.ID) {
				continue
			}
			j := forecastJob{provider: id, meter: mt.ID, windowMins: mt.WindowMins,
				stale: m.stale(id, snap) || snap.Warning != "", prev: m.prevState[id][mt.ID]}
			if mt.ResetsAt != nil {
				j.resetsAt = *mt.ResetsAt
			}
			if snap.Warning == "" && !snap.FetchedAt.IsZero() && (mt.ResetsAt == nil || mt.ResetsAt.After(snap.FetchedAt)) {
				j.live = history.Sample{T: snap.FetchedAt, Provider: id, Meter: mt.ID, Pct: clamp100(mt.UsedPct), ResetsAt: j.resetsAt}
			}
			jobs = append(jobs, j)
		}
	}
	return jobs
}

func clamp100(v float64) float64 { return min(100, max(0, v)) }

// forecastCmd reads the recorded readings of every job and estimates each meter. It runs off
// the UI goroutine: the model never reads the disk while drawing.
func forecastCmd(gen int, jobs []forecastJob, st histReader, now time.Time, known map[string]time.Time) tea.Cmd {
	return func() tea.Msg { return estimateAll(gen, jobs, st, now, known) }
}

// estimateAll is forecastCmd's work, without the goroutine (the demo calls it with made-up readings).
func estimateAll(gen int, jobs []forecastJob, st histReader, now time.Time, known map[string]time.Time) forecastLoadedMsg {
	{
		out := forecastLoadedMsg{gen: gen, res: map[string]map[string]forecast.Result{}, first: map[string]time.Time{}}
		for _, j := range jobs {
			span := time.Duration(max(2*j.windowMins, 48*60)) * time.Minute
			span = min(span, 45*24*time.Hour)
			var smp []history.Sample
			if st != nil {
				smp, _ = st.Read(j.provider, j.meter, now.Add(-span), now)
			}
			// the reading on screen joins the series only when it is newer than the last stored
			// one, so the series stays in order even when two panels are running
			if !j.live.T.IsZero() && (len(smp) == 0 || j.live.T.After(smp[len(smp)-1].T)) {
				smp = append(smp, j.live)
			}
			cur := history.Current(smp, j.windowMins)
			pts := make([]forecast.Point, len(cur))
			for i, s := range cur {
				pts[i] = forecast.Point{T: s.T, Pct: s.Pct}
			}
			if out.res[j.provider] == nil {
				out.res[j.provider] = map[string]forecast.Result{}
			}
			out.res[j.provider][j.meter] = forecast.Estimate(forecast.Input{
				Points: pts, Now: now, ResetsAt: j.resetsAt, WindowMins: j.windowMins, Prev: j.prev, Stale: j.stale,
			})
			if _, ok := out.first[j.provider]; !ok {
				if f, ok := known[j.provider]; ok && !f.IsZero() {
					out.first[j.provider] = f
				} else if st != nil {
					out.first[j.provider] = st.First(j.provider)
				}
			}
		}
		return out
	}
}

// maybeForecast starts a new estimate when the Tokens tab is showing and the numbers are old,
// a reading just arrived or the tab was just opened.
func (m *model) maybeForecast() tea.Cmd {
	if m.tab != tabTokens || m.fcInflight {
		return nil
	}
	if !m.fcDirty && !m.fcAt.IsZero() && m.now.Sub(m.fcAt) < time.Minute {
		return nil
	}
	m.fcDirty, m.fcInflight = false, true
	m.fcGen++
	m.fcAt = m.now
	return forecastCmd(m.fcGen, m.forecastJobs(), reader(m.hist), m.now, m.firstSeen)
}

func (m *model) onForecast(msg forecastLoadedMsg) {
	m.fcInflight = false
	if msg.gen != m.fcGen {
		return // an older answer
	}
	m.forecast = msg.res
	if m.firstSeen == nil {
		m.firstSeen = map[string]time.Time{}
	}
	for p, t := range msg.first {
		m.firstSeen[p] = t
	}
	if m.prevState == nil {
		m.prevState = map[string]map[string]forecast.State{}
	}
	for p, ms := range msg.res {
		if m.prevState[p] == nil {
			m.prevState[p] = map[string]forecast.State{}
		}
		for id, r := range ms {
			m.prevState[p][id] = r.State
		}
	}
}

func (m *model) tokensContent(w int) []string {
	dets := m.visibleDets()
	if len(dets) == 0 {
		return m.emptyState(w)
	}
	var lead []string
	if m.cfg.RefreshSecs == 0 {
		for _, l := range wrap("auto-refresh is off: forecasts and history only advance when you refresh (r)", w-4) {
			lead = append(lead, " "+dim(l))
		}
	}
	return append(lead, m.flowCards(w, wideCardMinW, dets, m.tokensCard)...)
}

func (m *model) tokensBody(w, bodyH int) []string {
	return m.scrollBody(tabTokens, w, bodyH, m.tokensContent)
}

func (m *model) tokensCard(d engine.Detected, w int) []string {
	return m.cardFor(d, w, m.forecastRows, m.tokensCaption)
}

// tokensCaption is the freshness caption of Usage plus how long history has been recorded.
func (m *model) tokensCaption(id string, snap usage.Snapshot, have bool) string {
	base := m.caption(id, snap, have)
	parts := []string{}
	if h := m.historyCaption(id); h != "" {
		parts = append(parts, h)
	}
	if st, ok := m.tokView[id]; ok && st.Have && m.cfg.TrackTokens {
		parts = append(parts, "tokens from local logs")
	}
	if len(parts) > 0 && have && snap.HasData() {
		h := strings.Join(parts, " · ")
		if base != "" {
			return base + dim(" · "+h)
		}
		return dim(h)
	}
	return base
}

// historyCaption words how long readings have been recorded for a provider.
func (m *model) historyCaption(id string) string {
	first := m.firstSeen[id]
	if first.IsZero() {
		return ""
	}
	days := int(m.now.Sub(first).Hours() / 24)
	switch {
	case days < 1:
		return "history since today"
	case days == 1:
		return "history 1 day"
	case days < 60:
		return fmt.Sprintf("history %d days", days)
	}
	return fmt.Sprintf("history %d months", days/30)
}

// forecastRows draws, for each visible meter, a bar that shows where the percentage is and
// where it is headed, and one line saying what that means.
func (m *model) forecastRows(id string, snap usage.Snapshot, pc config.ProviderCfg, inner int) []string {
	var vis []usage.Meter
	for _, mt := range snap.Meters {
		if !m.cfg.MeterHidden(id, mt.ID) {
			vis = append(vis, mt)
		}
	}
	lw := 0
	for _, mt := range vis {
		lw = max(lw, width(mt.Label))
	}
	lw = min(max(lw, 6), 22)
	const pctW = 4
	bw := inner - lw - 1 - 1 - pctW
	if bw < 4 {
		lw = max(6, lw-(4-bw))
		bw = max(4, inner-lw-1-1-pctW)
	}
	var rows []string
	if len(vis) == 0 {
		rows = []string{dim("All meters are hidden (Settings).")}
	} else {
		rows = m.forecastMeterRows(id, vis, lw, bw, inner)
	}
	return append(append(rows, ""), m.tokenLines(id, lw, inner)...)
}

func (m *model) forecastMeterRows(id string, vis []usage.Meter, lw, bw, inner int) []string {
	const pctW = 4
	clock := func(t time.Time) string { return absTime(t, m.now) }

	var rows []string
	for i, mt := range vis {
		if i > 0 && mt.Group != vis[i-1].Group {
			rows = append(rows, "")
		}
		used, _ := mt.Effective(m.now)
		res, have := m.forecast[id][mt.ID]
		proj := used
		if have {
			switch res.State {
			case forecast.Safe:
				if res.HaveReset && res.ProjectedAtReset >= 0 {
					proj = max(used, res.ProjectedAtReset)
				}
			case forecast.Warn, forecast.Exhausted:
				proj = 100
			}
		}
		pct := padLeft(emphasize(pctText(used), used), pctW)
		rows = append(rows, fit(mt.Label, lw)+" "+chart.Projection(bw, used, proj)+" "+pct)
		rows = append(rows, strings.Repeat(" ", lw+1)+m.verdictLine(res, have, clock, inner-lw-1))
	}
	return rows
}

// verdictLine is the second line of a meter: the forecast in words, and the pace at the right
// edge when there is room for it.
func (m *model) verdictLine(r forecast.Result, have bool, clock func(time.Time) string, avail int) string {
	if !have {
		if m.fcAt.IsZero() {
			return dim("reading history…")
		}
		return dim("no history yet")
	}
	prefix := ""
	if r.State == forecast.Warn {
		prefix = "⚠ "
	}
	text := prefix + forecast.SummaryFit(r, clock, max(1, avail-len([]rune(prefix))))
	plain := text
	if (r.State == forecast.Safe || r.State == forecast.Warn) && r.Confidence == forecast.Low {
		if extra := " · low confidence"; len([]rune(plain))+len([]rune(extra)) <= avail {
			plain += extra
		}
	}
	var styled string
	switch r.State {
	case forecast.Warn:
		if r.UntilExhaust <= 30*time.Minute {
			styled = reverse(text)
		} else {
			styled = bold(text)
		}
	case forecast.Exhausted:
		styled = reverse(text)
	case forecast.Safe:
		p := r.Used
		if r.HaveReset && r.ProjectedAtReset >= 0 {
			p = r.ProjectedAtReset
		}
		styled = emphasize(text, p)
	default:
		styled = dim(text)
	}
	if extra := strings.TrimPrefix(plain, text); extra != "" {
		styled += dim(extra)
	}
	if r.State != forecast.Safe && r.State != forecast.Warn {
		return styled
	}
	for _, pace := range paceTexts(r) {
		if width(plain)+2+width(pace) <= avail {
			return styled + strings.Repeat(" ", avail-width(plain)-width(pace)) + dim(pace)
		}
	}
	return styled
}

// paceTexts are the ways to word the consumption pace, longest first.
func paceTexts(r forecast.Result) []string {
	avg := "pace " + forecast.Pace(r.PaceWindow) + " avg"
	if r.HaveRecent {
		return []string{"pace " + forecast.Pace(r.PaceRecent) + " now · " + forecast.Pace(r.PaceWindow) + " avg", avg}
	}
	return []string{avg}
}
