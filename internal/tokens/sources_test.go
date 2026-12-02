package tokens

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var ctx = context.Background()

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func appendTo(t *testing.T, path, content string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(content)
	f.Close()
	// make sure the change is visible even on file systems with coarse timestamps
	now := time.Now().Add(time.Second)
	os.Chtimes(path, now, now)
}

func total(ev []Event) Counts {
	var c Counts
	for _, e := range ev {
		c = c.Add(e.C)
	}
	return c
}

func scan(t *testing.T, s Source, since time.Time) ([]Event, ScanInfo) {
	t.Helper()
	ev, info, err := s.Scan(ctx, since)
	if err != nil {
		t.Fatal(err)
	}
	return ev, info
}

// ---- Claude -----------------------------------------------------------------

func cl(id, model, ts string, in, out, cr, cw int) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":"%s","message":{"id":"%s","model":"%s","usage":{"input_tokens":%d,"output_tokens":%d,"cache_read_input_tokens":%d,"cache_creation_input_tokens":%d}}}`+"\n",
		ts, id, model, in, out, cr, cw)
}

func TestClaudeStreamedMessagesCountOnceWithTheLargestValues(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "proj-a", "s1.jsonl"),
		cl("m1", "claude-opus-5", "2026-12-01T10:00:00.000Z", 10, 5, 100, 20)+
			cl("m1", "claude-opus-5", "2026-12-01T10:00:01.000Z", 10, 80, 100, 20)+ // output grew
			cl("m1", "claude-opus-5", "2026-12-01T10:00:02.000Z", 10, 60, 100, 20)+ // and one repeat is lower
			cl("m2", "claude-sonnet-5-5", "2026-12-01T11:00:00.000Z", 1, 2, 3, 4))
	ev, _ := scan(t, NewClaude(root), time.Time{})
	if len(ev) != 2 {
		t.Fatalf("%d events, want 2: %+v", len(ev), ev)
	}
	if got := total(ev); got != (Counts{In: 11, Out: 82, CR: 103, CW: 24, N: 2}) {
		t.Fatalf("total %+v", got)
	}
	if !ev[0].Time.Equal(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("a repeated message keeps its earliest time: %v", ev[0].Time)
	}
}

func TestClaudeResumedSessionCopiesAreNotCountedTwice(t *testing.T) {
	root := t.TempDir()
	line := cl("m1", "claude-opus-5", "2026-12-01T10:00:00.000Z", 10, 5, 100, 20)
	write(t, filepath.Join(root, "p", "a.jsonl"), line)
	write(t, filepath.Join(root, "p", "sub", "agents", "b.jsonl"), line+cl("m2", "claude-opus-5", "2026-12-01T12:00:00.000Z", 1, 1, 1, 1))
	ev, info := scan(t, NewClaude(root), time.Time{})
	if got := total(ev); got.N != 2 || got.Out != 6 {
		t.Fatalf("total %+v", got)
	}
	if info.Files != 2 {
		t.Errorf("files = %d", info.Files)
	}
}

func TestClaudeIgnoresSyntheticEmptyIDAndOtherLines(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "p", "a.jsonl"),
		cl("s1", "<synthetic>", "2026-12-01T10:00:00.000Z", 9, 9, 9, 9)+
			cl("", "claude-opus-5", "2026-12-01T10:00:00.000Z", 9, 9, 9, 9)+
			`{"type":"user","message":{"content":"hello"}}`+"\n"+
			"not json at all\n"+
			cl("ok", "claude-opus-5", "2026-12-01T10:00:00.000Z", 1, 1, 1, 1))
	ev, _ := scan(t, NewClaude(root), time.Time{})
	if len(ev) != 1 || ev[0].Key != "ok" {
		t.Fatalf("%+v", ev)
	}
}

func TestClaudePartialLineWaitsAndFileGrowthAddsExactly(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "p", "a.jsonl")
	line2 := cl("m2", "claude-opus-5", "2026-12-01T11:00:00.000Z", 2, 2, 2, 2)
	write(t, p, cl("m1", "claude-opus-5", "2026-12-01T10:00:00.000Z", 1, 1, 1, 1)+line2[:30])
	c := NewClaude(root)
	ev, _ := scan(t, c, time.Time{})
	if len(ev) != 1 {
		t.Fatalf("a half-written line was read: %+v", ev)
	}
	appendTo(t, p, line2[30:])
	ev, _ = scan(t, c, time.Time{})
	if len(ev) != 2 || total(ev).Out != 3 {
		t.Fatalf("after completing the line: %+v", ev)
	}
	// the same scan again changes nothing
	ev2, _ := scan(t, c, time.Time{})
	if total(ev2) != total(ev) {
		t.Fatal("a repeated scan changed the total")
	}
}

