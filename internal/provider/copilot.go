package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/MarkDev82/clean_usage/internal/config"
	"github.com/MarkDev82/clean_usage/internal/usage"
)

// Copilot reads the GitHub Copilot plan usage (account-wide, so it includes
// Visual Studio Code and every other client) from the Copilot CLI.
//
// Unlike the other tools, Copilot CLI has no command that prints the plan's
// usage: `-p "/usage"` is sent to the model, and ACP only reports the session.
// The plan lives only in the interactive `/usage` screen. So the CLI is run in a
// hidden pseudo-terminal, `/usage` is typed, and the screen is read. To keep that
// away from the user's own Copilot home (sessions, history, logs) it runs with a
// private COPILOT_HOME that only gets the login names, never a credential.
type Copilot struct{}

func (*Copilot) ID() string     { return "copilot" }
func (*Copilot) Name() string   { return "GitHub Copilot" }
func (*Copilot) Accent() string { return "#F0489E" }

// MinInterval: starting the Copilot TUI is heavy (~12 s), and the plan moves slowly.
func (*Copilot) MinInterval() time.Duration { return 10 * time.Minute }

func (*Copilot) Detect() (string, bool) {
	if !ptySupported {
		return "", false
	}
	h := homeDir()
	// prefer the real binary over the VS Code shim that PATH finds first
	for _, p := range []string{
		os.Getenv("CLEANUSAGE_COPILOT"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "GitHubCopilotCLI", exeName("copilot")),
		filepath.Join(h, ".local", "bin", exeName("copilot")),
	} {
		if p != "" && fileExists(p) {
			return p, true
		}
	}
	return findBinary("CLEANUSAGE_COPILOT", []string{"copilot"}, nil)
}

var errCopilotLoggedOut = errors.New("copilot is not signed in")

func (c *Copilot) Fetch(ctx context.Context, bin string) (usage.Snapshot, error) {
	now := time.Now()
	snap := usage.Snapshot{Provider: c.ID(), FetchedAt: now, Source: "copilot /usage"}
	if runtime.GOOS != "windows" {
		return snap, errors.New("reading Copilot usage needs Windows for now")
	}
	home, err := copilotPrivateHome()
	if err != nil {
		return snap, err
	}
	screen, err := copilotUsageScreen(ctx, bin, home, workDir())
	if errors.Is(err, errCopilotLoggedOut) {
		snap.Status = usage.StatusLoggedOut
		snap.Message = "Not signed in. Run `copilot login`."
		return snap, nil
	}
	if err != nil {
		return snap, fmt.Errorf("copilot /usage: %w", err)
	}
	meters, details, perr := parseCopilotUsage(screen, now)
	if perr != nil {
		return snap, perr
	}
	snap.Status, snap.Meters, snap.Details = usage.StatusOK, meters, details
	return snap, nil
}

// ---- private COPILOT_HOME --------------------------------------------------

func copilotRealHome() string {
	if v := os.Getenv("COPILOT_HOME"); v != "" {
		return v
	}
	return filepath.Join(homeDir(), ".copilot")
}

// copilotPrivateHome prepares a COPILOT_HOME owned by cleanusage. Only the
// login names (host and login, no secret: the token is in the OS credential
// store) are copied from the real config, so the CLI knows who is signed in.
// Sessions and logs from earlier runs are removed, so nothing piles up.
func copilotPrivateHome() (string, error) {
	home := filepath.Join(config.CacheDir(), "copilot-home")
	_ = os.RemoveAll(filepath.Join(home, "session-state"))
	_ = os.RemoveAll(filepath.Join(home, "logs"))
	if err := os.MkdirAll(home, 0o755); err != nil {
		return "", err
	}
	seed := map[string]any{}
	if b, err := os.ReadFile(filepath.Join(copilotRealHome(), "config.json")); err == nil {
		var all map[string]json.RawMessage
		if json.Unmarshal(stripLineComments(b), &all) == nil {
			for _, k := range []string{"loggedInUsers", "lastLoggedInUser", "logged_in_users", "last_logged_in_user"} {
				if v, ok := all[k]; ok {
					seed[k] = v
				}
			}
		}
	}
	b, _ := json.Marshal(seed)
	return home, os.WriteFile(filepath.Join(home, "config.json"), b, 0o600)
}

