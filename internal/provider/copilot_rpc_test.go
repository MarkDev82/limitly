package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/MarkDev82/limitly/internal/usage"
)

const copilotFixtureRefresh = `{"snapshots":{"premium_interactions":{"isUnlimitedEntitlement":false,"entitlementRequests":200,"usedRequests":0,"usageAllowedWithExhaustedQuota":false,"overage":0,"overageAllowedWithExhaustedQuota":false,"remainingPercentage":99.8,"resetDateEpochMs":1798761600000.0,"hasQuota":true,"tokenBasedBilling":true,"overageEntitlement":0}},"isFreeUser":false,"isTbbUser":true,"planTier":"edu","premiumRequestsBillable":false,"modelCostColumnVisible":false,"delegateAvailable":true,"canSignupForCopilotFree":false,"dynamicWorkflowsEnabled":true,"dynamicWorkflowsUiVisible":false,"providerQuotas":[{"provider":{"id":"copilot","label":"GitHub Copilot","kind":"copilot"},"quotaId":"premium_interactions","unit":"ai_credits","accessState":"allowed","capacityState":"available","observationKind":"account_snapshot","quantityKind":"authoritative_budget","acquisitionStatus":"succeeded","observedAt":"2026-12-04T08:11:23.920Z","budgetMetadata":{"unlimited":false,"entitlement":200,"consumed":0,"remainingPercentage":99.8,"usageAllowedWhenExhausted":false,"overage":0,"overageAllowedWhenExhausted":false,"resetAtEpochMs":1798761600000.0,"tokenBasedBilling":true,"overageLimit":0},"compatibilityKey":"premium_interactions","hasQuota":true,"entitledQuantity":200,"availableQuantity":200}]}`

