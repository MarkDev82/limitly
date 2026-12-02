package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/MarkDev82/limitly/internal/config"
)

type hitKind int

const (
	hitTab hitKind = iota // arg = tab index
	hitRefresh
	hitRange // arg = index into histRanges
	hitDisplay
	hitRow
	hitUpdate
)

// String names a kind for the demo frames of the website.
func (k hitKind) String() string {
	switch k {
	case hitTab:
		return "tab"
	case hitRefresh:
		return "refresh"
	case hitRange:
		return "range"
	case hitDisplay:
		return "display"
	case hitRow:
		return "row"
	case hitUpdate:
		return "update"
	}
	return "unknown"
}

// hit is a clickable single-row region. x1 is exclusive.
type hit struct {
	x0, x1, y int
	kind      hitKind
	arg       int
}

func hitAt(hs []hit, x, y int) (hit, bool) {
	for _, h := range hs {
		if y == h.y && x >= h.x0 && x < h.x1 {
			return h, true
		}
	}
	return hit{}, false
}

// settingsPathLabel is where the footer of Settings says the settings live. The demo fixes it,
// so a frame does not depend on the computer that drew it.
func (m *model) settingsPathLabel() string {
	if m.cfgLabel != "" {
		return m.cfgLabel
	}
	return shortPath(config.Path())
}

// screen renders the whole frame (exactly m.h lines, none wider than m.w) and
// reports the clickable regions. It is a pure function of the model, so the
// mouse handler can reuse it for hit-testing.
func (m *model) screen() ([]string, []hit) {
	w, h := m.w, m.h
	if w <= 0 || h <= 0 {
		return []string{"starting…"}, nil
	}
	if w < minW || h < minH {
		return tooSmall(w, h), nil
	}
	head, hits := m.header(w)
	bodyH := h - 3
	var body []string
	switch m.tab {
	case tabSettings:
		var rowHits []hit
		body, rowHits = m.settingsBody(w, bodyH)
		for _, rh := range rowHits {
			rh.y += 2
			hits = append(hits, rh)
		}
	case tabTokens:
		body = m.tokensBody(w, bodyH)
	case tabHistory:
		var rowHits []hit
		body, rowHits = m.historyBody(w, bodyH)
		for _, rh := range rowHits {
			rh.y += 2
			hits = append(hits, rh)
		}
	default:
		body = m.usageBody(w, bodyH)
	}
	lines := make([]string, 0, h)
	lines = append(lines, head, dim(strings.Repeat("─", w)))
	lines = append(lines, body...)
	lines = append(lines, m.footer(w))
	for i := range lines {
		lines[i] = clip(lines[i], w)
	}
	return lines, hits
}

func tooSmall(w, h int) []string {
	msg := fmt.Sprintf("limitly needs at least %d×%d (now %d×%d)", minW, minH, w, h)
	var out []string
	for _, l := range wrap(msg, max(w, 4)) {
		out = append(out, bold(l))
	}
	return out
}

type chip struct {
	text string
	kind hitKind
	hit  bool
}

func (m *model) header(w int) (string, []hit) {
	var hits []hit
	mode := "used"
	if m.cfg.Display == "remaining" {
		mode = "left"
	}
	display := chip{soft("⇅ " + mode), hitDisplay, true}
	refresh := chip{soft("⟳ refresh"), hitRefresh, true}
	if m.anyInflight() {
		refresh = chip{bold(spinner(m.spin) + " refreshing"), hitRefresh, true}
	}
	refreshShort := chip{soft("⟳"), hitRefresh, true}
	if m.anyInflight() {
		refreshShort = chip{bold(spinner(m.spin)), hitRefresh, true}
	}
	version := chip{dim(m.version), 0, false}

	// The header takes the first arrangement that fits. Dropping order: the version, the word
	// "refresh", the brand's name, the tab names (full, short, numbers), "⇅ used" last of all.
	// An update notice, when there is one, is tried (long form first) before each row's plain chips.
	const (
		labelsFull = iota
		labelsShort
		labelsNum
	)
	rows := []struct {
		fullBrand bool
		labels    int
		chips     []chip
		upd       bool // may carry the update notice in place of the version
	}{
		{true, labelsFull, []chip{display, refresh, version}, true},
		{true, labelsFull, []chip{display, refresh}, true},
		{true, labelsShort, []chip{display, refresh, version}, true},
		{true, labelsShort, []chip{display, refresh}, true},
		{true, labelsShort, []chip{display, refreshShort}, true},
		{false, labelsShort, []chip{display, refreshShort}, true},
		{false, labelsNum, []chip{display, refreshShort}, true},
		{false, labelsNum, []chip{refreshShort}, true},
	}
	forms := m.updateChipForms()
	var brand string
	var labels int
	var pick []chip
	for _, r := range rows {
		b := bold("◐")
		if r.fullBrand {
			b = bold("◐") + " " + bold("limitly")
		}
		avail := w - (1 + width(b) + 3) - tabsWidth(r.labels) - 1
		var opts [][]chip
		if r.upd {
			plain := r.chips
			if len(plain) > 0 && plain[len(plain)-1].text == version.text {
				plain = plain[:len(plain)-1]
			}
			for _, f := range forms {
				opts = append(opts, append([]chip{f}, plain...))
			}
		}
		opts = append(opts, r.chips)
		for _, o := range opts {
			if chipsWidth(o) <= avail {
				brand, labels, pick = b, r.labels, o
				break
			}
		}
		if pick != nil {
			break
		}
	}
	if pick == nil { // cannot happen at minW; keep something sensible anyway
		brand, labels, pick = bold("◐"), labelsNum, []chip{refreshShort}
	}
	line := " " + brand + "   "
	x := 1 + width(brand) + 3
	for t := tab(0); t < numTabs; t++ {
		label := tabLabel(t, labels)
		s := soft(label)
		if m.tab == t {
			s = reverse(label) // the active tab is highlighted text, no colour
		}
		hits = append(hits, hit{x0: x, x1: x + width(label), y: 0, kind: hitTab, arg: int(t)})
		line += s + " "
		x += width(label) + 1
	}
	if len(pick) > 0 {
		cx := w - 1 - chipsWidth(pick)
		line += strings.Repeat(" ", max(0, cx-x))
		for i, c := range pick {
			cw := width(c.text)
			if c.hit {
				hits = append(hits, hit{x0: cx, x1: cx + cw, y: 0, kind: c.kind})
			}
			line += c.text
			cx += cw
			if i < len(pick)-1 {
				line += "  "
				cx += 2
			}
		}
	}
	return line, hits
}

