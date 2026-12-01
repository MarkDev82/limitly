//go:build windows

package proc

import (
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	createNoWindow        = 0x08000000
	belowNormalPriority   = 0x00004000
	createNewProcessGroup = 0x00000200
)

// prepare makes the child invisible and keeps it away from our console
// (a child sharing the TUI's console could alter its input mode). It also runs
// at below-normal priority so a refresh never competes with the user's work.
func prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow | belowNormalPriority | createNewProcessGroup,
	}
}

// attach puts the child in a Job Object that is killed when the job handle is
// closed (also happens if cleanusage crashes). The returned func terminates the
// whole tree and is safe to call more than once.
func attach(cmd *exec.Cmd) func() {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return func() { _ = cmd.Process.Kill() }
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		_ = windows.CloseHandle(job)
		return func() { _ = cmd.Process.Kill() }
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		_ = windows.CloseHandle(job)
		return func() { _ = cmd.Process.Kill() }
	}
	defer windows.CloseHandle(h)
	if err := windows.AssignProcessToJobObject(job, h); err != nil {
		_ = windows.CloseHandle(job)
		return func() { _ = cmd.Process.Kill() }
	}
	closed := false
	return func() {
		if closed {
			return
		}
		closed = true
		_ = windows.TerminateJobObject(job, 1)
		_ = windows.CloseHandle(job)
	}
}