func TestClaudeFileThatShrinksIsReadAgain(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "p", "a.jsonl")
	write(t, p, cl("m1", "claude-opus-5", "2026-12-01T10:00:00.000Z", 1, 1, 1, 1)+cl("m2", "claude-opus-5", "2026-12-01T10:01:00.000Z", 1, 1, 1, 1))
	c := NewClaude(root)
	scan(t, c, time.Time{})
	write(t, p, cl("m3", "claude-opus-5", "2026-12-01T10:02:00.000Z", 5, 5, 5, 5))
	ev, _ := scan(t, c, time.Time{})
	found := false
	for _, e := range ev {
		if e.Key == "m3" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the rewritten file was not read: %+v", ev)
	}
}

func TestSinceFilterAndStableOrder(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "p", "a.jsonl"),
		cl("b", "claude-opus-5", "2026-12-01T10:00:00.000Z", 1, 1, 1, 1)+
			cl("a", "claude-opus-5", "2026-12-01T10:00:00.000Z", 1, 1, 1, 1)+
			cl("old", "claude-opus-5", "2026-11-01T10:00:00.000Z", 1, 1, 1, 1))
	c := NewClaude(root)
	since := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	ev, _ := scan(t, c, since)
	if len(ev) != 2 || ev[0].Key != "a" || ev[1].Key != "b" {
		t.Fatalf("order/filter: %+v", ev)
	}
	all, _ := scan(t, NewClaude(root), time.Time{})
	if len(all) != 3 {
		t.Fatalf("without since: %d", len(all))
	}
}

func TestOddModelNamesBecomeOtherAndAreCounted(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "p", "a.jsonl"), cl("m1", "evil model\\nSECRET", "2026-12-01T10:00:00.000Z", 1, 1, 1, 1))
	ev, info := scan(t, NewClaude(root), time.Time{})
	if len(ev) != 1 || ev[0].Model != "other" || info.Skipped != 1 {
		t.Fatalf("%+v %+v", ev, info)
	}
}

func TestMissingRootIsNotAnError(t *testing.T) {
	for _, s := range []Source{
		NewClaude(filepath.Join(t.TempDir(), "x")), NewCodex(filepath.Join(t.TempDir(), "x")), NewCopilot(filepath.Join(t.TempDir(), "x")),
		NewGrok(filepath.Join(t.TempDir(), "x")), NewAgy(filepath.Join(t.TempDir(), "x")),
	} {
		ev, info, err := s.Scan(ctx, time.Time{})
		if err != nil || len(ev) != 0 || info.Found {
			t.Errorf("%s: %v %+v %+v", s.ID(), err, ev, info)
		}
	}
}

// ---- Codex ------------------------------------------------------------------

func cxCtx(model string) string {
	return fmt.Sprintf(`{"timestamp":"2026-12-01T09:00:00.000Z","type":"turn_context","payload":{"model":"%s","cwd":"C:/secret/SECRET-CANARY"}}`+"\n", model)
}

func cxTok(ts string, in, cached, cw, out int) string {
	return fmt.Sprintf(`{"timestamp":"%s","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":%d,"cached_input_tokens":%d,"cache_write_input_tokens":%d,"output_tokens":%d,"total_tokens":%d}}}}`+"\n",
		ts, in, cached, cw, out, in+out)
}