// tabLabel is the clickable text of tab t: " Usage ", " Use " or " 1 ".
func tabLabel(t tab, mode int) string {
	switch mode {
	case 0:
		return " " + tabLabels[t].full + " "
	case 1:
		return " " + tabLabels[t].short + " "
	}
	return " " + string(rune('1'+int(t))) + " "
}

// tabsWidth is the width of the whole tab strip (each label plus a separating space).
func tabsWidth(mode int) int {
	n := 0
	for t := tab(0); t < numTabs; t++ {
		n += width(tabLabel(t, mode)) + 1
	}
	return n
}

// updateChipForms are the ways to write the update notice, longest first (none when
// there is nothing to say).
func (m *model) updateChipForms() []chip {
	mk := func(ss ...string) []chip {
		var out []chip
		for _, s := range ss {
			out = append(out, chip{bold(s), hitUpdate, true})
		}
		return out
	}
	switch {
	case m.upd.installed != "":
		return mk("↻ restart · "+m.upd.installed, "↻ "+m.upd.installed, "↻")
	case m.updateAvailable():
		return mk("↑ "+m.upd.latest, "↑")
	}
	return nil
}

func chipsWidth(cs []chip) int {
	n := 0
	for i, c := range cs {
		n += width(c.text)
		if i > 0 {
			n += 2
		}
	}
	return n
}

type hint struct{ key, desc string }

func (m *model) footer(w int) string {
	var hs []hint
	switch m.tab {
	case tabSettings:
		hs = []hint{{"↑↓", "select"}, {"space", "toggle"}, {"←→", "change"}, {"tab", "tabs"}, {"r", "refresh"}, {"q", "quit"}}
	case tabTokens:
		hs = []hint{{"bar", "sent | received"}, {"r", "refresh"}, {"tab", "tabs"}, {"↑↓", "scroll"}, {"q", "quit"}}
	case tabHistory:
		hs = []hint{{"[ ]", "range"}, {"r", "refresh"}, {"tab", "tabs"}, {"↑↓", "scroll"}, {"q", "quit"}}
	default:
		hs = []hint{{"r", "refresh"}, {"tab", "tabs"}, {"↑↓", "scroll"}, {"v", "used/left"}, {"q", "quit"}}
	}
	if m.updateAvailable() && m.upd.installed == "" {
		hs = append(hs[:1], append([]hint{{"u", "update"}}, hs[1:]...)...)
	}
	right := ""
	switch {
	case m.toast != "":
		right = bold(m.toast)
	case m.upd.installed != "":
		right = bold("↻ restart to use " + m.upd.installed)
	case m.tab == tabSettings:
		// where the settings file lives (the "saved automatically" note is in the General title)
		right = dim("saved in " + m.settingsPathLabel())
	}
	// the hints win the room; the right-hand path only appears if it fits beside all of them
	all := ""
	for i, h := range hs {
		seg := soft(h.key) + " " + dim(h.desc)
		if i > 0 {
			seg = dim("  ·  ") + seg
		}
		all += seg
	}
	if m.toast == "" && width(all)+width(right)+4 > w-2 {
		right = ""
	}
	room := w - 2 - width(right)
	if right != "" {
		room -= 2
	}
	left := ""
	for i, h := range hs {
		seg := soft(h.key) + " " + dim(h.desc)
		if i > 0 {
			seg = dim("  ·  ") + seg
		}
		if width(left)+width(seg) > room {
			break
		}
		left += seg
	}
	return " " + spread(left, right, w-2)
}

var spinFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func spinner(n int) string { return spinFrames[((n%len(spinFrames))+len(spinFrames))%len(spinFrames)] }

// withScrollbar pads each visible line to w-1 and appends a one-column thumb.
func withScrollbar(lines []string, w, total, offset int) []string {
	viewH := len(lines)
	thumbH := max(1, viewH*viewH/max(total, 1))
	maxOff := total - viewH
	top := 0
	if maxOff > 0 {
		top = offset * (viewH - thumbH) / maxOff
	}
	out := make([]string, viewH)
	for i, l := range lines {
		glyph := " "
		if i >= top && i < top+thumbH {
			glyph = paint("▐", cFrame)
		}
		out[i] = fit(l, w-1) + glyph
	}
	return out
}

// slice returns bodyH lines of content starting at offset, padded with blanks,
// plus a scrollbar when content overflows.
func slice(content []string, w, bodyH, offset int) []string {
	maxOff := max(0, len(content)-bodyH)
	offset = min(max(offset, 0), maxOff)
	end := min(offset+bodyH, len(content))
	view := append([]string(nil), content[offset:end]...)
	for len(view) < bodyH {
		view = append(view, "")
	}
	return view
}

func ageOf(t time.Time, now time.Time) time.Duration {
	if t.IsZero() {
		return 0
	}
	return now.Sub(t)
}
