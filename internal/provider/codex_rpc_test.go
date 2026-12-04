package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestMain lets the test binary impersonate `codex app-server` and `copilot --headless`.
func TestMain(m *testing.M) {
	if mode := os.Getenv("FAKE_COPILOT_RPC"); mode != "" && slices.Contains(os.Args[1:], "--headless") {
		fakeCopilotServer(mode)
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "app-server" {
		switch os.Getenv("FAKE_CODEX") {
		case "ok":
			fakeCodexServer()
			os.Exit(0)
		case "fail":
			fmt.Fprintln(os.Stderr, "not logged in")
			os.Exit(1)
		}
	}
	os.Exit(m.Run())
}

func fakeCodexServer() {
	fmt.Println(`{"method":"remoteControl/status/changed","params":{"status":"disabled"}}`) // noise first
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var req struct {
			ID     *int64 `json:"id"`
			Method string `json:"method"`
		}
		if json.Unmarshal(sc.Bytes(), &req) != nil || req.ID == nil {
			continue
		}
		switch req.Method {
		case "initialize":
			fmt.Printf(`{"id":%d,"result":{"userAgent":"fake"}}`+"\n", *req.ID)
		case "account/rateLimits/read":
			fmt.Println(`{"method":"account/updated","params":{}}`)
			fmt.Printf(`{"id":%d,"result":%s}`+"\n", *req.ID, codexMonthly)
		}
	}
}

func TestCodexAppServerRoundTrip(t *testing.T) {
	t.Setenv("FAKE_CODEX", "ok")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	snap, err := fetchCodexAppServer(ctx, os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if snap.Plan != "Go" || len(snap.Meters) != 1 || snap.Meters[0].UsedPct != 35 || snap.Source != "codex app-server" {
		t.Fatalf("snapshot = %+v", snap)
	}
}

func TestCodexFallsBackToRolloutWhenServerFails(t *testing.T) {
	t.Setenv("FAKE_CODEX", "fail")
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	day := filepath.Join(dir, "sessions", "2026", "12", "01")
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"timestamp":"2026-12-01T10:06:00.000Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":31.0,"window_minutes":43200,"resets_at":1798708770},"secondary":null,"plan_type":"go"}}}` + "\n"
	if err := os.WriteFile(filepath.Join(day, "rollout-x.jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	snap, err := (&Codex{}).Fetch(ctx, os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if snap.Meters[0].UsedPct != 31 || !strings.Contains(snap.Warning, "live query failed") {
		t.Fatalf("expected the rollout fallback with a warning, got %+v", snap)
	}
}

func TestCodexFailsWithoutAnyData(t *testing.T) {
	t.Setenv("FAKE_CODEX", "fail")
	t.Setenv("CODEX_HOME", t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := (&Codex{}).Fetch(ctx, os.Args[0]); err == nil {
		t.Fatal("expected an error when both sources fail")
	}
}
