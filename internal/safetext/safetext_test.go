package safetext

import "testing"

func TestCleanStripsEscapesAndCuts(t *testing.T) {
	if got := Clean("a\x1b[31mred\x07\n  b\tc", 100); got != "a[31mred b c" {
		t.Fatalf("got %q", got)
	}
	if got := Clean("abcdefghij", 5); got != "abcd…" {
		t.Fatalf("got %q", got)
	}
}
