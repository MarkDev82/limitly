//go:build !windows

package proc

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// Alive reports whether pid is a running process. A zombie (killed but not yet
// reaped by init) counts as dead.
func Alive(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	out, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return false
	}
	s := strings.TrimSpace(string(out))
	return s != "" && !strings.HasPrefix(s, "Z")
}