// stripLineComments drops whole-line // comments (Copilot's config starts with some).
func stripLineComments(b []byte) []byte {
	var out []string
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		if !strings.HasPrefix(strings.TrimSpace(sc.Text()), "//") {
			out = append(out, sc.Text())
		}
	}
	return []byte(strings.Join(out, "\n"))
}

// ---- parsing the /usage screen ---------------------------------------------

var (
	reCopilotRow   = regexp.MustCompile(`^\s*([A-Za-z][A-Za-z ]*?)\s{2,}\S*\s*(\d+(?:\.\d+)?)%\s+used\s*(?:[•·|-]\s*(.+?))?\s*$`)
	reCopilotAIC   = regexp.MustCompile(`^\s*(\d+(?:\.\d+)?)\s*/\s*(\d+(?:\.\d+)?)\s*AIC\b`)
	reCopilotUnit  = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(days?|d|hours?|hrs?|h|minutes?|mins?|m)\b`)
	reCopilotReset = regexp.MustCompile(`(?i)^resets?\s+(?:in\s+)?`)
)

// parseCopilotUsage reads the block that follows "Active account/provider usage":
//
//	Plan       ■■■■■■■■■■■■■■■■■■■■ 0% used • resets in 29 days
//	           0 / 200 AIC
//
// Plans with rate limits add Session and Weekly rows of the same shape.
func parseCopilotUsage(screen string, now time.Time) ([]usage.Meter, []usage.Detail, error) {
	lines := strings.Split(screen, "\n")
	start := -1
	for i, l := range lines {
		if strings.Contains(l, "Active account/provider usage") {
			start = i + 1
		}
	}
	if start < 0 {
		return nil, nil, errors.New("the /usage screen has no plan section")
	}
	var meters []usage.Meter
	var details []usage.Detail
	for _, raw := range lines[start:] {
		l := strings.TrimRight(raw, " ")
		if m := reCopilotRow.FindStringSubmatch(l); m != nil {
			pct, _ := strconv.ParseFloat(m[2], 64)
			label := strings.TrimSpace(m[1])
			mt := usage.Meter{ID: usage.Slug(label), Label: label, UsedPct: pct}
			switch strings.ToLower(label) {
			case "weekly":
				mt.WindowMins = 10080
			case "plan":
				mt.Label = "Plan (AI credits)"
			}
			if m[3] != "" {
				if t, ok := parseCopilotReset(m[3], now); ok {
					mt.ResetsAt = &t
				} else {
					mt.Note = strings.TrimSpace(m[3])
				}
			}
			meters = append(meters, mt)
			continue
		}
		if m := reCopilotAIC.FindStringSubmatch(l); m != nil {
			details = append(details, usage.Detail{Label: "AI credits", Value: m[1] + " / " + m[2]})
		}
	}
	if len(meters) == 0 {
		return nil, nil, errors.New("no usage rows found in the /usage screen")
	}
	return meters, details, nil
}

// parseCopilotReset understands "resets in 29 days", "in 3h 20m", "in 5 hours"
// and, failing that, the date forms Claude's parser knows.
func parseCopilotReset(s string, now time.Time) (time.Time, bool) {
	s = strings.TrimSpace(reCopilotReset.ReplaceAllString(strings.TrimSpace(s), ""))
	var d time.Duration
	found := false
	for _, m := range reCopilotUnit.FindAllStringSubmatch(s, -1) {
		n, _ := strconv.ParseFloat(m[1], 64)
		switch strings.ToLower(m[2])[0] {
		case 'd':
			d += time.Duration(n * float64(24*time.Hour))
		case 'h':
			d += time.Duration(n * float64(time.Hour))
		case 'm':
			d += time.Duration(n * float64(time.Minute))
		}
		found = true
	}
	if found {
		return now.Add(d), true
	}
	return parseClaudeReset(s, now)
}
