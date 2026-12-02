package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/MarkDev82/limitly/internal/tui"
)

// glyphs.json says which of the characters the app draws the website font does not have
// (written when the font was subset; see README.md).
//
//go:embed glyphs.json
var glyphsJSON []byte

// sizeClass is one terminal size the website draws: lg for wide screens, md for tablets, sm for phones.
type sizeClass struct {
	name       string
	cols, rows int
}

var sizeClasses = []sizeClass{
	{"lg", 90, 32}, // the cards are at most 88 wide: any more columns would be empty
	{"md", 64, 32},
	{"sm", 44, 40}, // the narrowest width that keeps the short tab names and the controls; phones are tall
}

// view is one picture of the app: a tab (and a History range, and used/left).
type view struct {
	name      string
	tab       string
	rng       string
	remaining bool
}

var views = []view{
	{"usage", "usage", "", false},
	{"usage-left", "usage", "", true},
	{"tokens", "tokens", "", false},
	{"history-24h", "history", "24h", false},
	{"history-7d", "history", "7d", false},
	{"history-30d", "history", "30d", false},
	{"history-90d", "history", "90d", false},
	{"settings", "settings", "", false},
}

// demoClock and demoConfigPath fix everything in a frame that would otherwise depend on the
// moment or the computer that draws it, so the frames can live in the repository and be tested.
var demoClock = time.Date(2026, time.March, 4, 15, 20, 0, 0, time.UTC)

const demoConfigPath = `~\AppData\Roaming\limitly\config.json`

func uncoveredGlyphs() (map[rune]bool, error) {
	var g struct {
		Uncovered string `json:"uncovered"`
	}
	if err := json.Unmarshal(glyphsJSON, &g); err != nil {
		return nil, fmt.Errorf("glyphs.json: %w", err)
	}
	m := map[rune]bool{}
	for _, r := range g.Uncovered {
		m[r] = true
	}
	return m, nil
}

// checkEnvironment refuses to draw frames where the width of ambiguous characters is not the
// usual one: such a setting changes dozens of lines of every frame.
func checkEnvironment() error {
	if v := os.Getenv("RUNEWIDTH_EASTASIAN"); v != "" && v != "0" {
		return fmt.Errorf("RUNEWIDTH_EASTASIAN=%s changes the width of the characters the frames use; unset it", v)
	}
	return nil
}

type region struct {
	X0   int    `json:"x0"`
	X1   int    `json:"x1"`
	Y    int    `json:"y"`
	Kind string `json:"kind"`
	Arg  int    `json:"arg"`
}

// renderFrame draws one view at one size as an HTML fragment: a <pre> with the colours as
// classes, and the clickable regions of the app as data-regions.
func renderFrame(sc sizeClass, v view, uncovered map[rune]bool) ([]byte, error) {
	lines, regs := tui.DemoFrame(tui.DemoOptions{
		W: sc.cols, H: sc.rows, Tab: v.tab, Range: v.rng,
		Now: demoClock, Remaining: v.remaining, Loc: time.UTC, ConfigPath: demoConfigPath,
	})
	if len(lines) != sc.rows {
		return nil, fmt.Errorf("%s/%s: %d lines, want %d", sc.name, v.name, len(lines), sc.rows)
	}
	var b strings.Builder
	for i, l := range lines {
		if w := ansi.StringWidth(l); w > sc.cols {
			return nil, fmt.Errorf("%s/%s: line %d is %d wide, over %d", sc.name, v.name, i+1, w, sc.cols)
		}
		h, err := lineHTML(l, renderOpts{uncovered: uncovered, stacked: v.tab == "history"})
		if err != nil {
			return nil, fmt.Errorf("%s/%s line %d: %w", sc.name, v.name, i+1, err)
		}
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(h)
	}
	rs := make([]region, 0, len(regs))
	for _, r := range regs {
		rs = append(rs, region{r.X0, r.X1, r.Y, r.Kind, r.Arg})
	}
	js, err := json.Marshal(rs)
	if err != nil {
		return nil, err
	}
	out := fmt.Sprintf(`<pre class="frame frame-%s" data-cols="%d" data-rows="%d" data-regions="%s">%s</pre>`+"\n",
		sc.name, sc.cols, sc.rows, html.EscapeString(string(js)), b.String())
	return []byte(out), nil
}

// renderFrames draws every view at every size, keyed by the path under the site folder.
func renderFrames() (map[string][]byte, error) {
	if err := checkEnvironment(); err != nil {
		return nil, err
	}
	uncovered, err := uncoveredGlyphs()
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for _, sc := range sizeClasses {
		for _, v := range views {
			b, err := renderFrame(sc, v, uncovered)
			if err != nil {
				return nil, err
			}
			files["assets/frames/"+sc.name+"/"+v.name+".frame"] = b
		}
	}
	return files, nil
}
