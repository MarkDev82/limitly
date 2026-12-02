package fsx

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func write(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "f.jsonl")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func lines(t *testing.T, p string, off int64, maxLine int) (got []string, next int64, skipped int) {
	t.Helper()
	f, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	next, skipped, err = ReadLines(f, off, maxLine, func(l []byte) { got = append(got, string(l)) })
	if err != nil {
		t.Fatal(err)
	}
	return
}

func TestPartialLastLineIsLeftForLater(t *testing.T) {
	p := write(t, "one\ntwo\nthr")
	got, next, _ := lines(t, p, 0, 1<<20)
	if strings.Join(got, ",") != "one,two" || next != 8 {
		t.Fatalf("got %v next %d", got, next)
	}
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("ee\nfour\n")
	f.Close()
	got, next, _ = lines(t, p, next, 1<<20)
	if strings.Join(got, ",") != "three,four" || next != 19 {
		t.Fatalf("second read: %v next %d", got, next)
	}
}

func TestCRLFAndEmptyLines(t *testing.T) {
	got, _, _ := lines(t, write(t, "a\r\n\r\nb\r\n"), 0, 100)
	if strings.Join(got, "|") != "a||b" {
		t.Fatalf("got %q", got)
	}
}

func TestOffsetsAreExact(t *testing.T) {
	p := write(t, "héllo\nwörld\n")
	got, next, _ := lines(t, p, 0, 100)
	if len(got) != 2 || next != int64(len("héllo\nwörld\n")) {
		t.Fatalf("got %v next %d", got, next)
	}
	got, _, _ = lines(t, p, int64(len("héllo\n")), 100)
	if len(got) != 1 || got[0] != "wörld" {
		t.Fatalf("from the middle: %v", got)
	}
}

func TestHugeLineIsSkippedAndConsumed(t *testing.T) {
	huge := strings.Repeat("x", 17<<20)
	p := write(t, "before\n"+huge+"\nafter\n")
	got, next, skipped := lines(t, p, 0, 16<<20)
	if strings.Join(got, ",") != "before,after" || skipped != 1 {
		t.Fatalf("got %v skipped %d", got, skipped)
	}
	if next != int64(len("before\n")+len(huge)+1+len("after\n")) {
		t.Fatalf("next = %d", next)
	}
}

func TestLongButAcceptableLineIsDelivered(t *testing.T) {
	long := strings.Repeat("y", 5<<20) // like the 4.7 MB lines in Claude transcripts
	got, _, skipped := lines(t, write(t, long+"\nok\n"), 0, 16<<20)
	if len(got) != 2 || len(got[0]) != len(long) || skipped != 0 {
		t.Fatalf("got %d lines, first %d bytes, skipped %d", len(got), len(got[0]), skipped)
	}
}

func TestEmptyFileAndMissingFile(t *testing.T) {
	got, next, _ := lines(t, write(t, ""), 0, 10)
	if len(got) != 0 || next != 0 {
		t.Fatal("empty file")
	}
	if _, err := Open(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("opening a missing file must fail")
	}
}

// The reason the package exists: on Windows another program can delete or rename a log that
// limitly has open only if it was opened with FILE_SHARE_DELETE.
func TestOpenedFileCanStillBeDeletedByAnotherProgram(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("other systems always allow it")
	}
	p := write(t, "data\n")
	f, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatalf("with fsx.Open the file must be deletable: %v", err)
	}
	f.Close()

	p2 := write(t, "data\n")
	g, _ := os.Open(p2)
	defer g.Close()
	if err := os.Remove(p2); err == nil {
		t.Log("os.Open allowed the delete on this system (the package is still harmless)")
	}
}
