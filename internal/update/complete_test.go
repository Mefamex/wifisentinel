package update

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/lockfile"
)

// Confirming an update waits for a running apply, confirms only its own
// version and never deletes an unfinished download.
func TestCompletePending(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "wifisentinel")
	download := exe + ".new-0.7.2.123"
	backup := exe + ".old-0.7.0"
	for _, f := range []string{download, backup} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := SavePending(dir, PendingUpdate{ToVersion: "0.7.1", BinaryPath: exe}); err != nil {
		t.Fatal(err)
	}
	exists := func(f string) bool { _, err := os.Stat(f); return err == nil }

	if err := CompletePending(dir, "0.7.0"); err != nil {
		t.Fatal(err)
	}
	if _, ok := LoadPending(dir); !ok || !exists(backup) {
		t.Fatal("another version's update was confirmed")
	}

	lock, err := lockfile.Acquire(filepath.Join(dir, applyLockFile))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- CompletePending(dir, "v0.7.1") }()
	select {
	case err := <-done:
		t.Fatalf("did not wait for the apply lock: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	lock.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, ok := LoadPending(dir); ok || exists(backup) {
		t.Fatal("update not confirmed")
	}
	if !exists(download) {
		t.Fatal("unfinished download removed")
	}
}
