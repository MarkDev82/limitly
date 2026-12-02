package tui

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkDev82/limitly/internal/chart"
	"github.com/MarkDev82/limitly/internal/tokens"
)

// tokenStats is what the Tokens tab shows for one tool; it is built off the UI goroutine and
// never changes afterwards.
type tokenStats struct {
	Source bool // the tool has a local log we know how to read
	Have   bool // there is data
	// Today is since local midnight; Last5h is the running hour plus the four before it (so
	// between four and five hours of data: the label is approximate).
	Today, Last5h, Last7d, Last30d tokens.Counts
	Hourly24                       [24]float64 // "new" tokens per hour, the running hour last
	Models                         []modelShare
}

type modelShare struct {
	Name string
	Pct  float64
}

type tokensLoadedMsg struct {
	view   map[string]tokenStats
	failed bool
}

const (
	tokensFirstDelay = 3 * time.Second
	tokensEvery      = 5 * time.Minute
	tokensOnEnter    = 2 * time.Minute
)

func (m *model) location() *time.Location {
	if m.loc != nil {
		return m.loc
	}
	return time.Local
}

// tokenIDs lists the providers whose tokens are counted.
func (m *model) tokenIDs() map[string]bool {
	ids := map[string]bool{}
	if !m.cfg.TrackTokens {
		return ids
	}
	for _, d := range m.dets {
		if id := d.Provider.ID(); m.cfg.Provider(id).Tokens {
			ids[id] = true
		}
	}
	return ids
}

// maybeTokens starts a pass over the tools' logs when one is due: shortly after start, then
// every five minutes, and when the Tokens or History tab opens with numbers older than two.
func (m *model) maybeTokens() tea.Cmd {
	if m.tix == nil || m.tokInflight || !m.cfg.TrackTokens {
		return nil
	}
	if m.tokFirstAt.IsZero() {
		m.tokFirstAt = m.now.Add(tokensFirstDelay)
	}
	if m.now.Before(m.tokFirstAt) {
		return nil
	}
	age := m.now.Sub(m.tokAt)
	watching := m.tab == tabTokens || m.tab == tabHistory
	due := m.tokAt.IsZero() || m.tokDirty || age >= tokensEvery || (watching && age >= tokensOnEnter)
	if !due {
		return nil
	}
	m.tokInflight, m.tokDirty, m.tokAt = true, false, m.now
	return tokensCmd(m.tix, m.tokenIDs(), m.now, m.location(), m.cfg.HistoryDays)
}

func tokensCmd(ix *tokens.Index, ids map[string]bool, now time.Time, loc *time.Location, keepDays int) tea.Cmd {
	return func() tea.Msg {
		ix.SetKeepDays(keepDays)
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		_, err := ix.Refresh(ctx, func(p string) bool { return ids[p] })
		view := map[string]tokenStats{}
		for id := range ids {
			view[id] = buildTokenStats(ix.Hours(id, now.AddDate(0, 0, -31), now.Add(2*time.Hour)), now, loc)
		}
		return tokensLoadedMsg{view: view, failed: err != nil}
	}
}

func (m *model) onTokens(msg tokensLoadedMsg) {
	m.tokInflight = false
	m.tokReady = true
	if len(msg.view) > 0 {
		m.tokView = msg.view
	}
}

// buildTokenStats turns hourly buckets into the numbers on screen. now and loc are passed in
// so a test can put the clock anywhere (a change of day, daylight saving time).
func buildTokenStats(buckets []tokens.HourBucket, now time.Time, loc *time.Location) tokenStats {
	st := tokenStats{Source: true}
	cur := now.Unix() / 3600
	midnight := time.Date(now.In(loc).Year(), now.In(loc).Month(), now.In(loc).Day(), 0, 0, 0, 0, loc)
	byModel := map[string]int64{}
	var total7 int64
	for _, b := range buckets {
		c := b.Total()
		st.Have = true
		start := b.Time()
		if start.Add(time.Hour).After(midnight) { // an hour that ended before local midnight is yesterday's
			st.Today = st.Today.Add(c)
		}
		age := cur - b.Hour // 0 = the running hour
		if age >= 0 && age < 5 {
			st.Last5h = st.Last5h.Add(c)
		}
		if age >= 0 && age < 7*24 {
			st.Last7d = st.Last7d.Add(c)
			total7 += c.New()
			for name, mc := range b.Models {
				byModel[name] += mc.New()
			}
		}
		if age >= 0 && age < 30*24 {
			st.Last30d = st.Last30d.Add(c)
		}
		if age >= 0 && age < 24 {
			st.Hourly24[23-age] += float64(c.New())
		}
	}
	type kv struct {
		name string
		n    int64
	}
	var all []kv
	for name, n := range byModel {
		if n > 0 {
			all = append(all, kv{name, n})
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].n != all[j].n {
			return all[i].n > all[j].n
		}
		return all[i].name < all[j].name
	})
	for i, e := range all {
		if i == 3 {
			break
		}
		st.Models = append(st.Models, modelShare{Name: shortModel(e.name), Pct: float64(e.n) / float64(total7) * 100})
	}
	return st
}

