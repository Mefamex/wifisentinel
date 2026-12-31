// Package supervisor implements the bounded (max depth 1) foreground update
// supervisor for WiFi Sentinel. The updated binary always runs in the same
// terminal with stdin/stdout/stderr attached; no detached or hidden background
// process is ever created.
package supervisor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Mefamex/wifisentinel/internal/update"
)

const (
	// ExitUpdateHandoff is returned by a supervised child after staging and
	// swapping a newer release so the existing supervisor launches it without
	// increasing process nesting depth beyond 1.
	ExitUpdateHandoff = 75

	// ExitUsage matches cli.ExitUsage (invalid config -> triggers rollback).
	ExitUsage = 2

	// ExitAlreadyRunning matches cli.ExitAlreadyRunning (never blacklisted).
	ExitAlreadyRunning = 4

	// EnvSupervised marks a child process launched by the foreground supervisor.
	EnvSupervised = "WIFISENTINEL_SUPERVISED"
)

// Options configures the foreground supervisor loop.
type Options struct {
	BinaryPath   string
	Args         []string
	StateDir     string
	LogPath      string
	HealthWindow time.Duration
	Stdin        io.Reader
	Stdout       io.Writer
	Stderr       io.Writer
	// OnRollback is called after rolling back a failed update, before
	// restarting the previous version.
	OnRollback func(failedVer, restoredVer string)
}

// Run launches opts.BinaryPath in the foreground (attached to the current
// terminal), supervises the 90-second health window for pending updates,
// forwards termination signals cleanly, handles exit-code 75 handoffs, and
// rolls back + restarts the previous version on early crash or exit 2.
func Run(ctx context.Context, opts Options) int {
	if opts.Stdin == nil {
		opts.Stdin = os.Stdin
	}
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}

	healthWindow := update.EffectiveHealthWindow(opts.HealthWindow)
	var sessionFailed []string
	var rapidHandoffs int
	var lastHandoff time.Time
	rememberFailed := func(ver string) {
		ver = strings.TrimPrefix(strings.TrimSpace(ver), "v")
		if ver == "" {
			return
		}
		for _, v := range sessionFailed {
			if v == ver {
				return
			}
		}
		sessionFailed = append(sessionFailed, ver)
	}

	for {
		pending, hasPending := update.LoadPending(opts.StateDir)
		exitCode, userStopped, startErr := runChildOnce(ctx, opts, pending.ToVersion, healthWindow, sessionFailed)
		if startErr != nil {
			// Failed to even spawn the new binary (e.g. corrupt executable):
			// roll back if an update is pending.
			if hasPending {
				reason := fmt.Sprintf("start failed: %v", startErr)
				fromVer, rbErr := update.RollbackPending(opts.StateDir, reason)
				if rbErr == nil || errors.Is(rbErr, update.ErrBlacklistWriteFailed) {
					rememberFailed(pending.ToVersion)
					if rbErr != nil {
						fmt.Fprintf(opts.Stderr, "warning: %v\n", rbErr)
					}
					update.WriteRollbackDiskLog(opts.LogPath, pending.ToVersion, fromVer, reason)
					if opts.OnRollback != nil {
						opts.OnRollback(pending.ToVersion, fromVer)
					}
					continue
				}
			}
			fmt.Fprintf(opts.Stderr, "error: start updated wifisentinel: %v\n", startErr)
			return 1
		}

		// User stopped the program (Ctrl+C, SIGTERM, SIGHUP) or normal exit 0
		// (including `run --replace`): exit cleanly, never roll back or blacklist,
		// and undo the startup attempt count so clean restarts never accumulate.
		if exitCode == 0 || userStopped {
			if hasPending {
				update.DecrementStartupAttempt(opts.StateDir, pending.ToVersion)
			}
			return exitCode
		}

		// Another wifisentinel is already running: never roll back or blacklist.
		if exitCode == ExitAlreadyRunning {
			if hasPending {
				update.DecrementStartupAttempt(opts.StateDir, pending.ToVersion)
			}
			return ExitAlreadyRunning
		}

		// Supervised child staged a newer version and requested a handoff.
		// Guard against runaway handoff loops (e.g. broken swap returning 75).
		if exitCode == ExitUpdateHandoff {
			now := time.Now()
			if !lastHandoff.IsZero() && now.Sub(lastHandoff) < 10*time.Second {
				rapidHandoffs++
			} else {
				rapidHandoffs = 1
			}
			lastHandoff = now
			if rapidHandoffs > 3 {
				fmt.Fprintf(opts.Stderr, "error: too many rapid update handoffs; stopping supervisor\n")
				return 1
			}
			continue
		}

		// Non-zero exit (including ExitUsage=2 where the new version cannot read
		// the user's config): if update-pending.json is still present, the health
		// window has not elapsed -> roll back, blacklist, and restart old version.
		if curPending, stillPending := update.LoadPending(opts.StateDir); stillPending {
			// Installed while the child ran: it has not been started, so it is
			// neither at fault nor healthy. Start it.
			if curPending.ToVersion != pending.ToVersion {
				continue
			}
			reason := fmt.Sprintf("exited with code %d before health window elapsed", exitCode)
			fromVer, rbErr := update.RollbackPending(opts.StateDir, reason)
			if rbErr == nil || errors.Is(rbErr, update.ErrBlacklistWriteFailed) {
				rememberFailed(curPending.ToVersion)
				if rbErr != nil {
					fmt.Fprintf(opts.Stderr, "warning: %v\n", rbErr)
				}
				update.WriteRollbackDiskLog(opts.LogPath, curPending.ToVersion, fromVer, reason)
				if opts.OnRollback != nil {
					opts.OnRollback(curPending.ToVersion, fromVer)
				}
				continue
			}
		}
		return exitCode
	}
}

