//go:build darwin

package supervisor

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

const envParentPipeFD = "WIFISENTINEL_PARENT_PIPE_FD"

func lockChildThread() func() { return func() {} }

func supervisorSignals() []os.Signal {
	return []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP}
}

func prepareChild(cmd *exec.Cmd) (func(*exec.Cmd) error, func(), error) {
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	// ExtraFiles[0] becomes fd 3 in the child process.
	cmd.ExtraFiles = []*os.File{pr}
	cmd.Env = append(cmd.Env, envParentPipeFD+"=3")
	return nil, func() {
		_ = pr.Close()
		_ = pw.Close()
	}, nil
}

func forwardSignal(cmd *exec.Cmd, sig os.Signal) {
	if cmd == nil || cmd.Process == nil || sig == os.Interrupt {
		return
	}
	_ = cmd.Process.Signal(sig)
}

// WatchParentPipe cancels ctx if the parent supervisor dies (pipe EOF) on macOS.
func WatchParentPipe(ctx context.Context, cancel context.CancelFunc) {
	raw := os.Getenv(envParentPipeFD)
	if raw == "" {
		return
	}
	fd, err := strconv.Atoi(raw)
	if err != nil || fd < 3 {
		return
	}
	f := os.NewFile(uintptr(fd), "parent-pipe")
	if f == nil {
		return
	}
	go func() {
		defer f.Close()
		buf := make([]byte, 1)
		_, _ = f.Read(buf) // blocks until parent closes write end or dies
		select {
		case <-ctx.Done():
		default:
			cancel()
		}
	}()
}
