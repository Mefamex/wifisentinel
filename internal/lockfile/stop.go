package lockfile

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"
)

// ErrNotRunning is returned by StopHolder when no instance holds the lock.
var ErrNotRunning = errors.New("no wifisentinel instance is running")

// ErrStopTimeout is returned when the running instance did not release its lock
// in time. No hard kill is attempted.
var ErrStopTimeout = errors.New("timed out waiting for wifisentinel to stop")

// StopHolder asks the verified holder of lockPath to stop and waits until it
// releases the lock. It shares the replace lock with AcquireWithReplace, so
// that the two never overwrite each other's stop request.
func StopHolder(ctx context.Context, lockPath string, timeout time.Duration) error {
	if !IsLocked(lockPath) {
		return ErrNotRunning
	}
	deadline := time.Now().Add(timeout)
	serial, err := acquireBounded(ctx, ReplaceLockPath(lockPath), deadline)
	if err != nil {
		if errors.Is(err, ErrLocked) {
			return fmt.Errorf("%w: a replacement is in progress", ErrStopTimeout)
		}
		return err
	}
	defer serial.Close()

	// An update handoff lets the lock go for a moment and a new version takes
	// it over. So stop every holder until the lock stays free for stopSettle.
	for stopped := false; ; stopped = true {
		lock, meta, err := waitForMetaOrAcquire(ctx, lockPath, deadline)
		if err != nil {
			return err
		}
		if lock != nil { // it ended by itself
			lock.Close()
			if !stopped {
				return ErrNotRunning
			}
			return nil
		}
		if err := stopOne(ctx, lockPath, meta, deadline); err != nil {
			return err
		}
		if !lockedWithin(ctx, lockPath, stopSettle) {
			return nil
		}
	}
}

// stopSettle covers the start of the next version after an update handoff.
const stopSettle = 1500 * time.Millisecond

func lockedWithin(ctx context.Context, lockPath string, d time.Duration) bool {
	for end := time.Now().Add(d); time.Now().Before(end); {
		if sleepPoll(ctx, 100*time.Millisecond) != nil {
			return false
		}
		if IsLocked(lockPath) {
			return true
		}
	}
	return false
}

func stopOne(ctx context.Context, lockPath string, meta InstanceMeta, deadline time.Time) error {
	req := StopRequest{
		RequestID:        NewID(),
		TargetInstanceID: meta.InstanceID,
		RequesterPID:     os.Getpid(),
		RequestedAt:      time.Now().UTC().Format(time.RFC3339Nano),
	}
	if err := WriteStopRequest(lockPath, req); err != nil {
		return fmt.Errorf("write stop request: %w", err)
	}
	defer RemoveStopRequestIfMatch(lockPath, req.RequestID)

	for {
		slice := time.Now().Add(200 * time.Millisecond)
		if deadline.Before(slice) {
			slice = deadline
		}
		lock, err := acquireBounded(ctx, lockPath, slice)
		if err == nil {
			lock.Close()
			return nil
		}
		if !errors.Is(err, ErrLocked) {
			return err
		}
		if !time.Now().Before(deadline) {
			return ErrStopTimeout
		}
		// The holder may be newer than the one asked (update handoff).
		if now, err := ReadMeta(lockPath); err == nil && now.InstanceID != "" && now.InstanceID != req.TargetInstanceID {
			req.TargetInstanceID = now.InstanceID
			if err := WriteStopRequest(lockPath, req); err != nil {
				return fmt.Errorf("write stop request: %w", err)
			}
		}
	}
}
