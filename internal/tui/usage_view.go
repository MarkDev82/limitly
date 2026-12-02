package tui

import (
	"image/color"
	"strings"
	"time"

	"github.com/MarkDev82/limitly/internal/config"
	"github.com/MarkDev82/limitly/internal/engine"
	"github.com/MarkDev82/limitly/internal/usage"
)

const (
	cardMinW   = 52
	cardMaxW   = 88
	cardGap    = 2
	cardMargin = 1 // left margin
)

func (m *model) visibleDets() []engine.Detected {
	var out []engine.Detected
	for _, d := range m.dets {
		if !m.cfg.Provider(d.Provider.ID()).Enabled {
			continue
		}
		if !d.Found && !m.cfg.ShowMissing {
			continue
		}
		out = append(out, d)
	}
	return out
}

// usageContent renders every card for a content area w columns wide.
func (m *model) usageContent(w int) []string {
	dets := m.visibleDets()
	if len(dets) == 0 {
		return m.emptyState(w)
	}
	return m.flowCards(w, cardMinW, dets, m.card)
}

// flowCards lays the cards of dets out in as many columns as fit (each at least minW wide),
// one row of cards after another, with a blank line above and between them.
func (m *model) flowCards(w, minW int, dets []engine.Detected, render func(engine.Detected, int) []string) []string {
	inner := w - 2*cardMargin
	cols := (inner + cardGap) / (minW + cardGap)
	cols = min(max(cols, 1), len(dets))
	cardW := (inner - cardGap*(cols-1)) / cols
	if cols == 1 && cardW > cardMaxW {
		cardW = cardMaxW
	}

	var out []string
	out = append(out, "")
	for i := 0; i < len(dets); i += cols {
		end := min(i+cols, len(dets))
		var blocks [][]string
		height := 0
		for _, d := range dets[i:end] {
			c := render(d, cardW)
			blocks = append(blocks, c)
			height = max(height, len(c))
		}
		for r := 0; r < height; r++ {
			line := strings.Repeat(" ", cardMargin)
			for bi, b := range blocks {
				cell := strings.Repeat(" ", cardW)
				if r < len(b) {
					cell = b[r]
				}
				if bi > 0 {
					line += strings.Repeat(" ", cardGap)
				}
				line += cell
			}
			out = append(out, line)
		}
		out = append(out, "")
	}
	return out[:len(out)-1] // no trailing blank line: exact fits must not scroll
}

// scrollBody shows bodyH lines of a scrollable tab, with a scrollbar when the content overflows.
func (m *model) scrollBody(t tab, w, bodyH int, build func(w int) []string) []string {
	content := build(w)
	if len(content) <= bodyH {
		return slice(content, w, bodyH, 0)
	}
	content = build(w - 1) // reserve a column for the scrollbar
	off := min(max(m.scrolls[t], 0), max(0, len(content)-bodyH))
	return withScrollbar(slice(content, w-1, bodyH, off), w, len(content), off)
}

func (m *model) usageBody(w, bodyH int) []string {
	return m.scrollBody(tabUsage, w, bodyH, m.usageContent)
}

// contentBuilder returns the line builder of a scrollable tab (nil for Settings).
func (m *model) contentBuilder(t tab) func(w int) []string {
	switch t {
	case tabUsage:
		return m.usageContent
	case tabTokens:
		return m.tokensContent
	case tabHistory:
		return m.historyContent
	}
	return nil
}

// contentHeight is the number of lines tab t would draw (what its scroll offset is clamped to).
func (m *model) contentHeight(t tab) int {
	build := m.contentBuilder(t)
	if build == nil || m.w < minW {
		return 0
	}
	return len(build(m.w - 1))
}

