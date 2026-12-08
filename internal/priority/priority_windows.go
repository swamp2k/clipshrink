//go:build windows

package priority

import (
	"syscall"
)

const (
	idlePriorityClass          = 0x00000040
	processModeBackgroundBegin = 0x00100000
)

var (
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	procGetCurrentProcess  = kernel32.NewProc("GetCurrentProcess")
	procSetPriorityClass   = kernel32.NewProc("SetPriorityClass")
)

// ApplyLowPriority sets the current process to IDLE_PRIORITY_CLASS and
// PROCESS_MODE_BACKGROUND_BEGIN on Windows.
func ApplyLowPriority() error {
	handle, _, _ := procGetCurrentProcess.Call()
	r1, _, err := procSetPriorityClass.Call(handle, uintptr(idlePriorityClass))
	if r1 == 0 {
		return err
	}
	// Best-effort background I/O mode; some contexts may not support it.
	_, _, _ = procSetPriorityClass.Call(handle, uintptr(processModeBackgroundBegin))
	return nil
}

// ChildSysProcAttr returns SysProcAttr configured for low-priority child processes.
func ChildSysProcAttr(lowPriority bool) *syscall.SysProcAttr {
	if !lowPriority {
		return nil
	}
	return &syscall.SysProcAttr{
		CreationFlags: idlePriorityClass,
	}
}
