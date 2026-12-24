//go:build !linux && !darwin && !windows

package supervisor

import (
	"context"
	"os"
	"os/exec"
	"syscall"
)

func lockChildThread() func() { return func() {} }

func supervisorSignals() []os.Signal {
	return []os.Signal{os.Interrupt, syscall.SIGTERM}
}

func prepareChild(_ *exec.Cmd) (func(*exec.Cmd) error, func(), error) { return nil, func() {}, nil }

func forwardSignal(cmd *exec.Cmd, sig os.Signal) {
	if cmd == nil || cmd.Process == nil || sig == os.Interrupt {
		return
	}
	_ = cmd.Process.Signal(sig)
}

func WatchParentPipe(_ context.Context, _ context.CancelFunc) {}