func TestCodexCountsDifferencesNotTotalsAndSkipsRepeats(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "2026", "12", "01", "rollout-a.jsonl"),
		cxCtx("gpt-6-luna")+
			cxTok("2026-12-01T10:00:00.000Z", 1000, 400, 0, 50)+
			cxTok("2026-12-01T10:00:01.000Z", 1000, 400, 0, 50)+ // repeated event: delta 0
			`{"timestamp":"2026-12-01T10:00:02.000Z","type":"event_msg","payload":{"type":"token_count","info":null}}`+"\n"+
			cxCtx("gpt-6-nova")+
			cxTok("2026-12-01T11:00:00.000Z", 1800, 700, 10, 120))
	ev, _ := scan(t, NewCodex(root), time.Time{})
	if len(ev) != 2 {
		t.Fatalf("%d events: %+v", len(ev), ev)
	}
	want0 := Counts{In: 600, CR: 400, Out: 50, N: 1}
	want1 := Counts{In: 500, CR: 300, CW: 10, Out: 70, N: 1}
	if ev[0].C != want0 || ev[1].C != want1 {
		t.Fatalf("got %+v / %+v", ev[0].C, ev[1].C)
	}
	if ev[0].Model != "gpt-6-luna" || ev[1].Model != "gpt-6-nova" {
		t.Errorf("models: %s %s", ev[0].Model, ev[1].Model)
	}
	// the sum of the deltas is the final total
	if got := total(ev); got.In+got.CR != 1800 || got.Out != 120 {
		t.Errorf("sum of deltas %+v != last total", got)
	}
}

func TestCodexCounterThatGoesDownIsANewCounter(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "rollout-b.jsonl"),
		cxCtx("m")+cxTok("2026-12-01T10:00:00.000Z", 1000, 0, 0, 100)+cxTok("2026-12-01T10:05:00.000Z", 200, 0, 0, 30))
	ev, _ := scan(t, NewCodex(root), time.Time{})
	if len(ev) != 2 || ev[1].C.In != 200 || ev[1].C.Out != 30 {
		t.Fatalf("%+v", ev)
	}
}

func TestCodexIncrementalScanKeepsTheRunningTotal(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "rollout-c.jsonl")
	write(t, p, cxCtx("m")+cxTok("2026-12-01T10:00:00.000Z", 1000, 0, 0, 100))
	c := NewCodex(root)
	scan(t, c, time.Time{})
	appendTo(t, p, cxTok("2026-12-01T10:30:00.000Z", 1500, 0, 0, 160))
	ev, _ := scan(t, c, time.Time{})
	if len(ev) != 2 || ev[1].C.In != 500 || ev[1].C.Out != 60 {
		t.Fatalf("the second scan must use the remembered total: %+v", ev)
	}
	again, _ := scan(t, c, time.Time{})
	if total(again) != total(ev) {
		t.Fatal("scanning again changed the total")
	}
}

func TestCodexIgnoresCompressedRollouts(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "rollout-z.jsonl.zst"), "not readable")
	ev, info := scan(t, NewCodex(root), time.Time{})
	if len(ev) != 0 || info.Files != 0 {
		t.Fatalf("%+v %+v", ev, info)
	}
}

// ---- Copilot ----------------------------------------------------------------

func cp(id, usageID, ts string, in, out, cr, cw int) string {
	return fmt.Sprintf(`{"id":"%s","type":"session.usage_record","timestamp":"%s","data":{"usage":{"inputTokens":%d,"outputTokens":%d,"cacheReadTokens":%d,"cacheWriteTokens":%d,"model":"gpt-6-luna","accounting":{"usageId":"%s"}}}}`+"\n",
		id, ts, in, out, cr, cw, usageID)
}

func TestCopilotInputIncludesTheCacheAndUsageIDsAreUnique(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "sess1", "events.jsonl"),
		cp("e1", "u1", "2026-12-01T10:00:00.000Z", 31760, 100, 14977, 16777)+
			cp("e2", "u1", "2026-12-01T10:00:00.000Z", 31760, 100, 14977, 16777)+ // same usage repeated
			`{"id":"x","type":"session.message","timestamp":"2026-12-01T10:00:00.000Z","data":{}}`+"\n")
	write(t, filepath.Join(root, "sess2", "events.jsonl"), cp("e1", "u1", "2026-12-01T10:00:00.000Z", 31760, 100, 14977, 16777))
	ev, _ := scan(t, NewCopilot(root), time.Time{})
	if len(ev) != 1 {
		t.Fatalf("%d events", len(ev))
	}
	if ev[0].C.In != 6 || ev[0].C.CR != 14977 || ev[0].C.CW != 16777 || ev[0].C.Out != 100 {
		t.Fatalf("%+v", ev[0].C)
	}
}

// ---- Grok -------------------------------------------------------------------

