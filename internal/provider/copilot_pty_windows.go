//go:build windows

package provider

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/UserExistsError/conpty"
	"github.com/charmbracelet/x/vt"
)

const ptySupported = true

// copilotLoginWait is how long the CLI gets to show its prompt before a login
// request on screen is taken to mean "not signed in" (a variable for tests).
var copilotLoginWait = 25 * time.Second

// copilotUsageScreen runs the Copilot CLI in a hidden pseudo-console, confirms
// the folder-trust question for this session only, types /usage and returns the
// screen once the plan section is drawn.
func copilotUsageScreen(ctx context.Context, bin, home, workdir string) (string, error) {
	const w, h = 130, 50
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	env := append(os.Environ(), "COPILOT_HOME="+home, "NO_COLOR=1")
	cp, err := conpty.Start(`"`+bin+`"`, conpty.ConPtyDimensions(w, h), conpty.ConPtyWorkDir(workdir), conpty.ConPtyEnv(env))
	if err != nil {
		return "", err
	}
	defer func() {
		_ = cp.Close()
		// make sure nothing outlives us: closing the console ends the child, wait briefly
		wctx, c := context.WithTimeout(context.Background(), 3*time.Second)
		_, _ = cp.Wait(wctx)
		c()
	}()

	emu := vt.NewEmulator(w, h)
	var mu sync.Mutex
	go func() {
		buf := make([]byte, 16384)
		for {
			n, err := cp.Read(buf)
			if n > 0 {
				mu.Lock()
				_, _ = emu.Write(buf[:n])
				mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	go func() { // answers to terminal queries (cursor position, device attributes...)
		buf := make([]byte, 1024)
		for {
			n, err := emu.Read(buf)
			if n > 0 {
				_, _ = cp.Write(buf[:n])
			}
			if err != nil {
				return
			}
		}
	}()
	screen := func() string { mu.Lock(); defer mu.Unlock(); return emu.String() }

	started := time.Now()
	trustSent, typed := false, false
	var typedAt time.Time
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return "", errors.New("timed out waiting for the Copilot /usage screen")
			}
			return "", ctx.Err()
		case <-tick.C:
		}
		s := screen()
		switch {
		case strings.Contains(s, "Active account/provider usage") && strings.Contains(s, "% used"):
			time.Sleep(300 * time.Millisecond) // let the last rows finish drawing
			return screen(), nil
		case !trustSent && strings.Contains(s, "Confirm folder trust"):
			trustSent = true
			_, _ = cp.Write([]byte("\r")) // option 1: "Yes" for this session only, nothing is remembered
		case !typed && copilotReady(s):
			typed, typedAt = true, time.Now()
			_, _ = cp.Write([]byte("/usage"))
			time.Sleep(400 * time.Millisecond)
			_, _ = cp.Write([]byte("\r"))
		case !typed && time.Since(started) > copilotLoginWait && copilotNeedsLogin(s):
			return "", errCopilotLoggedOut
		case typed && time.Since(typedAt) > 20*time.Second:
			if copilotNeedsLogin(s) {
				return "", errCopilotLoggedOut
			}
			return "", errors.New("the /usage screen never showed the plan section")
		}
	}
}

// copilotReady: the input prompt is on screen and no dialog is covering it.
func copilotReady(s string) bool {
	return strings.Contains(s, "/ commands") && !strings.Contains(s, "Confirm folder trust")
}

func copilotNeedsLogin(s string) bool {
	l := strings.ToLower(s)
	return strings.Contains(l, "copilot login") || strings.Contains(l, "/login") || strings.Contains(l, "not logged in") || strings.Contains(l, "sign in")
}
