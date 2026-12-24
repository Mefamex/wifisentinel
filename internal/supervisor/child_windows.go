//go:build windows

package supervisor

import (
	"context"
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

var (
	modKernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW        = modKernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject = modKernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJob      = modKernel32.NewProc("AssignProcessToJobObject")
	procOpenProcess             = modKernel32.NewProc("OpenProcess")
)

const (
	jobObjectExtendedLimitInformation = 9
	jobObjectLimitKillOnJobClose      = 0x00002000
	processSetQuota                   = 0x0100
	processTerminate                  = 0x0001
)

type jobObjectBasicLimitInfo struct {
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

type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type jobObjectExtendedLimitInfo struct {
	BasicLimitInformation jobObjectBasicLimitInfo
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

func lockChildThread() func() { return func() {} }

func supervisorSignals() []os.Signal {
	return []os.Signal{os.Interrupt, syscall.SIGTERM}
}

func prepareChild(_ *exec.Cmd) (func(*exec.Cmd) error, func(), error) {
	h, _, err := procCreateJobObjectW.Call(0, 0)
	if h == 0 {
		// Best-effort: if job objects are restricted, still allow foreground run.
		_ = err
		return nil, func() {}, nil
	}
	job := syscall.Handle(h)
	var info jobObjectExtendedLimitInfo
	info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnJobClose
	r, _, _ := procSetInformationJobObject.Call(
		uintptr(job),
		uintptr(jobObjectExtendedLimitInformation),
		uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info),
	)
	if r == 0 {
		_ = syscall.CloseHandle(job)
		return nil, func() {}, nil
	}
	postStart := func(cmd *exec.Cmd) error {
		if cmd == nil || cmd.Process == nil {
			return nil
		}
		ph, _, _ := procOpenProcess.Call(
			uintptr(processSetQuota|processTerminate),
			0,
			uintptr(cmd.Process.Pid),
		)
		if ph == 0 {
			return nil
		}
		defer syscall.CloseHandle(syscall.Handle(ph))
		_, _, _ = procAssignProcessToJob.Call(uintptr(job), ph)
		return nil
	}
	cleanup := func() {
		_ = syscall.CloseHandle(job)
	}
	return postStart, cleanup, nil
}

func forwardSignal(cmd *exec.Cmd, sig os.Signal) {
	if cmd == nil || cmd.Process == nil || sig == os.Interrupt {
		return
	}
	_ = cmd.Process.Kill()
}

// WatchParentPipe is a no-op on Windows because Job Objects handle parent death.
func WatchParentPipe(_ context.Context, _ context.CancelFunc) {}
