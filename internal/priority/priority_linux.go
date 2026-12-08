//go:build linux

package priority

import (
	"syscall"
)

const (
	ioprioWhoProcess = 1
	ioprioClassIdle  = 3
)

// ApplyLowPriority sets nice=19 and ionice idle class on Linux.
func ApplyLowPriority() error {
	if err := syscall.Setpriority(syscall.PRIO_PROCESS, 0, 19); err != nil {
		return err
	}
	return setIOPriorityIdle()
}

// ChildSysProcAttr returns nil on Linux because children inherit nice and ionice.
func ChildSysProcAttr(lowPriority bool) *syscall.SysProcAttr {
	return nil
}
