//go:build !windows

package proc

import (
	"os/exec"
	"syscall"
)

// prepare puts the child in its own process group so the whole tree can be
// signalled at once.
func prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// attach returns a func that kills the child's process group. Safe to call
// more than once.
func attach(cmd *exec.Cmd) func() {
	pid := cmd.Process.Pid
	return func() {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		_ = cmd.Process.Kill()
	}
}