func fakeCopilotServer(mode string) {
	if filepath.Base(os.Getenv("COPILOT_HOME")) != "copilot-home" {
		os.Exit(3)
	}
	br := bufio.NewReader(os.Stdin)
	for {
		body, err := readCopilotFrame(br)
		if err != nil {
			return
		}
		var req struct {
			ID     *int64 `json:"id"`
			Method string `json:"method"`
		}
		if json.Unmarshal(body, &req) != nil || req.ID == nil {
			continue
		}
		reply := func(payload string) {
			_ = writeCopilotFrame(os.Stdout, []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,%s}`, *req.ID, payload)))
		}
		if mode == "ok" {
			_ = writeCopilotFrame(os.Stdout, []byte(`{"jsonrpc":"2.0","method":"session.lifecycle","params":{}}`))
		}
		switch mode {
		case "ok":
			switch req.Method {
			case "account.getCurrentAuth":
				reply(`"result":{"authInfo":{"type":"user","host":"https://github.com","login":"someone","copilotUser":{}}}`)
			case "session.create":
				reply(`"result":{"sessionId":"s1"}`)
			case "session.quota.refresh":
				reply(`"result":` + copilotFixtureRefresh)
			default:
				reply(`"error":{"code":-32601,"message":"method not found"}`)
			}
		case "loggedout":
			switch req.Method {
			case "account.getCurrentAuth":
				reply(`"result":{}`)
			default:
				reply(`"error":{"code":-32601,"message":"method not found"}`)
			}
		case "old":
			switch req.Method {
			case "account.getCurrentAuth", "session.create":
				reply(`"error":{"code":-32601,"message":"method not found"}`)
			case "account.getQuota":
				nowStr := time.Now().UTC().Format(time.RFC3339)
				reply(fmt.Sprintf(`"result":{"quotaSnapshots":{"premium_interactions":{"isUnlimitedEntitlement":false,"entitlementRequests":300,"usedRequests":120,"remainingPercentage":60,"resetDate":%q},"chat":{"isUnlimitedEntitlement":true,"entitlementRequests":0,"usedRequests":0,"remainingPercentage":100,"resetDate":%q}}}`, nowStr, nowStr))
			default:
				reply(`"error":{"code":-32601,"message":"method not found"}`)
			}
		}
	}
}

func fetchFakeCopilot(t *testing.T, mode string) (usage.Snapshot, error) {
	t.Helper()
	t.Setenv("FAKE_COPILOT_RPC", mode)
	t.Setenv("LIMITLY_HOME", t.TempDir())
	t.Setenv("COPILOT_HOME", t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return (&Copilot{}).Fetch(ctx, os.Args[0])
}

func TestCopilotHeadlessRoundTripOK(t *testing.T) {
	s, err := fetchFakeCopilot(t, "ok")
	if err != nil {
		t.Fatal(err)
	}
	if s.Status != usage.StatusOK || s.Plan != "Education" || s.Source != "copilot --headless" {
		t.Fatalf("snapshot = %+v", s)
	}
	if len(s.Meters) != 1 || s.Meters[0].ID != "plan" || math.Abs(s.Meters[0].UsedPct-0.2) > 1e-6 {
		t.Fatalf("meters = %+v", s.Meters)
	}
	wantReset := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if s.Meters[0].ResetsAt == nil || !s.Meters[0].ResetsAt.Equal(wantReset) {
		t.Errorf("resetsAt = %v, want %v", s.Meters[0].ResetsAt, wantReset)
	}
	if len(s.Details) != 1 || s.Details[0].Label != "AI credits" || s.Details[0].Value != "0.4 / 200" {
		t.Errorf("details = %+v", s.Details)
	}
}

func TestCopilotHeadlessLoggedOut(t *testing.T) {
	s, err := fetchFakeCopilot(t, "loggedout")
	if err != nil {
		t.Fatal(err)
	}
	if s.Status != usage.StatusLoggedOut || s.Message == "" {
		t.Fatalf("snapshot = %+v", s)
	}
}

func TestCopilotHeadlessOldFallback(t *testing.T) {
	s, err := fetchFakeCopilot(t, "old")
	if err != nil {
		t.Fatal(err)
	}
	if s.Status != usage.StatusOK || s.Plan != "" {
		t.Fatalf("snapshot = %+v", s)
	}
	if len(s.Meters) != 1 || s.Meters[0].ID != "plan" || s.Meters[0].UsedPct != 40 || s.Meters[0].ResetsAt != nil {
		t.Fatalf("meters = %+v", s.Meters)
	}
}

func TestCopilotMetersUnit(t *testing.T) {
	now := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)

	// Unlimited-only -> 0 meters, unlimited > 0
	ms, _, _, unl := copilotMeters(copilotQuotaProjection{
		PlanTier: "pro",
		Snapshots: map[string]copilotQuotaSnapshot{
			"chat":        {IsUnlimitedEntitlement: true},
			"completions": {IsUnlimitedEntitlement: true},
		},
	}, now)
	if len(ms) != 0 || unl == 0 {
		t.Fatalf("unlimited-only: ms=%+v unl=%d", ms, unl)
	}

	// Free plan with only chat -> "Chat"
	rem := 75.0
	ms, _, plan, _ := copilotMeters(copilotQuotaProjection{
		PlanTier: "free",
		Snapshots: map[string]copilotQuotaSnapshot{
			"chat": {EntitlementRequests: 200, RemainingPercentage: &rem},
		},
	}, now)
	if plan != "Free" || len(ms) != 1 || ms[0].Label != "Chat" || ms[0].UsedPct != 25 {
		t.Fatalf("free chat: plan=%q ms=%+v", plan, ms)
	}
}

func TestReadCopilotFrameConcatenatedAndLowercaseHeader(t *testing.T) {
	p1 := `{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`
	p2 := `{"jsonrpc":"2.0","id":2,"result":{"n":42}}`
	stream := fmt.Sprintf("content-length: %d\r\nX-Extra: ignored\r\n\r\n%sContent-Length: %d\r\n\r\n%s",
		len(p1), p1, len(p2), p2)
	br := bufio.NewReader(strings.NewReader(stream))
	got1, err := readCopilotFrame(br)
	if err != nil || string(got1) != p1 {
		t.Fatalf("frame 1 = %q, err=%v", got1, err)
	}
	got2, err := readCopilotFrame(br)
	if err != nil || string(got2) != p2 {
		t.Fatalf("frame 2 = %q, err=%v", got2, err)
	}
}

func TestCopilotDetectSkipsShim(t *testing.T) {
	tmp := t.TempDir()
	shimDir := filepath.Join(tmp, "Microsoft VS Code", "bin", "copilot-shim")
	realDir := filepath.Join(tmp, "real-bin")
	if err := os.MkdirAll(shimDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	binName := "copilot"
	if runtime.GOOS == "windows" {
		binName = "copilot.exe"
	}
	shimBin := filepath.Join(shimDir, binName)
	realBin := filepath.Join(realDir, binName)
	if err := os.WriteFile(shimBin, []byte("shim"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(realBin, []byte("real"), 0o755); err != nil {
		t.Fatal(err)
	}

	empty := t.TempDir()
	t.Setenv("LIMITLY_COPILOT", "")
	t.Setenv("LOCALAPPDATA", empty)
	t.Setenv("APPDATA", empty)
	t.Setenv("USERPROFILE", empty)
	t.Setenv("HOME", empty)

	c := &Copilot{}

	t.Setenv("PATH", shimDir+string(os.PathListSeparator)+realDir)
	got, ok := c.Detect()
	if !ok || got != realBin {
		t.Fatalf("Detect() = %q, %v; want %q", got, ok, realBin)
	}

	t.Setenv("PATH", shimDir)
	if got, ok := c.Detect(); ok {
		t.Fatalf("Detect() with only shim = %q, %v; want false", got, ok)
	}
}
