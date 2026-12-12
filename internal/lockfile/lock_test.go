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
