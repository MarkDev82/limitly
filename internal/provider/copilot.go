package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/MarkDev82/limitly/internal/config"
	"github.com/MarkDev82/limitly/internal/usage"
)

// Copilot reads the GitHub Copilot plan usage (account-wide, so it includes
// Visual Studio Code and every other client) from the Copilot CLI's own
// headless JSON-RPC server (`copilot --headless --stdio`, the interface the
// Copilot SDK uses). Child processes run hidden like every other provider, no
// prompt is sent and no model is called. To keep limitly away from the user's
// own Copilot home (sessions, history, logs) it runs with a private
// COPILOT_HOME that only gets the login names, never a credential.
type Copilot struct{}

func (*Copilot) ID() string     { return "copilot" }
func (*Copilot) Name() string   { return "GitHub Copilot" }
func (*Copilot) Accent() string { return "#F0489E" }

// MinInterval: starting the Copilot CLI runtime takes ~1-2 s, and the plan moves slowly.
func (*Copilot) MinInterval() time.Duration { return 10 * time.Minute }

func (*Copilot) Detect() (string, bool) {
	var candidates []string
	if v := os.Getenv("LIMITLY_COPILOT"); v != "" {
		candidates = append(candidates, v)
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		candidates = append(candidates, filepath.Join(local, "GitHubCopilotCLI", exeName("copilot")))
	}
	if h := homeDir(); h != "" {
		candidates = append(candidates, filepath.Join(h, ".local", "bin", exeName("copilot")))
	}
	if runtime.GOOS == "windows" {
		if app := os.Getenv("APPDATA"); app != "" {
			candidates = append(candidates, filepath.Join(app, "npm", "copilot.cmd"))
		}
	}
	for _, p := range candidates {
		if fileExists(p) {
			return p, true
		}
	}
	return copilotOnPath()
}

func copilotOnPath() (string, bool) {
	names := []string{"copilot"}
	if runtime.GOOS == "windows" {
		names = []string{"copilot.exe", "copilot.cmd", "copilot.bat"}
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" || strings.Contains(strings.ToLower(dir), "copilot-shim") {
			continue
		}
		for _, name := range names {
			p := filepath.Join(dir, name)
			if fileExists(p) {
				return p, true
			}
		}
	}
	return "", false
}

var errCopilotLoggedOut = errors.New("copilot is not signed in")

func (c *Copilot) Fetch(ctx context.Context, bin string) (usage.Snapshot, error) {
	now := time.Now()
	snap := usage.Snapshot{Provider: c.ID(), FetchedAt: now, Source: "copilot --headless"}
	home, err := copilotPrivateHome()
	if err != nil {
		return snap, err
	}
	proj, err := copilotQuota(ctx, bin, home)
	if errors.Is(err, errCopilotLoggedOut) {
		snap.Status = usage.StatusLoggedOut
		snap.Message = "Not signed in. Run `copilot login`."
		return snap, nil
	}
	if err != nil {
		return snap, fmt.Errorf("copilot quota: %w", err)
	}
	meters, details, plan, unlimited := copilotMeters(proj, now)
	if len(meters) == 0 {
		if unlimited > 0 {
			snap.Status = usage.StatusNoLimits
			snap.Plan = plan
			snap.Message = "Unlimited plan: no limits to show."
			return snap, nil
		}
		return snap, errors.New("the Copilot quota had no usable snapshots")
	}
	snap.Status, snap.Plan, snap.Meters, snap.Details = usage.StatusOK, plan, meters, details
	return snap, nil
}

// ---- private COPILOT_HOME --------------------------------------------------

func copilotRealHome() string {
	if v := os.Getenv("COPILOT_HOME"); v != "" {
		return v
	}
	return filepath.Join(homeDir(), ".copilot")
}

// copilotPrivateHome prepares a COPILOT_HOME owned by limitly. Only the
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

// ---- quota projection decoding ---------------------------------------------

type copilotQuotaSnapshot struct {
	IsUnlimitedEntitlement bool     `json:"isUnlimitedEntitlement"`
	EntitlementRequests    float64  `json:"entitlementRequests"`
	UsedRequests           float64  `json:"usedRequests"`
	RemainingPercentage    *float64 `json:"remainingPercentage"`
	ResetDateEpochMs       float64  `json:"resetDateEpochMs"`
	ResetDate              string   `json:"resetDate"`
}

type copilotProviderQuota struct {
	QuotaID          string `json:"quotaId"`
	QuantityKind     string `json:"quantityKind"`
	CompatibilityKey string `json:"compatibilityKey"`
	BudgetMetadata   *struct {
		Unlimited           bool     `json:"unlimited"`
		Entitlement         float64  `json:"entitlement"`
		Consumed            float64  `json:"consumed"`
		RemainingPercentage *float64 `json:"remainingPercentage"`
		ResetAtEpochMs      float64  `json:"resetAtEpochMs"`
	} `json:"budgetMetadata"`
}

