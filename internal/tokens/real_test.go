package tokens

import (
	"os"
	"testing"
	"time"
)

// TestRealLogs runs the whole pipeline over the logs on this computer, writing only into a
// temporary folder, and prints aggregate numbers (never content). Opt in: LIMITLY_REALDATA=1.
func TestRealLogs(t *testing.T) {
	if os.Getenv("LIMITLY_REALDATA") == "" || testing.Short() {
		t.Skip("set LIMITLY_REALDATA=1 to run against the logs on this computer")
	}
	ix := OpenAt(t.TempDir(), Sources()...)
	start := time.Now()
	info, err := ix.Refresh(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	for id, si := range info.Scans {
		c := sumAll(ix, id)
		t.Logf("%-8s found=%v files=%d lines=%d skipped=%d events=%d  new=%d cached-reads=%d  scan=%v",
			id, si.Found, si.Files, si.Lines, si.Skipped, si.Events, c.New(), c.CR, si.Took.Round(time.Millisecond))
	}
	t.Logf("first pass took %v", took.Round(time.Millisecond))
	if took > 5*time.Second {
		t.Errorf("the first pass took %v, want under 5 s", took)
	}
	start = time.Now()
	ix.minGap = 0
	if _, err := ix.Refresh(ctx, nil); err != nil {
		t.Fatal(err)
	}
	t.Logf("second pass took %v", time.Since(start).Round(time.Millisecond))
	if time.Since(start) > 2*time.Second {
		t.Errorf("a later pass should be quick")
	}
}
