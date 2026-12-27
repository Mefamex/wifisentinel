package lockfile

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStopHolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "w.lock")
	ctx := context.Background()

	if err := StopHolder(ctx, path, time.Second); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("idle: err=%v, want ErrNotRunning", err)
	}

	holder, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}

	meta := NewInstanceMeta()
	if err := WriteMeta(path, meta); err != nil {
		t.Fatal(err)
	}

	// A holder that ignores the request is left running.
	if err := StopHolder(ctx, path, 200*time.Millisecond); !errors.Is(err, ErrStopTimeout) {
		t.Fatalf("deaf holder: err=%v, want ErrStopTimeout", err)
	}
	if !IsLocked(path) {
		t.Fatal("holder must keep its lock after a timeout")
	}
	if _, err := os.Stat(StopPath(path)); !os.IsNotExist(err) {
		t.Fatalf("stop request left behind: %v", err)
	}

	// A holder that watches for the request releases the lock.
	watchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	released := make(chan struct{})
	go WatchStop(watchCtx, path, meta.InstanceID, 10*time.Millisecond, func() {
		holder.Close()
		close(released)
	})
	if err := StopHolder(ctx, path, 5*time.Second); err != nil {
		t.Fatalf("stop: %v", err)
	}
	<-released
	if IsLocked(path) {
		t.Fatal("lock still held after stop")
	}
}

// An update handoff: the old version releases the lock and the next one takes
// it. `stop` must end that one too.
func TestStopHolderFollowsHandoff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "w.lock")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	old, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	first := NewInstanceMeta()
	if err := WriteMeta(path, first); err != nil {
		t.Fatal(err)
	}
	successorStopped := make(chan struct{})
	go WatchStop(ctx, path, first.InstanceID, 10*time.Millisecond, func() {
		old.Close()
		time.Sleep(300 * time.Millisecond)
		next, err := AcquireWithRetry(ctx, path, 5*time.Second)
		if err != nil {
			t.Error(err)
			return
		}
		second := NewInstanceMeta()
		_ = WriteMeta(path, second)
		go WatchStop(ctx, path, second.InstanceID, 10*time.Millisecond, func() {
			next.Close()
			close(successorStopped)
		})
	})

	if err := StopHolder(ctx, path, 10*time.Second); err != nil {
		t.Fatalf("stop: %v", err)
	}
	select {
	case <-successorStopped:
	case <-time.After(time.Second):
		t.Fatal("successor was left running")
	}
}

// The holder can change between reading its identity and asking it to stop (an
// update handoff reads as the old instance for a moment). The request follows.
func TestStopHolderRetargetsNewInstance(t *testing.T) {
	path := filepath.Join(t.TempDir(), "w.lock")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	holder, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteMeta(path, NewInstanceMeta()); err != nil { // stale identity
		t.Fatal(err)
	}
	next := NewInstanceMeta()
	go func() {
		time.Sleep(200 * time.Millisecond)
		_ = WriteMeta(path, next)
		WatchStop(ctx, path, next.InstanceID, 10*time.Millisecond, func() { holder.Close() })
	}()

	if err := StopHolder(ctx, path, 5*time.Second); err != nil {
		t.Fatalf("stop: %v", err)
	}
}
