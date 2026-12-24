//go:build linux

package supervisor

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"syscall"
)

// lockChildThread pins the calling goroutine to its OS thread for the full
// lifetime of the child process. On Linux, PR_SET_PDEATHSIG tracks the OS
// thread (task) that called fork/clone, not the process: if the Go runtime
// parked or destroyed that OS thread, the kernel would deliver Pdeathsig
// prematurely and kill a healthy child.
func lockChildThread() func() {
	runtime.LockOSThread()
	return runtime.UnlockOSThread
}

func supervisorSignals() []os.Signal {
	return []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP}
}

func prepareChild(cmd *exec.Cmd) (func(*exec.Cmd) error, func(), error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Pdeathsig: syscall.SIGTERM,
	}
	return nil, func() {}, nil
}

func forwardSignal(cmd *exec.Cmd, sig os.Signal) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	// SIGINT from Ctrl+C is already delivered to the foreground process group;
	// forward SIGTERM/SIGHUP explicitly so a supervisor-only signal stops the child.
	if sig == os.Interrupt {
		return
	}
	_ = cmd.Process.Signal(sig)
}

// WatchParentPipe is a no-op on Linux because Pdeathsig handles parent death.
func WatchParentPipe(_ context.Context, _ context.CancelFunc) {}
