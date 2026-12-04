//go:build windows

package proc

import (
	"os/exec"
	"testing"
)

func TestPrepareHidesWindow(t *testing.T) {
	cmd := exec.Command("x")
	prepare(cmd)
	if cmd.SysProcAttr == nil {
		t.Fatal("SysProcAttr is nil")
	}
	if !cmd.SysProcAttr.HideWindow {
		t.Error("HideWindow must be true")
	}
	if cmd.SysProcAttr.CreationFlags&createNoWindow == 0 {
		t.Errorf("CreationFlags = %#x, want CREATE_NO_WINDOW (%#x)", cmd.SysProcAttr.CreationFlags, createNoWindow)
	}
}
