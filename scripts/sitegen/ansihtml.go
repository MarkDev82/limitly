package main

import (
	"fmt"
	"html"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The converter turns the ANSI lines the app draws into HTML for the website. It writes CLASSES,
// never style="" attributes (the site's Content-Security-Policy forbids them), and it only
// knows the handful of styles the app uses: any other colour or attribute is an error, so a
// change in the app's palette has to be a conscious decision here and in the stylesheet.

// fgClass maps the exact foreground colours the app emits to a class.
var fgClass = map[[3]int]string{
	{115, 115, 115}: "k-dim",
	{163, 163, 163}: "k-soft",
	{82, 82, 82}:    "k-frame", // the scrollbar and neutral frames
	{64, 64, 64}:    "k-line",
	{245, 245, 245}: "k-hi",
	{217, 119, 87}:  "a-claude",
	{16, 163, 127}:  "a-codex",
	{96, 165, 250}:  "a-agy",
	{250, 204, 21}:  "a-grok",
	{240, 72, 158}:  "a-copilot",
}

// bgClass maps the background colours the app emits.
var bgClass = map[[3]int]string{
	{43, 43, 43}: "bg-sel",
}

type style struct {
	fg, bg   string
	bold, rv bool
}

func (s style) class() string {
	var c []string
	if s.bold {
		c = append(c, "b")
	}
	if s.rv {
		c = append(c, "rv")
	}
	if s.fg != "" {
		c = append(c, s.fg)
	}
	if s.bg != "" {
		c = append(c, s.bg)
	}
	return strings.Join(c, " ")
}

type segment struct {
	text  string
	class string
}

// applySGR updates s with the parameters of one escape sequence ("1;38;2;217;119;87").
func applySGR(s *style, params string) error {
	if params == "" {
		*s = style{}
		return nil
	}
	f := strings.FieldsFunc(params, func(r rune) bool { return r == ';' || r == ':' })
	for i := 0; i < len(f); i++ {
		n, err := strconv.Atoi(f[i])
		if err != nil {
			return fmt.Errorf("unreadable SGR parameter %q in %q", f[i], params)
		}
		switch {
		case n == 0:
			*s = style{}
		case n == 1:
			s.bold = true
		case n == 7:
			s.rv = true
		case n == 22:
			s.bold = false
		case n == 27:
			s.rv = false
		case n == 39:
			s.fg = ""
		case n == 49:
			s.bg = ""
		case n == 38 || n == 48:
			if i+4 >= len(f) || f[i+1] != "2" {
				return fmt.Errorf("only truecolour is supported, got %q", params)
			}
			var rgb [3]int
			for k := 0; k < 3; k++ {
				v, err := strconv.Atoi(f[i+2+k])
				if err != nil || v < 0 || v > 255 {
					return fmt.Errorf("bad colour component in %q", params)
				}
				rgb[k] = v
			}
			i += 4
			if n == 38 {
				c, ok := fgClass[rgb]
				if !ok {
					return fmt.Errorf("foreground colour rgb(%d,%d,%d) has no class: add it to fgClass and the stylesheet", rgb[0], rgb[1], rgb[2])
				}
				s.fg = c
			} else {
				c, ok := bgClass[rgb]
				if !ok {
					return fmt.Errorf("background colour rgb(%d,%d,%d) has no class: add it to bgClass and the stylesheet", rgb[0], rgb[1], rgb[2])
				}
				s.bg = c
			}
		default:
			return fmt.Errorf("SGR parameter %d (in %q) is not supported", n, params)
		}
	}
	return nil
}

// splitLine cuts one ANSI line into runs of text that share a style.
func splitLine(line string) ([]segment, error) {
	var segs []segment
	var cur style
	add := func(t string) {
		if t == "" {
			return
		}
		c := cur.class()
		if n := len(segs); n > 0 && segs[n-1].class == c {
			segs[n-1].text += t
			return
		}
		segs = append(segs, segment{t, c})
	}
	for i := 0; i < len(line); {
		if line[i] != 0x1b {
			j := strings.IndexByte(line[i:], 0x1b)
			if j < 0 {
				add(line[i:])
				break
			}
			add(line[i : i+j])
			i += j
			continue
		}
		if i+1 >= len(line) || line[i+1] != '[' {
			return nil, fmt.Errorf("unsupported escape sequence at %d in %q", i, line)
		}
		j := i + 2
		for j < len(line) && (line[j] >= '0' && line[j] <= '9' || line[j] == ';' || line[j] == ':') {
			j++
		}
		if j >= len(line) || line[j] != 'm' {
			return nil, fmt.Errorf("only SGR sequences are supported, found %q", line[i:min(j+1, len(line))])
		}
		if err := applySGR(&cur, line[i+2:j]); err != nil {
			return nil, err
		}
		i = j + 1
	}
	return segs, nil
}

// renderOpts say how a frame is turned into HTML.
type renderOpts struct {
	uncovered map[rune]bool // the characters the font lacks: each goes in a one-cell box
	stacked   bool          // bars are stacked in columns (History): blocks fill the whole row, with no gap
}

// lineHTML renders one frame line. Trailing blanks without a style are dropped.
func lineHTML(line string, o renderOpts) (string, error) {
	segs, err := splitLine(line)
	if err != nil {
		return "", err
	}
	// the scrollbar of the app is not drawn on the web: the frames are fixed windows, a bar on the right looks like a glitch
	for i := range segs {
		if segs[i].class == "k-frame" && strings.Trim(segs[i].text, "▐") == "" {
			segs[i].class = ""
			segs[i].text = strings.Repeat(" ", utf8.RuneCountInString(segs[i].text))
		}
	}
	for len(segs) > 0 {
		last := &segs[len(segs)-1]
		if last.class != "" {
			break
		}
		last.text = strings.TrimRight(last.text, " ")
		if last.text != "" {
			break
		}
		segs = segs[:len(segs)-1]
	}
	var b strings.Builder
	for _, s := range segs {
		if s.class != "" {
			b.WriteString(`<span class="` + s.class + `">`)
		}
		b.WriteString(textHTML(s.text, o))
		if s.class != "" {
			b.WriteString(`</span>`)
		}
	}
	return b.String(), nil
}

// leftBlock gives the eighths of a left partial block (▉ is 7/8 ... ▏ is 1/8).
func leftBlock(r rune) int {
	if r >= '▉' && r <= '▏' {
		return int('▐' - r)
	}
	return 0
}

// textHTML escapes a run of text and wraps three things. A run of full blocks goes in a box
// painted with the colour, and so does a left partial block (a box of that many eighths of a cell):
// the glyphs of adjacent blocks are drawn at fractional pixels and show hairline seams, and the
// boxes paint over them; as in the author's terminal, the bars of consecutive rows leave a thin
// gap between them (unless the blocks are stacked columns). A character the font lacks goes in a
// one-cell box.
func textHTML(t string, o renderOpts) string {
	full := "f"
	if o.stacked {
		full = "f s"
	}
	var b strings.Builder
	start := 0
	flush := func(end int) {
		if end > start {
			b.WriteString(html.EscapeString(t[start:end]))
		}
	}
	for i := 0; i < len(t); {
		r, n := utf8.DecodeRuneInString(t[i:])
		switch {
		case r == '█':
			flush(i)
			j := i
			for j < len(t) && strings.HasPrefix(t[j:], "█") {
				j += n
			}
			b.WriteString(`<span class="` + full + `">` + t[i:j] + `</span>`)
			start = j
			i = j
			continue
		case o.stacked && r >= '▁' && r <= '▇':
			// the tops of the History columns are lower partial blocks: one box per run, N/8 of the row high
			flush(i)
			j := i
			for j < len(t) && strings.HasPrefix(t[j:], string(r)) {
				j += n
			}
			b.WriteString(fmt.Sprintf(`<span class="l l%d">%s</span>`, int(r-'▀'), t[i:j]))
			start = j
			i = j
			continue
		case !o.stacked && leftBlock(r) > 0:
			flush(i)
			b.WriteString(fmt.Sprintf(`<span class="h h%d">%s</span>`, leftBlock(r), string(r)))
			start = i + n
		case o.uncovered[r]:
			flush(i)
			b.WriteString(`<span class="g">` + string(r) + `</span>`)
			start = i + n
		}
		i += n
	}
	flush(len(t))
	return b.String()
}
