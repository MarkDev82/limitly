package main

import (
	"regexp"
	"strings"
	"testing"
)

func TestSGRBecomesClassesNeverInlineStyles(t *testing.T) {
	cases := []struct{ in, want string }{
		{"plain", "plain"},
		{"\x1b[38;2;217;119;87mClaude\x1b[m", `<span class="a-claude">Claude</span>`},
		{"\x1b[1;38;2;16;163;127mCodex\x1b[m ok", `<span class="b a-codex">Codex</span> ok`},
		{"\x1b[1;7m Tokens \x1b[m", `<span class="b rv"> Tokens </span>`},
		{"\x1b[48;2;43;43;43m\x1b[38;2;245;245;245mrow\x1b[m", `<span class="k-hi bg-sel">row</span>`},
		{"a\x1b[38;2;115;115;115m · \x1b[mb", `a<span class="k-dim"> · </span>b`},
		{"x<y & z>", "x&lt;y &amp; z&gt;"},
		{"\x1b[38;2;64;64;64m──\x1b[m\x1b[38;2;64;64;64m──\x1b[m", `<span class="k-line">────</span>`}, // runs of one style merge
	}
	for _, c := range cases {
		got, err := lineHTML(c.in, renderOpts{})
		if err != nil {
			t.Fatalf("%q: %v", c.in, err)
		}
		if got != c.want {
			t.Errorf("%q\n got  %s\n want %s", c.in, got, c.want)
		}
		if strings.Contains(got, "style=") {
			t.Errorf("%q: inline style in %s", c.in, got)
		}
	}
}

func TestBlocksGetBackgroundBoxes(t *testing.T) {
	// a meter bar: full blocks and a partial one become boxes; the dotted track stays text
	got, _ := lineHTML("a███▌b░░", renderOpts{})
	want := `a<span class="f">███</span><span class="h h4">▌</span>b░░`
	if got != want {
		t.Errorf("meter bar: got %s, want %s", got, want)
	}
	// stacked columns (History): full height, and partial blocks stay glyphs
	got, _ = lineHTML("██ ▌ ▃", renderOpts{stacked: true})
	want = `<span class="f s">██</span> ▌ <span class="l l3">▃</span>`
	if got != want {
		t.Errorf("stacked: got %s, want %s", got, want)
	}
	for r, eighths := range map[rune]int{'▉': 7, '▊': 6, '▋': 5, '▌': 4, '▍': 3, '▎': 2, '▏': 1, '█': 0} {
		if leftBlock(r) != eighths {
			t.Errorf("%q is %d eighths, got %d", r, eighths, leftBlock(r))
		}
	}
}

func TestTrailingBlanksAreDroppedButStyledOnesStay(t *testing.T) {
	got, _ := lineHTML("text   ", renderOpts{})
	if got != "text" {
		t.Errorf("trailing blanks kept: %q", got)
	}
	got, _ = lineHTML("\x1b[1;7m bar \x1b[m   ", renderOpts{})
	if got != `<span class="b rv"> bar </span>` {
		t.Errorf("a highlighted run lost its blanks or kept the plain ones: %q", got)
	}
	got, _ = lineHTML("   ", renderOpts{})
	if got != "" {
		t.Errorf("a blank line is not empty: %q", got)
	}
}

func TestUnknownStylesFailLoudly(t *testing.T) {
	for _, in := range []string{
		"\x1b[38;2;1;2;3mx\x1b[m",       // a colour with no class
		"\x1b[48;2;1;2;3mx\x1b[m",       // a background with no class
		"\x1b[38;5;196mx\x1b[m",         // 256 colours
		"\x1b[4mx\x1b[m",                // underline
		"\x1b[2Jx",                      // not a colour sequence
		"\x1b]0;title\x07x",             // OSC
		"\x1b[38;2;217;119;300mx\x1b[m", // component out of range
	} {
		if _, err := lineHTML(in, renderOpts{}); err == nil {
			t.Errorf("%q was accepted", in)
		}
	}
}

func TestCharactersTheFontLacksGoInOneCellBoxes(t *testing.T) {
	unc, err := uncoveredGlyphs()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range "↻⇅◐⟳↵" {
		if !unc[r] {
			t.Errorf("%q should be listed as not covered by the font", r)
		}
	}
	got, _ := lineHTML("\x1b[38;2;163;163;163m⟳ refresh\x1b[m", renderOpts{uncovered: unc})
	want := `<span class="k-soft"><span class="g">⟳</span> refresh</span>`
	if got != want {
		t.Errorf("got %s want %s", got, want)
	}
	if got, _ := lineHTML("│ █ ░ ✓ ⚠ ·", renderOpts{uncovered: unc}); strings.Contains(got, `class="g"`) {
		t.Errorf("a character the font has was boxed: %s", got)
	}
}

func TestEveryViewAtEverySizeRenders(t *testing.T) {
	files, err := renderFrames()
	if err != nil {
		t.Fatal(err)
	}
	if want := len(sizeClasses) * len(views); len(files) != want {
		t.Fatalf("%d frames, want %d", len(files), want)
	}
	rows := regexp.MustCompile(`data-rows="(\d+)"`)
	for p, b := range files {
		s := string(b)
		if !strings.HasPrefix(s, `<pre class="frame frame-`) || !strings.HasSuffix(s, "</pre>\n") {
			t.Errorf("%s is not a frame fragment", p)
		}
		for _, bad := range []string{"style=", "http://", "https://", "\x1b", "dev"} {
			if bad == "dev" {
				continue
			}
			if strings.Contains(s, bad) {
				t.Errorf("%s contains %q", p, bad)
			}
		}
		m := rows.FindStringSubmatch(s)
		if m == nil || strings.Count(s, "\n") != atoi(m[1]) { // rows-1 separators plus the final newline
			t.Errorf("%s: wrong number of lines", p)
		}
		if !strings.Contains(s, "data-regions=") || !strings.Contains(s, "&#34;kind&#34;:&#34;tab&#34;") {
			t.Errorf("%s has no tab regions", p)
		}
	}
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

// Two renders in one process must give the same bytes: it catches map order and anything else
// that varies between runs.
func TestFramesAreReproducible(t *testing.T) {
	uncovered, _ := uncoveredGlyphs()
	for _, name := range []string{"usage", "tokens"} {
		var v view
		for _, c := range views {
			if c.name == name {
				v = c
			}
		}
		first, err := renderFrame(sizeClasses[0], v, uncovered)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 4; i++ {
			again, _ := renderFrame(sizeClasses[0], v, uncovered)
			if string(again) != string(first) {
				t.Fatalf("%s: render %d differs from the first", name, i+2)
			}
		}
	}
}

// The frames in the repository are the ones the app draws today. When the app's look changes,
// this fails until `go run ./scripts/sitegen` is run and the result is committed.
func TestCommittedFramesAreUpToDate(t *testing.T) {
	files, err := renderFrames()
	if err != nil {
		t.Fatal(err)
	}
	stale := compareSite(files, "../../site")
	if len(stale) > 0 {
		t.Fatalf("the site is out of date, run: go run ./scripts/sitegen\n  %s", strings.Join(stale, "\n  "))
	}
}