func TestGrokCountsFinishedTurnsOnly(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "s1", "usage.json"), `{"sessionId":"s1","session":{"primaryModelId":"grok-5"},"turns":[
	 {"turnId":"t1","endedAt":"2026-12-01T10:00:00Z","inputTokens":1000,"cachedReadTokens":600,"cacheCreationTokens":100,"outputTokens":50},
	 {"turnId":"t2","endedAt":"2026-12-01T11:00:00Z","inputTokens":400,"cachedReadTokens":0,"cacheCreationTokens":0,"outputTokens":20,"primaryModelId":"grok-5-fast"},
	 {"turnId":"t3","endedAt":"","inputTokens":9999,"outputTokens":9999}]}`)
	g := NewGrok(root)
	ev, _ := scan(t, g, time.Time{})
	if len(ev) != 2 {
		t.Fatalf("%+v", ev)
	}
	if ev[0].C != (Counts{In: 300, CR: 600, CW: 100, Out: 50, N: 1}) || ev[0].Model != "grok-5" || ev[1].Model != "grok-5-fast" {
		t.Fatalf("%+v", ev)
	}
	// the sum over turns equals the session totals
	if got := total(ev); got.In+got.CR+got.CW != 1400 || got.Out != 70 {
		t.Fatalf("sum %+v", got)
	}
	// a rewritten file replaces its events, never adds to them
	write(t, filepath.Join(root, "s1", "usage.json"), `{"sessionId":"s1","session":{"primaryModelId":"grok-5"},"turns":[
	 {"turnId":"t1","endedAt":"2026-12-01T10:00:00Z","inputTokens":1000,"cachedReadTokens":600,"cacheCreationTokens":100,"outputTokens":50}]}`)
	os.Chtimes(filepath.Join(root, "s1", "usage.json"), time.Now().Add(time.Minute), time.Now().Add(time.Minute))
	ev, _ = scan(t, g, time.Time{})
	if len(ev) != 1 {
		t.Fatalf("after the rewrite: %+v", ev)
	}
}

// ---- Antigravity ------------------------------------------------------------

func TestAgyRepeatedStepsCountOnceAndOnlyTheFullTranscriptIsRead(t *testing.T) {
	root := t.TempDir()
	logs := filepath.Join(root, "conv1", ".system_generated", "logs")
	row := func(step int, created string, in, out int) string {
		return fmt.Sprintf(`{"step_index":%d,"source":"MODEL","created_at":%s,"model":"gemini-4-carbon-high","input_tokens":%d,"cache_read_tokens":5,"output_tokens":%d,"thinking":"SECRET-CANARY"}`+"\n", step, created, in, out)
	}
	write(t, filepath.Join(logs, "transcript_full.jsonl"),
		row(1, `"2026-12-01T10:00:00Z"`, 100, 10)+row(1, `"2026-12-01T10:00:00Z"`, 100, 10)+row(2, "1796119200000", 200, 20)+
			`{"step_index":3,"created_at":"yesterday-ish","model":"m","input_tokens":1,"output_tokens":1}`+"\n")
	write(t, filepath.Join(logs, "transcript.jsonl"), row(9, `"2026-12-01T10:00:00Z"`, 99999, 99999))
	ev, info := scan(t, NewAgy(root), time.Time{})
	if len(ev) != 2 || total(ev).In != 300 || info.Skipped != 1 {
		t.Fatalf("%+v %+v", ev, info)
	}
}

func TestSourcesDefaultRoots(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(t.TempDir(), "cc"))
	t.Setenv("CODEX_HOME", filepath.Join(t.TempDir(), "cx"))
	t.Setenv("COPILOT_HOME", filepath.Join(t.TempDir(), "cp"))
	srcs := Sources()
	if len(srcs) != 5 {
		t.Fatalf("%d sources", len(srcs))
	}
	got := map[string]string{}
	for _, s := range srcs {
		_, info, _ := s.Scan(ctx, time.Time{})
		got[s.ID()] = info.Root
	}
	if !strings.HasSuffix(filepath.ToSlash(got["claude"]), "cc/projects") || !strings.HasSuffix(filepath.ToSlash(got["codex"]), "cx/sessions") ||
		!strings.HasSuffix(filepath.ToSlash(got["copilot"]), "cp/session-state") {
		t.Fatalf("roots: %v", got)
	}
}
