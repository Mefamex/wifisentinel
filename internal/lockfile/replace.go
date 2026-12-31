package lockfile

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// ErrReplaceTimeout is returned when an existing instance did not release its
// lock within the bounded replacement timeout. No hard kill is attempted.
var ErrReplaceTimeout = errors.New("timed out waiting for existing wifisentinel instance to stop")

// ErrUnverifiedInstance is returned when a lock is held but no valid instance
// metadata is available to target safely.
var ErrUnverifiedInstance = errors.New("existing lock holder has no verifiable instance metadata; refusing to force-stop")

// InstanceMeta identifies the current lock holder for cooperative replacement.
type InstanceMeta struct {
	InstanceID string `json:"instance_id"`
	PID        int    `json:"pid"`
	Exe        string `json:"exe"`
	StartedAt  string `json:"started_at"`
}

// StopRequest is a cooperative stop signal targeted at one specific instanceID.
type StopRequest struct {
	RequestID        string `json:"request_id"`
	TargetInstanceID string `json:"target_instance_id"`
	RequesterPID     int    `json:"requester_pid"`
	RequestedAt      string `json:"requested_at"`
}

// MetaPath returns the sibling metadata path for a lock file.
func MetaPath(lockPath string) string { return lockPath + ".meta" }

// StopPath returns the sibling cooperative stop-request path for a lock file.
func StopPath(lockPath string) string { return lockPath + ".stop" }

// ReplaceLockPath returns the serialization lock path for concurrent --replace calls.
func ReplaceLockPath(lockPath string) string { return lockPath + ".replace" }

// NewID generates a random 128-bit hex identifier.
func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("fallback-%d-%d", os.Getpid(), time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// NewInstanceMeta builds metadata for the current process.
func NewInstanceMeta() InstanceMeta {
	exe := "wifisentinel"
	if p, err := os.Executable(); err == nil && p != "" {
		exe = filepath.Base(p)
	}
	return InstanceMeta{
		InstanceID: NewID(),
		PID:        os.Getpid(),
		Exe:        exe,
		StartedAt:  time.Now().UTC().Format(time.RFC3339Nano),
	}
}

// WriteMeta atomically writes instance metadata with mode 0600.
func WriteMeta(lockPath string, meta InstanceMeta) error {
	return writeJSONAtomic(MetaPath(lockPath), meta)
}

// ReadMeta reads the current instance metadata, if present.
func ReadMeta(lockPath string) (InstanceMeta, error) {
	var meta InstanceMeta
	data, err := os.ReadFile(MetaPath(lockPath))
	if err != nil {
		return meta, err
	}
	if err := json.Unmarshal(data, &meta); err != nil {
		return InstanceMeta{}, err
	}
	return meta, nil
}

// RemoveMetaIfMatch removes the metadata file only if its instance_id matches.
func RemoveMetaIfMatch(lockPath, instanceID string) {
	if instanceID == "" {
		return
	}
	meta, err := ReadMeta(lockPath)
	if err != nil || meta.InstanceID != instanceID {
		return
	}
	_ = os.Remove(MetaPath(lockPath))
}

// WriteStopRequest atomically writes a stop request with mode 0600.
func WriteStopRequest(lockPath string, req StopRequest) error {
	return writeJSONAtomic(StopPath(lockPath), req)
}

// ReadStopRequest reads the current stop request, if present.
func ReadStopRequest(lockPath string) (StopRequest, error) {
	var req StopRequest
	data, err := os.ReadFile(StopPath(lockPath))
	if err != nil {
		return req, err
	}
	if err := json.Unmarshal(data, &req); err != nil {
		return StopRequest{}, err
	}
	return req, nil
}

// RemoveStopRequestIfMatch deletes the stop request only if request_id matches.
func RemoveStopRequestIfMatch(lockPath, requestID string) {
	if requestID == "" {
		return
	}
	req, err := ReadStopRequest(lockPath)
	if err != nil || req.RequestID != requestID {
		return
	}
	_ = os.Remove(StopPath(lockPath))
}

// WatchStop polls for a cooperative stop request targeting instanceID and
// invokes onStop once when matched. Stale, malformed, or wrong-instance
// requests are ignored.
func WatchStop(ctx context.Context, lockPath, instanceID string, poll time.Duration, onStop func()) {
	if instanceID == "" || onStop == nil {
		return
	}
	if poll <= 0 {
		poll = 50 * time.Millisecond
	}
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			req, err := ReadStopRequest(lockPath)
			if err != nil || req.RequestID == "" {
				continue
			}
			if req.TargetInstanceID == instanceID {
				onStop()
				return
			}
		}
	}
}

// AcquireWithRetry tries to acquire path, retrying on ErrLocked until timeout
// elapses or ctx is cancelled. When timeout <= 0, it tries once and returns
// ErrLocked immediately if held.
func AcquireWithRetry(ctx context.Context, path string, timeout time.Duration) (*Lock, error) {
	if timeout <= 0 {
		return Acquire(path)
	}
	return acquireBounded(ctx, path, time.Now().Add(timeout))
}