type copilotQuotaProjection struct {
	Snapshots      map[string]copilotQuotaSnapshot `json:"snapshots"`
	QuotaSnapshots map[string]copilotQuotaSnapshot `json:"quotaSnapshots"`
	ProviderQuotas []copilotProviderQuota          `json:"providerQuotas"`
	IsTbbUser      *bool                           `json:"isTbbUser"`
	PlanTier       string                          `json:"planTier"`
}

func copilotPlanName(tier string) string {
	switch strings.ToLower(strings.TrimSpace(tier)) {
	case "free":
		return "Free"
	case "edu":
		return "Education"
	case "pro":
		return "Pro"
	case "pro_plus":
		return "Pro+"
	case "business":
		return "Business"
	case "enterprise":
		return "Enterprise"
	case "access":
		return "Access"
	case "max":
		return "Max"
	default:
		return ""
	}
}

func copilotMeters(q copilotQuotaProjection, now time.Time) (meters []usage.Meter, details []usage.Detail, plan string, unlimited int) {
	plan = copilotPlanName(q.PlanTier)
	tbb := q.IsTbbUser == nil || *q.IsTbbUser

	snaps := make(map[string]copilotQuotaSnapshot, len(q.Snapshots)+len(q.QuotaSnapshots))
	if len(q.Snapshots) > 0 {
		for k, v := range q.Snapshots {
			snaps[k] = v
		}
	} else {
		for k, v := range q.QuotaSnapshots {
			snaps[k] = v
		}
	}

	var keys []string
	for _, k := range []string{"premium_interactions", "chat", "completions"} {
		if _, ok := snaps[k]; ok {
			keys = append(keys, k)
		}
	}
	var extra []string
	for k := range snaps {
		if k != "premium_interactions" && k != "chat" && k != "completions" {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	keys = append(keys, extra...)

	appendEntry := func(key string, usedPct float64, ent float64, resetMs float64, resetISO string) {
		usedPct = math.Round(clamp0100(usedPct)*100) / 100
		id, label, win := copilotMeterIdentity(key, tbb)
		mt := usage.Meter{ID: id, Label: label, UsedPct: usedPct, WindowMins: win}
		if resetMs > 0 {
			t := time.UnixMilli(int64(resetMs)).UTC()
			mt.ResetsAt = &t
		} else if resetISO != "" {
			if t, err := time.Parse(time.RFC3339Nano, resetISO); err == nil && t.After(now.Add(time.Hour)) {
				u := t.UTC()
				mt.ResetsAt = &u
			}
		}
		meters = append(meters, mt)
		if key == "premium_interactions" && ent > 0 {
			dLabel := "AI credits"
			if !tbb {
				dLabel = "Premium requests"
			}
			used := math.Round(ent*(usedPct/100)*10) / 10
			val := strconv.FormatFloat(used, 'f', -1, 64) + " / " + strconv.FormatFloat(ent, 'f', -1, 64)
			details = append(details, usage.Detail{Label: dLabel, Value: val})
		}
	}

	for _, k := range keys {
		s := snaps[k]
		if s.IsUnlimitedEntitlement {
			unlimited++
			continue
		}
		usedPct, ok := copilotUsedPct(s.RemainingPercentage, s.UsedRequests, s.EntitlementRequests)
		if !ok {
			continue
		}
		appendEntry(k, usedPct, s.EntitlementRequests, s.ResetDateEpochMs, s.ResetDate)
	}

	seen := make(map[string]bool, len(snaps))
	for k := range snaps {
		seen[k] = true
	}
	for _, pq := range q.ProviderQuotas {
		if pq.QuantityKind != "authoritative_budget" || pq.BudgetMetadata == nil {
			continue
		}
		key := pq.CompatibilityKey
		if key == "" {
			key = pq.QuotaID
		}
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		bm := pq.BudgetMetadata
		if bm.Unlimited {
			unlimited++
			continue
		}
		usedPct, ok := copilotUsedPct(bm.RemainingPercentage, bm.Consumed, bm.Entitlement)
		if !ok {
			continue
		}
		appendEntry(key, usedPct, bm.Entitlement, bm.ResetAtEpochMs, "")
	}

	return meters, details, plan, unlimited
}

func copilotUsedPct(rem *float64, used, ent float64) (float64, bool) {
	if rem != nil {
		return 100 - *rem, true
	}
	if ent > 0 {
		return 100 * used / ent, true
	}
	return 0, false
}

func copilotMeterIdentity(key string, tbb bool) (id, label string, windowMins int) {
	switch key {
	case "premium_interactions":
		if tbb {
			return "plan", "Plan (AI credits)", 0
		}
		return "plan", "Premium requests", 0
	case "chat":
		return "chat", "Chat", 0
	case "completions":
		return "completions", "Completions", 0
	default:
		win := 0
		if strings.Contains(strings.ToLower(key), "week") {
			win = 10080
		}
		return usage.Slug(key), titleCase(strings.ReplaceAll(key, "_", " ")), win
	}
}

func clamp0100(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return math.Max(0, math.Min(100, v))
}
