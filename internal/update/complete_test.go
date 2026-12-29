package update

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Mefamex/wifisentinel/internal/lockfile"
)

// Confirming one update must not delete the download of another in progress.
func TestCompletePendingKeepsFilesOfRunningApply(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "wifisentinel")
	candidate := exe + ".new-0.7.2.123"
	complete := func() {
		if err := SavePending(dir, PendingUpdate{ToVersion: "0.7.1", BinaryPath: exe}); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(candidate, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := CompletePending(dir); err != nil {
			t.Fatal(err)
		}
	}

	lock, err := lockfile.Acquire(filepath.Join(dir, applyLockFile))
	if err != nil {
		t.Fatal(err)
	}
	complete()
	if _, err := os.Stat(candidate); err != nil {
		t.Fatalf("download of the running apply was removed: %v", err)
	}
	if _, ok := LoadPending(dir); ok {
		t.Fatal("pending update not confirmed")
	}
	lock.Close()
	complete()
	if _, err := os.Stat(candidate); !os.IsNotExist(err) {
		t.Fatalf("leftover not cleaned without an apply: %v", err)
	}
}
