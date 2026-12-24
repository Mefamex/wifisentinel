package lockfile

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAcquireAndIsLockedAndRelease(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "ws.lock")

	if IsLocked(lockPath) {
		t.Fatal("non-existent lock reported locked")
	}

	l1, err := Acquire(lockPath)
	if err != nil {
		t.Fatalf("Acquire 1: %v", err)
	}
	if !IsLocked(lockPath) {
		t.Fatal("acquired lock reported unlocked")
	}
	if _, err := Acquire(lockPath); !errors.Is(err, ErrLocked) {
		t.Fatalf("second Acquire = %v, want ErrLocked", err)
	}
	if err := l1.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if IsLocked(lockPath) {
		t.Fatal("released lock still reported locked")
	}

	l2, err := Acquire(lockPath)
	if err != nil {
		t.Fatalf("Acquire after release: %v", err)
	}
	_ = l2.Close()
}

func TestAcquireWithReplaceNoExisting(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "ws.lock")
	l, meta, err := AcquireWithReplace(context.Background(), lockPath, 2*time.Second)
	if err != nil {
		t.Fatalf("AcquireWithReplace: %v", err)
	}
	defer func() {
		RemoveMetaIfMatch(lockPath, meta.InstanceID)
		_ = l.Close()
	}()
	if meta.InstanceID == "" {
		t.Fatal("empty instanceID")
	}
	read, err := ReadMeta(lockPath)
	if err != nil || read.InstanceID != meta.InstanceID {
		t.Fatalf("ReadMeta = (%+v, %v), want %q", read, err, meta.InstanceID)
	}
}

func TestAcquireWithReplaceStopsExistingAndCleansUp(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "ws.lock")
	l1, err := Acquire(lockPath)
	if err != nil {
		t.Fatalf("Acquire 1: %v", err)
	}
	meta1 := NewInstanceMeta()
	if err := WriteMeta(lockPath, meta1); err != nil {
		t.Fatalf("WriteMeta: %v", err)
	}

	ctx1, cancel1 := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go WatchStop(ctx1, lockPath, meta1.InstanceID, 10*time.Millisecond, func() {
		cancel1()
	})
	go func() {
		<-ctx1.Done()
		RemoveMetaIfMatch(lockPath, meta1.InstanceID)
		_ = l1.Close()
		close(stopped)
	}()

	l2, meta2, err := AcquireWithReplace(context.Background(), lockPath, 3*time.Second)
	if err != nil {
		t.Fatalf("AcquireWithReplace: %v", err)
	}
	defer func() {
		RemoveMetaIfMatch(lockPath, meta2.InstanceID)
		_ = l2.Close()
	}()

	<-stopped
	if meta2.InstanceID == meta1.InstanceID {
		t.Fatal("replacement reused old instanceID")
	}
	if _, err := os.Stat(StopPath(lockPath)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stop request not cleaned up: %v", err)
	}
}

func TestAcquireWithReplaceUnverifiedHolderFailsClosed(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "ws.lock")
	l1, err := Acquire(lockPath)
	if err != nil {
		t.Fatalf("Acquire 1: %v", err)
	}
	defer l1.Close()

	// No .meta written (simulates older version or foreign holder).
	_, _, err = AcquireWithReplace(context.Background(), lockPath, 300*time.Millisecond)
	if !errors.Is(err, ErrUnverifiedInstance) {
		t.Fatalf("err = %v, want ErrUnverifiedInstance", err)
	}
}

func TestAcquireWithReplaceTimeoutFailsClosed(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "ws.lock")
	l1, err := Acquire(lockPath)
	if err != nil {
		t.Fatalf("Acquire 1: %v", err)
	}
	defer l1.Close()
	meta1 := NewInstanceMeta()
	_ = WriteMeta(lockPath, meta1)

	// Holder ignores stop request -> replacement must time out cleanly without killing.
	_, _, err = AcquireWithReplace(context.Background(), lockPath, 200*time.Millisecond)
	if !errors.Is(err, ErrReplaceTimeout) {
		t.Fatalf("err = %v, want ErrReplaceTimeout", err)
	}
	if _, statErr := os.Stat(StopPath(lockPath)); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("timed-out stop request not cleaned up: %v", statErr)
	}
}

func TestWatchStopIgnoresStaleAndWrongInstance(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "ws.lock")
	_ = WriteStopRequest(lockPath, StopRequest{
		RequestID:        NewID(),
		TargetInstanceID: "other-instance",
	})

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	var fired atomic.Bool
	WatchStop(ctx, lockPath, "my-instance", 10*time.Millisecond, func() {
		fired.Store(true)
	})
	if fired.Load() {
		t.Fatal("WatchStop fired for wrong target_instance_id")
	}
}

