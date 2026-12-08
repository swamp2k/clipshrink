//go:build !windows

package gui

import (
	"os/exec"
	"sync"
	"syscall"
	"time"
)

func setHideWindow(cmd *exec.Cmd) {}

// StartProcess starts cmd in its own process group so Kill() terminates the entire tree.
func StartProcess(cmd *exec.Cmd) (kill func(), err error) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	pid := cmd.Process.Pid
	var once sync.Once
	return func() {
		once.Do(func() {
			_ = syscall.Kill(-pid, syscall.SIGTERM)
			time.AfterFunc(1500*time.Millisecond, func() {
				_ = syscall.Kill(-pid, syscall.SIGKILL)
			})
		})
	}, nil
}
