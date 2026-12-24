//go:build windows

package lockfile

import (
	"context"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestWindowsExclusiveHandleTransientContention opens the lock file with a raw
// non-shared Win32 handle (simulating an antivirus scanner or search indexer
// briefly opening the file right after release, causing ERROR_SHARING_VIOLATION)
// and verifies that both AcquireWithRetry and AcquireWithReplace recover cleanly.
func TestWindowsExclusiveHandleTransientContention(t *testing.T) {
	openExclusive := func(path string) syscall.Handle {
		t.Helper()
		ptr, err := syscall.UTF16PtrFromString(path)
		if err != nil {
			t.Fatalf("UTF16PtrFromString: %v", err)
		}
		h, err := syscall.CreateFile(
			ptr,
			syscall.GENERIC_READ|syscall.GENERIC_WRITE,
			0, // no sharing -> triggers ERROR_SHARING_VIOLATION on other callers
			nil,
			syscall.OPEN_ALWAYS,
			syscall.FILE_ATTRIBUTE_NORMAL,
			0,
		)
		if err != nil {
			t.Fatalf("CreateFile exclusive: %v", err)
		}
		return h
	}

	t.Run("AcquireWithRetry", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "win-retry.lock")
		h := openExclusive(p)
		go func() {
			time.Sleep(300 * time.Millisecond)
			_ = syscall.CloseHandle(h)
		}()
		l, err := AcquireWithRetry(context.Background(), p, 2*time.Second)
		if err != nil {
			t.Fatalf("AcquireWithRetry failed under Windows sharing violation: %v", err)
		}
		_ = l.Close()
	})

	t.Run("AcquireWithReplace", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "win-replace.lock")
		h := openExclusive(p)
		go func() {
			time.Sleep(300 * time.Millisecond)
			_ = syscall.CloseHandle(h)
		}()
		l, meta, err := AcquireWithReplace(context.Background(), p, 2*time.Second)
		if err != nil {
			t.Fatalf("AcquireWithReplace failed under Windows sharing violation: %v", err)
		}
		RemoveMetaIfMatch(p, meta.InstanceID)
		_ = l.Close()
	})
}