func TestConcurrentReplaceNeverOverlaps(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "ws.lock")
	var active atomic.Int32
	var maxActive atomic.Int32
	var wg sync.WaitGroup

	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l, meta, err := AcquireWithReplace(context.Background(), lockPath, 5*time.Second)
			if err != nil {
				t.Errorf("AcquireWithReplace: %v", err)
				return
			}
			cur := active.Add(1)
			for {
				prev := maxActive.Load()
				if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
					break
				}
			}

			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			go WatchStop(ctx, lockPath, meta.InstanceID, 10*time.Millisecond, cancel)
			<-ctx.Done()
			cancel()

			active.Add(-1)
			RemoveMetaIfMatch(lockPath, meta.InstanceID)
			_ = l.Close()
		}()
	}
	wg.Wait()
	if got := maxActive.Load(); got > 1 {
		t.Fatalf("max concurrent lock holders = %d, want <= 1", got)
	}
}

func TestCloseNilAndDoubleClose(t *testing.T) {
	var nilLock *Lock
	if err := nilLock.Close(); err != nil {
		t.Fatalf("nil Close = %v, want nil", err)
	}

	lockPath := filepath.Join(t.TempDir(), "double.lock")
	l, err := Acquire(lockPath)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	if err := l.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := l.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

func TestInvalidPathAcquireAndIsLocked(t *testing.T) {
	badPath := filepath.Join(t.TempDir(), "bad\x00.lock")
	if _, err := Acquire(badPath); err == nil {
		t.Fatal("Acquire with NUL path succeeded, want error")
	}
	if IsLocked(badPath) {
		t.Fatal("IsLocked with NUL path = true, want false")
	}

	missingParent := filepath.Join(t.TempDir(), "nonexistent", "ws.lock")
	if _, err := Acquire(missingParent); err == nil || errors.Is(err, ErrLocked) {
		t.Fatalf("Acquire missing parent = %v, want non-ErrLocked error", err)
	}
}

func TestMetaAndStopRequestEdgeCases(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "nested", "ws.lock")

	// Missing files.
	if _, err := ReadMeta(lockPath); err == nil {
		t.Fatal("ReadMeta missing file succeeded")
	}
	if _, err := ReadStopRequest(lockPath); err == nil {
		t.Fatal("ReadStopRequest missing file succeeded")
	}

	// Empty ID guards do not panic or delete.
	RemoveMetaIfMatch(lockPath, "")
	RemoveStopRequestIfMatch(lockPath, "")

	// Write creates parent directory atomically.
	meta := InstanceMeta{InstanceID: "inst-1", PID: 123}
	if err := WriteMeta(lockPath, meta); err != nil {
		t.Fatalf("WriteMeta: %v", err)
	}
	// Non-matching ID must preserve meta.
	RemoveMetaIfMatch(lockPath, "inst-other")
	if got, err := ReadMeta(lockPath); err != nil || got.InstanceID != "inst-1" {
		t.Fatalf("meta unexpectedly removed or corrupted: %+v, %v", got, err)
	}
	RemoveMetaIfMatch(lockPath, "inst-1")
	if _, err := os.Stat(MetaPath(lockPath)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("meta not removed: %v", err)
	}

	req := StopRequest{RequestID: "req-1", TargetInstanceID: "inst-1"}
	if err := WriteStopRequest(lockPath, req); err != nil {
		t.Fatalf("WriteStopRequest: %v", err)
	}
	RemoveStopRequestIfMatch(lockPath, "req-other")
	if got, err := ReadStopRequest(lockPath); err != nil || got.RequestID != "req-1" {
		t.Fatalf("stop request unexpectedly removed: %+v, %v", got, err)
	}
	RemoveStopRequestIfMatch(lockPath, "req-1")
	if _, err := os.Stat(StopPath(lockPath)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stop request not removed: %v", err)
	}

	// Corrupt JSON files return parse error.
	_ = os.WriteFile(MetaPath(lockPath), []byte("{bad"), 0o600)
	if _, err := ReadMeta(lockPath); err == nil {
		t.Fatal("ReadMeta corrupt JSON succeeded")
	}
	_ = os.WriteFile(StopPath(lockPath), []byte("{bad"), 0o600)
	if _, err := ReadStopRequest(lockPath); err == nil {
		t.Fatal("ReadStopRequest corrupt JSON succeeded")
	}
}

func TestWatchStopEdgeCases(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "ws.lock")
	// Empty instanceID or nil callback returns immediately.
	WatchStop(context.Background(), lockPath, "", 0, func() { t.Fatal("should not fire") })
	WatchStop(context.Background(), lockPath, "id", 0, nil)

	// Corrupt stop file and empty request_id are ignored until context cancels.
	_ = os.WriteFile(StopPath(lockPath), []byte("not json"), 0o600)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Millisecond)
	defer cancel()
	fired := false
	WatchStop(ctx, lockPath, "id-1", 0, func() { fired = true })
	if fired {
		t.Fatal("WatchStop fired on corrupt file")
	}
}

