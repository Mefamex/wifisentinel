package supervisor

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/update"
)

// TestSupervisorHelperProcess is invoked as a subprocess by supervisor tests
// when GO_WANT_SUPERVISOR_HELPER=1 is set.
func TestSupervisorHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_SUPERVISOR_HELPER") != "1" {
		return
	}
	mode := os.Getenv("SUPERVISOR_HELPER_MODE")
	stateDir := os.Getenv("SUPERVISOR_HELPER_STATEDIR")
	markerFile := os.Getenv("SUPERVISOR_HELPER_MARKER")

	// Read our own binary content (or mode file) so swap/rollback can change behavior.
	if markerFile != "" {
		if data, err := os.ReadFile(markerFile); err == nil {
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			if len(lines) > 0 && lines[0] != "" {
				mode = lines[0]
			}
		}
	}

	switch {
	case strings.HasPrefix(mode, "newer:"):
		// An `update --apply` installs 9.9.9 while this child runs.
		_ = update.SavePending(stateDir, update.PendingUpdate{FromVersion: "0.7.1", ToVersion: "9.9.9"})
		if mode == "newer:crash" {
			_ = os.WriteFile(markerFile, []byte("sleep_ok:20\n"), 0o600)
			os.Exit(2)
		}
		time.Sleep(3 * time.Second)
		os.Exit(0)
	case strings.HasPrefix(mode, "sleep_ok:"):
		ms, _ := strconv.Atoi(strings.TrimPrefix(mode, "sleep_ok:"))
		time.Sleep(time.Duration(ms) * time.Millisecond)
		fmt.Println("HELPER_OK")
		os.Exit(0)
	case strings.HasPrefix(mode, "exit:"):
		code, _ := strconv.Atoi(strings.TrimPrefix(mode, "exit:"))
		if stateDir != "" {
			// Record that this mode ran.
			_ = os.WriteFile(filepath.Join(stateDir, "ran-"+strconv.Itoa(code)), []byte("1"), 0o600)
		}
		// If this is a handoff (75), switch marker to next version ("sleep_ok:50").
		if code == ExitUpdateHandoff && markerFile != "" {
			_ = os.WriteFile(markerFile, []byte("sleep_ok:50\n"), 0o600)
		}
		os.Exit(code)
	default:
		os.Exit(0)
	}
}

