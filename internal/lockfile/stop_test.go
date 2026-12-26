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
	defer holder.Close()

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
	go WatchStop(watchCtx, path, meta.InstanceID, 10*time.Millisecond, func() { holder.Close() })
	if err := StopHolder(ctx, path, 5*time.Second); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if IsLocked(path) {
		t.Fatal("lock still held after stop")
	}
}
