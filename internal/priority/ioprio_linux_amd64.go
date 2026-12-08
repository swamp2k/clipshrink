//go:build linux && amd64

package priority

import "syscall"

const sysIOPrioSet = 251

func setIOPriorityIdle() error {
	_, _, errno := syscall.Syscall(sysIOPrioSet, ioprioWhoProcess, 0, uintptr(ioprioClassIdle<<13))
	if errno != 0 {
		return errno
	}
	return nil
}
