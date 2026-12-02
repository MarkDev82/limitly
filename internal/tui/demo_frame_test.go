package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// demoClock is the fixed moment the website frames are drawn at.
var demoClock = time.Date(2026, time.March, 4, 10, 0, 0, 0, time.UTC)

func demoOpts(tab, rng string, w, h int, remaining bool) DemoOptions {
	return DemoOptions{W: w, H: h, Tab: tab, Range: rng, Now: demoClock, Remaining: remaining, Loc: time.UTC, ConfigPath: `~\AppData\Roaming\limitly\config.json`}
}

func joinedDemo(o DemoOptions) string {
	lines, _ := DemoFrame(o)
	return strings.Join(lines, "\n")
}

// The website keeps its frames in the repository and tests that they are up to date, so the
// same options must always give the same bytes, whatever the computer, the map order or the minute.
func TestDemoFrameIsReproducible(t *testing.T) {
	for _, tab := range []string{"usage", "tokens", "history", "settings"} {
		for _, remaining := range []bool{false, true} {
			o := demoOpts(tab, "7d", 90, 32, remaining)
			first := joinedDemo(o)
			for i := 0; i < 5; i++ {
				if again := joinedDemo(o); again != first {
					a, b := strings.Split(ansi.Strip(first), "\n"), strings.Split(ansi.Strip(again), "\n")
					for j := range a {
						if j < len(b) && a[j] != b[j] {
							t.Fatalf("%s (remaining=%v) differs on render %d, line %d:\n%q\n%q", tab, remaining, i+2, j+1, a[j], b[j])
						}
					}
					t.Fatalf("%s (remaining=%v) differs on render %d (styles only)", tab, remaining, i+2)
				}
			}
		}
	}
}

// Clock times follow the zone in the options, not the computer's.
func TestDemoFrameClockTimesFollowTheGivenZone(t *testing.T) {
	utc := ansi.Strip(joinedDemo(demoOpts("tokens", "7d", 90, 32, false)))
	o := demoOpts("tokens", "7d", 90, 32, false)
	o.Loc = time.FixedZone("far", 9*3600)
	far := ansi.Strip(joinedDemo(o))
	if utc == far {
		t.Fatal("a nine hour shift of the zone changed nothing: clock times ignore the zone")
	}
}

func TestSettingsFooterShowsTheGivenPathNotTheComputers(t *testing.T) {
	out := ansi.Strip(joinedDemo(demoOpts("settings", "", 150, 40, false)))
	if !strings.Contains(out, `saved in ~\AppData\Roaming\limitly\config.json`) {
		t.Fatalf("the fixed path is not in the Settings footer:\n%s", out)
	}
}

func TestDemoFrameHasNoVersionWhenNoneIsGiven(t *testing.T) {
	lines, _ := DemoFrame(demoOpts("usage", "", 90, 32, false))
	head := ansi.Strip(lines[0])
	if strings.Contains(head, "dev") || strings.Contains(head, "v0") {
		t.Fatalf("an empty version must show nothing in the header: %q", head)
	}
}

func TestDemoFrameExportsTheClickableRegions(t *testing.T) {
	_, regions := DemoFrame(demoOpts("usage", "", 90, 32, false))
	tabs := map[int]bool{}
	for _, r := range regions {
		if r.Kind == "tab" {
			tabs[r.Arg] = true
			if r.Y != 0 || r.X1 <= r.X0 {
				t.Errorf("a tab region is not on the header row: %+v", r)
			}
		}
	}
	if len(tabs) != int(numTabs) {
		t.Errorf("tab regions for %d tabs, want %d", len(tabs), numTabs)
	}
	_, regions = DemoFrame(demoOpts("history", "30d", 90, 32, false))
	n := 0
	for _, r := range regions {
		if r.Kind == "range" {
			n++
		}
	}
	if n != len(histRanges) {
		t.Errorf("%d range regions on History, want %d", n, len(histRanges))
	}
	kinds := map[string]bool{}
	_, regions = DemoFrame(demoOpts("usage", "", 90, 32, false))
	for _, r := range regions {
		kinds[r.Kind] = true
	}
	for _, want := range []string{"tab", "display", "refresh"} {
		if !kinds[want] {
			t.Errorf("no %q region on the header (got %v)", want, kinds)
		}
	}
}

// Every line of a card, from its top border to its bottom border, is exactly as wide as the others:
// the website draws these frames on a character grid, so a line that is one cell off would show.
func TestEveryCardLineHasTheSameWidth(t *testing.T) {
	for _, tab := range []string{"usage", "tokens", "history"} {
		for _, w := range []int{90, 64, 44} {
			lines, _ := DemoFrame(demoOpts(tab, "7d", w, 40, false))
			want := -1
			for i, l := range lines {
				p := ansi.Strip(l)
				if !(strings.HasPrefix(p, " │") || strings.HasPrefix(p, " ╭") || strings.HasPrefix(p, " ╰")) {
					continue
				}
				p = strings.TrimRight(p, " ▐")
				got := ansi.StringWidth(p)
				if want < 0 {
					want = got
				}
				if got != want {
					t.Fatalf("%s at %d columns: line %d is %d wide, the card is %d:\n%q", tab, w, i+1, got, want, p)
				}
			}
			if want < 0 {
				t.Fatalf("%s at %d columns: no card lines found", tab, w)
			}
		}
	}
}