// AcquireWithReplace acquires lockPath, gracefully replacing a verified
// existing lock holder if needed. Concurrent replacements are serialized via
// ReplaceLockPath. Never hard-kills any process; fails closed on timeout or
// unverifiable holder.
func AcquireWithReplace(ctx context.Context, lockPath string, timeout time.Duration) (*Lock, InstanceMeta, error) {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	deadline := time.Now().Add(timeout)

	// Step 1: serialize concurrent --replace invocations.
	replaceLock, err := acquireBounded(ctx, ReplaceLockPath(lockPath), deadline)
	if err != nil {
		if errors.Is(err, ErrLocked) {
			return nil, InstanceMeta{}, fmt.Errorf("%w: another replacement is in progress", ErrReplaceTimeout)
		}
		return nil, InstanceMeta{}, err
	}
	defer replaceLock.Close()

	// Step 2: fast path if no instance currently holds the lock.
	if lock, err := Acquire(lockPath); err == nil {
		meta := NewInstanceMeta()
		_ = WriteMeta(lockPath, meta)
		return lock, meta, nil
	} else if !errors.Is(err, ErrLocked) {
		return nil, InstanceMeta{}, err
	}

	// Step 3: verify current lock holder metadata before requesting stop.
	// On each poll we also retry Acquire(lockPath) so transient exclusive
	// holders (e.g. a finishing instance or a Windows AV/indexer handle) are
	// recovered seamlessly instead of failing with ErrUnverifiedInstance.
	lock, targetMeta, err := waitForMetaOrAcquire(ctx, lockPath, deadline)
	if err != nil {
		return nil, InstanceMeta{}, err
	}
	if lock != nil {
		meta := NewInstanceMeta()
		_ = WriteMeta(lockPath, meta)
		return lock, meta, nil
	}

	// Step 4: send matching stop request and wait for graceful release.
	reqID := NewID()
	req := StopRequest{
		RequestID:        reqID,
		TargetInstanceID: targetMeta.InstanceID,
		RequesterPID:     os.Getpid(),
		RequestedAt:      time.Now().UTC().Format(time.RFC3339Nano),
	}
	if err := WriteStopRequest(lockPath, req); err != nil {
		return nil, InstanceMeta{}, fmt.Errorf("write stop request: %w", err)
	}
	defer RemoveStopRequestIfMatch(lockPath, reqID)

	lock, err = acquireBounded(ctx, lockPath, deadline)
	if err != nil {
		if errors.Is(err, ErrLocked) {
			return nil, InstanceMeta{}, ErrReplaceTimeout
		}
		return nil, InstanceMeta{}, err
	}

	meta := NewInstanceMeta()
	_ = WriteMeta(lockPath, meta)
	return lock, meta, nil
}

func waitForMetaOrAcquire(ctx context.Context, lockPath string, deadline time.Time) (*Lock, InstanceMeta, error) {
	// Allow a bounded window in case the holder is writing .meta right now or
	// an external transient handle (e.g. Windows AV/indexer) briefly holds the file.
	metaDeadline := time.Now().Add(2 * time.Second)
	if deadline.Before(metaDeadline) {
		metaDeadline = deadline
	}
	for {
		if lock, err := Acquire(lockPath); err == nil {
			return lock, InstanceMeta{}, nil
		} else if !errors.Is(err, ErrLocked) {
			return nil, InstanceMeta{}, err
		}
		if meta, err := ReadMeta(lockPath); err == nil && meta.InstanceID != "" {
			return nil, meta, nil
		}
		if !time.Now().Before(metaDeadline) {
			return nil, InstanceMeta{}, ErrUnverifiedInstance
		}
		if err := sleepPoll(ctx, 20*time.Millisecond); err != nil {
			return nil, InstanceMeta{}, err
		}
	}
}

func acquireBounded(ctx context.Context, path string, deadline time.Time) (*Lock, error) {
	for {
		lock, err := Acquire(path)
		if err == nil {
			return lock, nil
		}
		if !errors.Is(err, ErrLocked) {
			return nil, err
		}
		if !time.Now().Before(deadline) {
			return nil, ErrLocked
		}
		if err := sleepPoll(ctx, 25*time.Millisecond); err != nil {
			return nil, err
		}
	}
}

func sleepPoll(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func writeJSONAtomic(path string, v any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".lockmeta-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	_ = tmp.Chmod(0o600)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return RenameReplacing(tmpName, path)
}

// RenameReplacing is os.Rename for a state file another process may be reading.
func RenameReplacing(from, to string) error { return renameReplacing(from, to, os.Rename) }

// renameReplacing retries while the target is refused: Windows does not replace
// a file another process has open, and the holder reads these files often.
func renameReplacing(from, to string, rename func(string, string) error) error {
	var err error
	for attempt := 0; attempt < 50; attempt++ {
		if err = rename(from, to); err == nil || !errors.Is(err, fs.ErrPermission) && !isSharingViolation(err) {
			return err
		}
		time.Sleep(20 * time.Millisecond)
	}
	return err
}