func TestAcquireWithReplaceEdgeCases(t *testing.T) {
	// Default timeout (<=0) acquires unlocked file cleanly.
	lockPath := filepath.Join(t.TempDir(), "default.lock")
	l, meta, err := AcquireWithReplace(context.Background(), lockPath, 0)
	if err != nil {
		t.Fatalf("AcquireWithReplace(0): %v", err)
	}
	RemoveMetaIfMatch(lockPath, meta.InstanceID)
	_ = l.Close()

	// Replace lock held by another replacer -> ErrReplaceTimeout.
	lockPath2 := filepath.Join(t.TempDir(), "busy-replace.lock")
	rl, err := Acquire(ReplaceLockPath(lockPath2))
	if err != nil {
		t.Fatalf("Acquire replace lock: %v", err)
	}
	_, _, err = AcquireWithReplace(context.Background(), lockPath2, 80*time.Millisecond)
	_ = rl.Close()
	if !errors.Is(err, ErrReplaceTimeout) {
		t.Fatalf("busy replace lock err = %v, want ErrReplaceTimeout", err)
	}

	// Pre-cancelled context while lock is held -> context.Canceled.
	lockPath3 := filepath.Join(t.TempDir(), "cancel.lock")
	l3, err := Acquire(lockPath3)
	if err != nil {
		t.Fatalf("Acquire l3: %v", err)
	}
	defer l3.Close()
	_ = WriteMeta(lockPath3, NewInstanceMeta())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err = AcquireWithReplace(ctx, lockPath3, time.Second)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled AcquireWithReplace err = %v, want context.Canceled", err)
	}

	// Lock released during waitForMeta (no meta written) -> acquires promptly
	// as soon as the holder releases without waiting for the full meta window.
	lockPath4 := filepath.Join(t.TempDir(), "released-during-wait.lock")
	l4, err := Acquire(lockPath4)
	if err != nil {
		t.Fatalf("Acquire l4: %v", err)
	}
	released := make(chan struct{})
	go func() {
		time.Sleep(300 * time.Millisecond)
		_ = l4.Close()
		close(released)
	}()
	l5, meta5, err := AcquireWithReplace(context.Background(), lockPath4, 2*time.Second)
	<-released
	if err != nil {
		t.Fatalf("AcquireWithReplace after transient release: %v", err)
	}
	RemoveMetaIfMatch(lockPath4, meta5.InstanceID)
	_ = l5.Close()
}

func TestAcquireWithRetryTransientContention(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "retry.lock")
	holder, err := Acquire(lockPath)
	if err != nil {
		t.Fatalf("Acquire holder: %v", err)
	}

	// Zero timeout fails immediately (normal `run` behavior).
	start := time.Now()
	if _, err := AcquireWithRetry(context.Background(), lockPath, 0); !errors.Is(err, ErrLocked) {
		t.Fatalf("AcquireWithRetry(0) = %v, want ErrLocked", err)
	}
	// Fail-fast bound: well below the 5s supervised retry window (a regression
	// would wait ~5s) but wide enough for loaded -race CI runners.
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("AcquireWithRetry(0) waited too long: %v", elapsed)
	}

	// Bounded retry succeeds once transient holder releases after 300ms.
	go func() {
		time.Sleep(300 * time.Millisecond)
		_ = holder.Close()
	}()
	l2, err := AcquireWithRetry(context.Background(), lockPath, 2*time.Second)
	if err != nil {
		t.Fatalf("AcquireWithRetry(2s) after 300ms hold: %v", err)
	}
	_ = l2.Close()
}

func TestAcquireWithReplaceTransientNoMetaBeyond500ms(t *testing.T) {
	// Simulates a transient external exclusive holder (e.g. AV/indexer on Windows)
	// holding the lock for 650ms with no .meta file, while replace timeout is 2s.
	lockPath := filepath.Join(t.TempDir(), "transient-650ms.lock")
	holder, err := Acquire(lockPath)
	if err != nil {
		t.Fatalf("Acquire holder: %v", err)
	}
	go func() {
		time.Sleep(650 * time.Millisecond)
		_ = holder.Close()
	}()
	l, meta, err := AcquireWithReplace(context.Background(), lockPath, 2*time.Second)
	if err != nil {
		t.Fatalf("AcquireWithReplace failed on transient 650ms hold: %v", err)
	}
	RemoveMetaIfMatch(lockPath, meta.InstanceID)
	_ = l.Close()
}
