//go:build windows

package gui

import (
	"os/exec"
	"sync"
	"syscall"
	"unsafe"
)

const (
	jobObjectExtendedLimitInformation = 9
	jobObjectLimitKillOnJobClose      = 0x00002000
)

var (
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW         = kernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject  = kernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJobObject = kernel32.NewProc("AssignProcessToJobObject")
	procOpenProcess              = kernel32.NewProc("OpenProcess")
)

type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type jobObjectBasicLimitInformation struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type jobObjectExtendedLimitInfo struct {
	BasicLimitInformation jobObjectBasicLimitInformation
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

func setHideWindow(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
}

// StartProcess starts cmd with HideWindow=true and assigns it to a Windows Job Object
// so Kill() terminates the entire process tree (clipshrink-cli + child ffmpeg).
func StartProcess(cmd *exec.Cmd) (kill func(), err error) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	jobHandle, _, _ := procCreateJobObjectW.Call(0, 0)
	if jobHandle != 0 {
		var info jobObjectExtendedLimitInfo
		info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnJobClose
		_, _, _ = procSetInformationJobObject.Call(
			jobHandle,
			uintptr(jobObjectExtendedLimitInformation),
			uintptr(unsafe.Pointer(&info)),
			unsafe.Sizeof(info),
		)

		const processAllAccess = 0x1F0FFF
		procHandle, _, _ := procOpenProcess.Call(processAllAccess, 0, uintptr(cmd.Process.Pid))
		if procHandle != 0 {
			_, _, _ = procAssignProcessToJobObject.Call(jobHandle, procHandle)
			_ = syscall.CloseHandle(syscall.Handle(procHandle))
		}
	}

	var once sync.Once
	return func() {
		once.Do(func() {
			if jobHandle != 0 {
				_ = syscall.CloseHandle(syscall.Handle(jobHandle))
			} else if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		})
	}, nil
}
