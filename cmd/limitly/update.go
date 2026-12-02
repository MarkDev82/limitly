package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/MarkDev82/limitly/internal/config"
	"github.com/MarkDev82/limitly/internal/safetext"
	"github.com/MarkDev82/limitly/internal/update"
	"github.com/MarkDev82/limitly/internal/usage"
)

// newUpdateClient is replaced by tests.
var newUpdateClient = func() *update.Client { return update.New(version) }

// runUpdate implements `limitly update [--check] [--version vX.Y.Z]`. It is an explicit
// command, so it ignores LIMITLY_NO_UPDATE_CHECK and the "off" mode.
func runUpdate(args []string) int {
	check, want := false, ""
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--check":
			check = true
		case a == "--version" && i+1 < len(args):
			i++
			want = args[i]
		case strings.HasPrefix(a, "--version="):
			want = strings.TrimPrefix(a, "--version=")
		default:
			fmt.Fprintf(os.Stderr, "limitly update: unknown argument %q\n", a)
			return 2
		}
	}
	if want != "" && !update.ValidTag(want) {
		fmt.Fprintf(os.Stderr, "limitly update: %q is not a release tag like v0.5.0\n", want)
		return 2
	}
	c := newUpdateClient()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	fmt.Println("limitly", version)

	tag := want
	if tag == "" {
		st, err := c.Check(ctx, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, "limitly: could not look up the latest release:", safetext.Clean(err.Error(), 120))
			return 1
		}
		tag = st.Latest
		fmt.Println("latest ", tag)
		if !update.IsRelease(version) {
			fmt.Println("this is a development build: it is not updated automatically.")
			return 1
		}
		if !update.Newer(version, tag) {
			fmt.Printf("limitly %s is up to date.\n", version)
			return 0
		}
		if check {
			fmt.Printf("update available: %s (you have %s)\n", tag, version)
			return 10
		}
	} else if check {
		fmt.Println("--check and --version cannot be combined")
		return 2
	}
	if ok, why := c.CanSelfUpdate(); !ok {
		fmt.Fprintln(os.Stderr, "limitly: this copy cannot update itself:", why)
		return 1
	}
	if want != "" && update.Newer(tag, version) {
		fmt.Printf("downgrading from %s to %s\n", version, tag)
	}
	fmt.Printf("Downloading %s...\n", update.AssetName(tag, goosName(), goarchName()))
	res, err := c.Install(ctx, tag, update.Options{AllowDowngrade: want != ""})
	switch {
	case err == nil && res.Already:
		fmt.Printf("limitly %s is already installed.\n", res.Tag)
		return 0
	case err == nil:
		fmt.Println("Checksum OK.")
		fmt.Printf("Updated to %s. Open panels keep running the old version until you restart them.\n", res.Tag)
		return 0
	case errors.Is(err, update.ErrBusy):
		fmt.Fprintln(os.Stderr, "limitly: another limitly is updating right now; try again in a minute.")
		return 1
	default:
		fmt.Fprintln(os.Stderr, "limitly: update failed:", safetext.Clean(err.Error(), 300))
		return 1
	}
}

// doctorUpdate prints the updater's state without touching the network.
func doctorUpdate(cfg *config.Config) {
	c := newUpdateClient()
	ok, why := c.CanSelfUpdate()
	line := fmt.Sprintf("  update: mode %s", cfg.UpdateMode)
	if ok {
		line += fmt.Sprintf(" · %s can update itself (%s)", version, update.ExePath())
	} else {
		line += " · cannot update itself: " + why
	}
	fmt.Println(line)
	st := update.ReadState()
	switch {
	case st.LastError != "":
		fmt.Printf("          last check failed %s: %s\n", usage.Ago(time.Since(st.ErrorAt)), safetext.Clean(st.LastError, 120))
	case !st.CheckedAt.IsZero():
		note := "up to date"
		if update.Newer(version, st.Latest) {
			note = "update available"
		}
		fmt.Printf("          last check %s -> latest %s (%s)\n", usage.Ago(time.Since(st.CheckedAt)), st.Latest, note)
	default:
		fmt.Println("          never checked")
	}
	if update.Disabled() {
		fmt.Println("          LIMITLY_NO_UPDATE_CHECK is set: no automatic checks")
	}
	if update.BaseOverrideIgnored() {
		fmt.Println("          LIMITLY_UPDATE_BASE ignored: it must point to localhost")
	}
}
