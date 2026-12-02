package update

import (
	"os"
	"testing"
	"time"
)

// LIMITLY_SLEEP_CHILD turns the test binary into a process that just stays alive
// (used to hold an executable image open).
func TestMain(m *testing.M) {
	if os.Getenv("LIMITLY_SLEEP_CHILD") == "1" {
		time.Sleep(60 * time.Second)
		os.Exit(0)
	}
	os.Exit(m.Run())
}