func (m *model) emptyState(w int) []string {
	var msg string
	found := 0
	for _, d := range m.dets {
		if d.Found {
			found++
		}
	}
	if found == 0 {
		msg = "No supported CLI was found on this machine.\n\nlimitly looks for `claude` (Claude Code), `codex` (Codex) and `agy` (Antigravity) on your PATH and in their usual install folders. Install one and press r."
	} else {
		msg = "Every tool is hidden.\n\nOpen Settings (tab) and switch a tool back on."
	}
	out := []string{""}
	for _, l := range wrap(msg, min(w-4, 72)) {
		out = append(out, "  "+soft(l))
	}
	return out
}

func (m *model) stale(id string, s usage.Snapshot) bool {
	iv := m.intervalFor(id)
	if iv == 0 {
		iv = 30 * time.Minute
	}
	return ageOf(s.FetchedAt, m.now) > 2*iv+45*time.Second
}

// card draws one provider. Its frame and name carry the provider's identity
// colour; everything inside is monochrome, and problems are told in words and
// weight (bold, ⚠), never in another colour.
func (m *model) card(d engine.Detected, w int) []string {
	return m.cardFor(d, w, m.meterRows, m.caption)
}

// cardFor draws one provider's card, with rows filling the body when there is data.
func (m *model) cardFor(d engine.Detected, w int, rows func(id string, snap usage.Snapshot, pc config.ProviderCfg, inner int) []string, caption func(id string, snap usage.Snapshot, have bool) string) []string {
	id := d.Provider.ID()
	pc := m.cfg.Provider(id)
	snap, have := m.snaps[id]
	acc := accentOf(d.Provider)
	inner := w - 4

	var body []string
	switch {
	case !d.Found:
		body = []string{dim("Not installed on this machine.")}
	case !have && m.inflight[id]:
		body = []string{soft(spinner(m.spin) + " reading limits…")}
	case !have:
		body = []string{dim("Waiting for the first refresh…")}
	case snap.HasData():
		body = rows(id, snap, pc, inner)
	case snap.Status == usage.StatusLoggedOut:
		body = wrapWith(snap.Message, inner, normal)
	case snap.Status == usage.StatusNoLimits:
		body = wrapWith(snap.Message, inner, soft)
	case snap.Status == usage.StatusError:
		body = append(wrapWith(snap.Message, inner, bold), dim("press r to retry"))
	default:
		body = []string{dim("No limits reported.")}
	}
	if have && snap.Warning != "" && snap.HasData() {
		for i, l := range wrap("⚠ "+snap.Warning, inner) {
			if i >= 2 {
				break
			}
			body = append(body, l)
		}
	}

	right := ""
	if pc.ShowPlan && have && snap.Plan != "" && snap.HasData() {
		right = soft(snap.Plan)
	}
	frame := cFrame
	if d.Found {
		frame = acc
	}
	return box(boldc(d.Provider.Name(), acc), right, body, caption(id, snap, have), w, frame)
}

// caption is the text in the card's bottom border: how fresh the numbers are.
func (m *model) caption(id string, snap usage.Snapshot, have bool) string {
	if !have || !snap.HasData() {
		return ""
	}
	if m.inflight[id] {
		return bold(spinner(m.spin) + " refreshing…")
	}
	stale := m.stale(id, snap) || snap.Warning != ""
	if (!m.cfg.ShowUpdated && !stale) || snap.FetchedAt.IsZero() {
		return ""
	}
	txt := "updated " + usage.Ago(m.now.Sub(snap.FetchedAt))
	if strings.Contains(snap.Source, "log") {
		txt += " · local log"
	}
	if stale {
		return bold("⚠ " + txt)
	}
	return dim(txt)
}

func wrapWith(s string, w int, style func(string) string) []string {
	var out []string
	for _, l := range wrap(s, w) {
		out = append(out, style(l))
	}
	return out
}