func TestLinuxPdeathsigLockedThreadChildSurvivesGoroutineScheduling(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux Pdeathsig + LockOSThread test")
	}

	t.Setenv("GO_WANT_SUPERVISOR_HELPER", "1")
	t.Setenv("SUPERVISOR_HELPER_MODE", "sleep_ok:350")

	var out, errBuf bytes.Buffer
	done := make(chan int, 1)
	go func() {
		code := Run(context.Background(), Options{
			BinaryPath:   os.Args[0],
			Args:         []string{"-test.run=TestSupervisorHelperProcess"},
			StateDir:     t.TempDir(),
			HealthWindow: 5 * time.Second,
			Stdout:       &out,
			Stderr:       &errBuf,
		})
		done <- code
	}()

	// Force heavy goroutine scheduling and OS thread churn while child runs.
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				runtime.Gosched()
			}
		}()
	}
	wg.Wait()

	select {
	case code := <-done:
		if code != 0 || !strings.Contains(out.String(), "HELPER_OK") {
			t.Fatalf("child killed or failed under LockOSThread: code=%d out=%q err=%q", code, out.String(), errBuf.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for supervised child")
	}
}

func TestSupervisorExitCodeClassification(t *testing.T) {
	helperArgs := []string{"-test.run=TestSupervisorHelperProcess"}

	t.Run("exit 4 (already running) never rolls back or blacklists", func(t *testing.T) {
		dir := t.TempDir()
		stateDir := filepath.Join(dir, "state")
		exe := filepath.Join(dir, "wifisentinel")
		cand := filepath.Join(dir, "wifisentinel.new-0.7.1.1")
		_ = os.WriteFile(exe, []byte("OLD"), 0o755)
		_ = os.WriteFile(cand, []byte("NEW"), 0o755)
		if _, err := update.SwapBinary(exe, cand, "0.7.0", "0.7.1", stateDir, 5*time.Second); err != nil {
			t.Fatalf("SwapBinary: %v", err)
		}

		t.Setenv("GO_WANT_SUPERVISOR_HELPER", "1")
		t.Setenv("SUPERVISOR_HELPER_MODE", "exit:4")
		t.Setenv("SUPERVISOR_HELPER_STATEDIR", stateDir)
		t.Setenv("SUPERVISOR_HELPER_MARKER", "")

		rolledBack := false
		code := Run(context.Background(), Options{
			BinaryPath:   os.Args[0],
			Args:         helperArgs,
			StateDir:     stateDir,
			HealthWindow: 5 * time.Second,
			Stdout:       &bytes.Buffer{},
			Stderr:       &bytes.Buffer{},
			OnRollback:   func(string, string) { rolledBack = true },
		})
		if code != ExitAlreadyRunning {
			t.Fatalf("exit code = %d, want %d", code, ExitAlreadyRunning)
		}
		if rolledBack || update.IsBlacklisted(stateDir, "0.7.1") {
			t.Fatalf("exit 4 must NOT trigger rollback or blacklist (rolledBack=%v)", rolledBack)
		}
	})

	t.Run("exit 2 (invalid config) rolls back, blacklists, and restarts previous version", func(t *testing.T) {
		dir := t.TempDir()
		stateDir := filepath.Join(dir, "state")
		exe := filepath.Join(dir, "wifisentinel")
		cand := filepath.Join(dir, "wifisentinel.new-0.7.1.1")
		_ = os.WriteFile(exe, []byte("OLD"), 0o755)
		_ = os.WriteFile(cand, []byte("NEW"), 0o755)
		if _, err := update.SwapBinary(exe, cand, "0.7.0", "0.7.1", stateDir, 5*time.Second); err != nil {
			t.Fatalf("SwapBinary: %v", err)
		}

		marker := filepath.Join(dir, "mode.txt")
		_ = os.WriteFile(marker, []byte("exit:2\n"), 0o600)

		t.Setenv("GO_WANT_SUPERVISOR_HELPER", "1")
		t.Setenv("SUPERVISOR_HELPER_MARKER", marker)
		t.Setenv("SUPERVISOR_HELPER_STATEDIR", stateDir)

		var gotFailed, gotRestored string
		var out bytes.Buffer
		code := Run(context.Background(), Options{
			BinaryPath:   os.Args[0],
			Args:         helperArgs,
			StateDir:     stateDir,
			HealthWindow: 5 * time.Second,
			Stdout:       &out,
			Stderr:       &bytes.Buffer{},
			OnRollback: func(failedVer, restoredVer string) {
				gotFailed, gotRestored = failedVer, restoredVer
				// After rollback, the restarted "old" version exits cleanly.
				_ = os.WriteFile(marker, []byte("sleep_ok:20\n"), 0o600)
			},
		})
		if code != 0 {
			t.Fatalf("code after rollback+restart = %d, want 0", code)
		}
		if gotFailed != "0.7.1" || gotRestored != "0.7.0" {
			t.Fatalf("OnRollback = (%q, %q), want (0.7.1, 0.7.0)", gotFailed, gotRestored)
		}
		if !update.IsBlacklisted(stateDir, "0.7.1") {
			t.Fatal("0.7.1 should be blacklisted after exit 2")
		}
		if !strings.Contains(out.String(), "HELPER_OK") {
			t.Fatalf("restarted previous version did not run cleanly: out=%q", out.String())
		}
	})

	t.Run("exit 75 (update handoff) launches next version in same supervisor", func(t *testing.T) {
		dir := t.TempDir()
		stateDir := filepath.Join(dir, "state")
		marker := filepath.Join(dir, "mode.txt")
		_ = os.WriteFile(marker, []byte("exit:75\n"), 0o600)

		t.Setenv("GO_WANT_SUPERVISOR_HELPER", "1")
		t.Setenv("SUPERVISOR_HELPER_MARKER", marker)
		t.Setenv("SUPERVISOR_HELPER_STATEDIR", stateDir)

		var out bytes.Buffer
		code := Run(context.Background(), Options{
			BinaryPath:   os.Args[0],
			Args:         helperArgs,
			StateDir:     stateDir,
			HealthWindow: 5 * time.Second,
			Stdout:       &out,
			Stderr:       &bytes.Buffer{},
		})
		if code != 0 || !strings.Contains(out.String(), "HELPER_OK") {
			t.Fatalf("exit 75 handoff failed: code=%d out=%q", code, out.String())
		}
	})
}

func TestSupervisorLeavesANewerUnstartedUpdateAlone(t *testing.T) {
	for _, mode := range []string{"newer:crash", "newer:healthy"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			stateDir := filepath.Join(dir, "state")
			if err := update.SavePending(stateDir, update.PendingUpdate{FromVersion: "0.7.0", ToVersion: "0.7.1"}); err != nil {
				t.Fatal(err)
			}
			marker := filepath.Join(dir, "mode.txt")
			_ = os.WriteFile(marker, []byte(mode+"\n"), 0o600)
			t.Setenv("GO_WANT_SUPERVISOR_HELPER", "1")
			t.Setenv("SUPERVISOR_HELPER_MARKER", marker)
			t.Setenv("SUPERVISOR_HELPER_STATEDIR", stateDir)

			// The window must elapse while the first child is still running, and
			// never for the restarted one (a -race child takes over 1 s to exit).
			window := time.Minute
			if mode == "newer:healthy" {
				window = 1500 * time.Millisecond
			}
			code := Run(context.Background(), Options{
				BinaryPath: os.Args[0], Args: []string{"-test.run=TestSupervisorHelperProcess"}, StateDir: stateDir,
				HealthWindow: window, Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{},
			})
			if code != 0 {
				t.Fatalf("code = %d", code)
			}
			if update.IsBlacklisted(stateDir, "9.9.9") {
				t.Fatal("an unstarted version was blacklisted")
			}
			if p, ok := update.LoadPending(stateDir); !ok || p.ToVersion != "9.9.9" {
				t.Fatalf("pending = %+v, %v; want 9.9.9 still unconfirmed", p, ok)
			}
		})
	}
}
