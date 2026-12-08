//go:build !windows && !linux

package priority

import "syscall"

// ApplyLowPriority is a no-op on unsupported platforms.
func ApplyLowPriority() error {
	return nil
}

// ChildSysProcAttr returns nil on unsupported platforms.
func ChildSysProcAttr(lowPriority bool) *syscall.SysProcAttr {
	return nil
}