func (m *model) meterRows(id string, snap usage.Snapshot, pc config.ProviderCfg, inner int) []string {
	var vis []usage.Meter
	for _, mt := range snap.Meters {
		if !m.cfg.MeterHidden(id, mt.ID) {
			vis = append(vis, mt)
		}
	}
	if len(vis) == 0 {
		return []string{dim("All meters are hidden (Settings).")}
	}

	lw := 0
	for _, mt := range vis {
		lw = max(lw, width(mt.Label))
	}
	lw = min(max(lw, 6), 22)

	const pctW = 4
	resets := make([]string, len(vis))
	muted := make([]bool, len(vis))
	rw := 0
	if pc.ShowReset {
		for i, mt := range vis {
			resets[i], muted[i] = resetText(mt, m.now, m.cfg.TimeFormat, m.location())
			rw = max(rw, width(resets[i]))
		}
	}

	bw := inner - lw - 1 - 1 - pctW
	stacked := false
	if rw > 0 {
		if bw-2-rw >= 10 {
			bw -= 2 + rw
		} else {
			stacked = true
		}
	}
	if bw < 4 {
		lw = max(6, lw-(4-bw))
		bw = max(4, inner-lw-1-1-pctW)
	}

	var rows []string
	for i, mt := range vis {
		if i > 0 && mt.Group != vis[i-1].Group {
			rows = append(rows, "") // breathing room between groups
		}
		used, _ := mt.Effective(m.now)
		shown := used
		if m.cfg.Display == config.DisplayRemaining {
			shown = 100 - used
		}
		// weight follows how close the limit is (by used %, whichever way it is shown)
		pct := padLeft(emphasize(pctText(shown), used), pctW)
		line := fit(mt.Label, lw) + " " + bar(bw, shown, nil) + " " + pct
		if rw > 0 && !stacked {
			line += "  " + resetStyled(resets[i], muted[i], rw)
		}
		rows = append(rows, line)
		if stacked && rw > 0 && !muted[i] { // "idle" / "window reset" aren't worth a line of their own
			rows = append(rows, strings.Repeat(" ", lw+1)+resetStyled(resets[i], muted[i], 0))
		}
	}
	for _, dt := range snap.Details {
		rows = append(rows, clip(soft(dt.Label)+dim(": ")+dt.Value, inner))
	}
	return rows
}

func resetStyled(s string, muted bool, w int) string {
	if w > 0 {
		s = fit(s, w)
	}
	if muted {
		return dim(s)
	}
	return soft(s)
}

func padLeft(s string, w int) string {
	if n := w - width(s); n > 0 {
		return strings.Repeat(" ", n) + s
	}
	return s
}

// box draws a rounded frame with an inline title (top-left), an optional tag
// (top-right) and an optional caption (bottom-left).
func box(title, right string, body []string, bottom string, w int, frame color.Color) []string {
	f := func(s string) string { return paint(s, frame) }
	inner := w - 4

	topLeft := f("╭─") + " " + title + " "
	topRight := ""
	if right != "" {
		topRight = " " + right + " " + f("─")
	}
	fill := w - width(topLeft) - width(topRight) - 1
	if fill < 0 {
		// title too long: clip it
		title = clip(title, max(4, width(title)+fill))
		topLeft = f("╭─") + " " + title + " "
		fill = max(0, w-width(topLeft)-width(topRight)-1)
	}
	top := topLeft + f(strings.Repeat("─", fill)) + topRight + f("╮")

	out := []string{top}
	for _, l := range body {
		out = append(out, f("│")+" "+fit(l, inner)+" "+f("│"))
	}
	if len(body) == 0 {
		out = append(out, f("│")+" "+strings.Repeat(" ", inner)+" "+f("│"))
	}
	var bot string
	if bottom != "" {
		cap := " " + bottom + " "
		fillB := max(0, w-3-width(cap))
		bot = f("╰─") + cap + f(strings.Repeat("─", fillB)) + f("╯")
	} else {
		bot = f("╰" + strings.Repeat("─", w-2) + "╯")
	}
	return append(out, fit(bot, w))
}
