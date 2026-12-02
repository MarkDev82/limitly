// Command limitly is a terminal dashboard for the usage limits of your AI
// coding CLIs (Claude Code, Codex, Antigravity).
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"time"

	"github.com/MarkDev82/limitly/internal/config"
	"github.com/MarkDev82/limitly/internal/engine"
	"github.com/MarkDev82/limitly/internal/update"
	"github.com/MarkDev82/limitly/internal/usage"
)

// version is overridden at build time: -ldflags "-X main.version=v0.1.0".
// Builds made with `go install ...@vX.Y.Z` report the module version instead.
var version = "dev"

func resolveVersion() string {
	if version != "dev" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" && !strings.HasSuffix(bi.Main.Version, "+dirty") {
		return bi.Main.Version
	}
	return version
}

const helpText = `limitly - know your limits: the usage limits of your AI coding CLIs in one terminal panel

Usage:
  limitly                 open the interactive panel
  limitly --json          fetch fresh data and print it as JSON
  limitly --json --cached print the cached data as JSON (instant)
  limitly --once          print a one-shot text summary
  limitly update          install the newest release (--check: only look; --version vX.Y.Z: a given one)
  limitly doctor          show what was detected and how long each source takes
  limitly config          print the path of the settings file
  limitly render --demo   draw one frame with sample data (add: 100x30, usage|tokens|history|settings, 24h|7d|30d|90d, --color)
  limitly --version       print the version

Keys inside the panel:
  tab / shift+tab / left / right   switch section      r   refresh now
  up / down / j / k                move / scroll        q   quit
  enter / space                    toggle a setting     mouse: click tabs and settings, wheel scrolls
`

func main() {
	version = resolveVersion()
	update.Cleanup(update.ExePath())
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	cmd := ""
	var flags []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
		} else if cmd == "" {
			cmd = a
		}
	}
	has := func(names ...string) bool {
		for _, f := range flags {
			for _, n := range names {
				if f == n {
					return true
				}
			}
		}
		return false
	}

	// `update` parses its own flags (it has a --version of its own), so it goes first.
	if cmd == "update" {
		return runUpdate(args[indexOf(args, "update")+1:])
	}

	switch {
	case has("-h", "--help") || cmd == "help":
		fmt.Print(helpText)
		return 0
	case has("-v", "--version", "-version") || cmd == "version":
		fmt.Println("limitly", version)
		return 0
	case cmd == "config":
		fmt.Println(config.Path())
		return 0
	case cmd == "doctor":
		return runDoctor()
	case cmd == "render": // undocumented: one frame from cached data
		return runRender(args[1:])
	case has("--json") || cmd == "json":
		return runJSON(has("--cached"))
	case has("--once") || cmd == "once":
		return runOnce()
	case cmd == "":
		return runTUI()
	default:
		fmt.Fprintf(os.Stderr, "limitly: unknown command %q\n\n%s", cmd, helpText)
		return 2
	}
}

func indexOf(args []string, s string) int {
	for i, a := range args {
		if a == s {
			return i
		}
	}
	return -1
}

func fetchContext() (context.Context, context.CancelFunc) {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	ctx, cancel2 := context.WithTimeout(ctx, 90*time.Second)
	return ctx, func() { cancel2(); cancel() }
}

func runJSON(cached bool) int {
	ds := engine.DetectAll()
	var snaps []usage.Snapshot
	if cached {
		snaps = engine.Cached(ds)
	} else {
		ctx, cancel := fetchContext()
		defer cancel()
		var found []engine.Detected
		for _, d := range ds {
			if d.Found {
				found = append(found, d)
			}
		}
		snaps = engine.FetchAll(ctx, found)
		recordHistory(snaps)
	}
	doc := struct {
		GeneratedAt time.Time        `json:"generatedAt"`
		Version     string           `json:"version"`
		Providers   []usage.Snapshot `json:"providers"`
	}{time.Now(), version, snaps}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		fmt.Fprintln(os.Stderr, "limitly:", err)
		return 1
	}
	return 0
}