// runChildOnce runs one child. pendingVersion is the unconfirmed update it was
// started as, or "".
func runChildOnce(ctx context.Context, opts Options, pendingVersion string, healthWindow time.Duration, sessionFailed []string) (int, bool, error) {
	sigCh := make(chan os.Signal, 4)
	signal.Notify(sigCh, supervisorSignals()...)
	defer signal.Stop(sigCh)

	var userStopped atomic.Bool

	// Launch on a dedicated goroutine so Linux can pin the OS thread with
	// runtime.LockOSThread() for the full lifetime of the child (Pdeathsig).
	type waitRes struct {
		err      error
		startErr error
	}
	doneCh := make(chan waitRes, 1)
	startedCh := make(chan *exec.Cmd, 1)

	go func() {
		unlock := lockChildThread()
		defer unlock()

		cmd := exec.Command(opts.BinaryPath, opts.Args...)
		cmd.Stdin = opts.Stdin
		cmd.Stdout = opts.Stdout
		cmd.Stderr = opts.Stderr
		cmd.Env = append(os.Environ(), EnvSupervised+"=1")
		if len(sessionFailed) > 0 {
			existing := strings.TrimSpace(os.Getenv(update.EnvSkipVersions))
			joined := strings.Join(sessionFailed, ",")
			if existing != "" {
				joined = existing + "," + joined
			}
			cmd.Env = append(cmd.Env, update.EnvSkipVersions+"="+joined)
		}

		postStart, cleanupPlatform, err := prepareChild(cmd)
		if err != nil {
			doneCh <- waitRes{startErr: err}
			return
		}
		defer cleanupPlatform()

		if err := cmd.Start(); err != nil {
			doneCh <- waitRes{startErr: err}
			return
		}
		if postStart != nil {
			if err := postStart(cmd); err != nil {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
				doneCh <- waitRes{startErr: err}
				return
			}
		}
		startedCh <- cmd
		doneCh <- waitRes{err: cmd.Wait()}
	}()

	var cmd *exec.Cmd
	select {
	case cmd = <-startedCh:
	case res := <-doneCh:
		return 1, false, res.startErr
	}

	var healthTimer *time.Timer
	var healthC <-chan time.Time
	if pendingVersion != "" {
		healthTimer = time.NewTimer(healthWindow)
		defer healthTimer.Stop()
		healthC = healthTimer.C
	}

	for {
		select {
		case <-healthC:
			healthC = nil
			// In the background: it waits for a running `update --apply`,
			// and signals must still reach the child meanwhile.
			// Only the version this child runs: a newer one installed
			// meanwhile has not started yet.
			go func() { _ = update.CompletePending(opts.StateDir, pendingVersion) }()
		case sig := <-sigCh:
			userStopped.Store(true)
			forwardSignal(cmd, sig)
		case <-ctx.Done():
			userStopped.Store(true)
			forwardSignal(cmd, syscall.SIGTERM)
		case res := <-doneCh:
			if res.err == nil {
				return 0, userStopped.Load(), nil
			}
			var exitErr *exec.ExitError
			if errors.As(res.err, &exitErr) {
				return exitErr.ExitCode(), userStopped.Load(), nil
			}
			return 1, userStopped.Load(), nil
		}
	}
}