var dateSuffix = regexp.MustCompile(`-20\d{6}$`)

// shortModel is a model name as it reads best on a card: no "claude-" and no date stamp.
func shortModel(s string) string {
	s = strings.TrimPrefix(s, "claude-")
	return dateSuffix.ReplaceAllString(s, "")
}

// segment is one "label value" piece of a line that may be cut from the right.
type segment struct{ label, value string }

// fitSegments joins the segments with " · ", dropping them from the right until the line
// fits in w cells (the first one is always kept, clipped if need be).
func fitSegments(segs []segment, w int) string {
	for n := len(segs); n >= 1; n-- {
		var parts []string
		plain := 0
		for i, s := range segs[:n] {
			parts = append(parts, soft(s.label)+" "+s.value)
			plain += len([]rune(s.label)) + 1 + len([]rune(s.value))
			if i > 0 {
				plain += 3
			}
		}
		if plain <= w || n == 1 {
			return clip(strings.Join(parts, dim(" · ")), w)
		}
	}
	return ""
}

func countText(n int64) string { return chart.Count(float64(n)) }

// tokenLines are the lines under a card's meters: totals, the last 24 hours and the models.
func (m *model) tokenLines(id string, lw, inner int) []string {
	pad := strings.Repeat(" ", lw+1)
	label := soft(fit("Tokens", lw)) + " "
	switch {
	case !m.cfg.TrackTokens || !m.cfg.Provider(id).Tokens:
		return []string{label + dim("token counting is off (Settings → Data)")}
	case !tokens.HasSource(id):
		return []string{label + dim("not available for this tool")}
	}
	st, ok := m.tokView[id]
	switch {
	case !ok && !m.tokReady:
		return []string{label + dim(spinner(m.spin)+" indexing local logs…")}
	case !ok || !st.Have:
		return []string{label + dim("no local usage data found yet")}
	}
	avail := inner - lw - 1
	segs := []segment{
		{"today", normal(countText(st.Today.New()))},
		{"last 5h", normal(countText(st.Last5h.New()))},
		{"7 days", normal(countText(st.Last7d.New()))},
		{"30 days", normal(countText(st.Last30d.New()))},
	}
	lines := []string{label + fitSegments(segs, avail)}

	maxV := 0.0
	for _, v := range st.Hourly24 {
		maxV = max(maxV, v)
	}
	spark := chart.Sparkline(st.Hourly24[:23], maxV) + dim(chart.Sparkline(st.Hourly24[23:], maxV))
	if avail >= 24+1+9 {
		spark += " " + dim("last 24 h")
	}
	if avail >= 24 {
		lines = append(lines, pad+spark)
	}

	var parts []string
	for _, s := range st.Models {
		parts = append(parts, s.Name+" "+pctText(s.Pct))
	}
	left := strings.Join(parts, " · ")
	if left != "" || st.Last30d.CR > 0 {
		right := ""
		if st.Last30d.CR > 0 {
			right = "cached reads " + countText(st.Last30d.CR)
		}
		for width(left)+2+width(right) > avail && len(parts) > 1 {
			parts = parts[:len(parts)-1]
			left = strings.Join(parts, " · ")
		}
		line := soft(clip(left, avail))
		if right != "" && width(left)+2+width(right) <= avail {
			line += strings.Repeat(" ", avail-width(left)-width(right)) + dim(right)
		}
		lines = append(lines, pad+line)
	}
	return lines
}
