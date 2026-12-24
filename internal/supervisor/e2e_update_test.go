package supervisor

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/update"
)

const testTargetSrc = `package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

var ver = "0.0.0"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Printf("wifisentinel version %s\n", ver)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "self-test" {
		fmt.Println("{\"ok\":true}")
		return
	}
	// Simulated "run" mode.
	markerDir := os.Getenv("E2E_MARKER_DIR")
	if markerDir != "" {
		f, _ := os.OpenFile(filepath.Join(markerDir, "runs.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if f != nil {
			fmt.Fprintf(f, "start:%s\n", ver)
			f.Close()
		}
	}
	if os.Getenv("E2E_CRASH_VER") == ver {
		os.Exit(1)
	}
	if os.Getenv("E2E_HANDOFF_VER") == ver {
		// Swap the staged v3 binary into our own path using Windows-safe
		// two-step rename (current -> .old-<ver>, staged -> current) and exit 75.
		staged := os.Getenv("E2E_STAGED_NEXT")
		exePath, _ := os.Executable()
		backupPath := exePath + ".old-" + ver
		if staged != "" && exePath != "" {
			_ = os.Remove(backupPath)
			if err := os.Rename(exePath, backupPath); err != nil {
				fmt.Fprintf(os.Stderr, "handoff backup rename failed: %v\n", err)
				os.Exit(1)
			}
			if err := os.Rename(staged, exePath); err != nil {
				_ = os.Rename(backupPath, exePath)
				fmt.Fprintf(os.Stderr, "handoff install rename failed: %v\n", err)
				os.Exit(1)
			}
		}
		os.Exit(75)
	}
	// Stay alive past the short test health window so supervisor marks healthy.
	time.Sleep(300 * time.Millisecond)
	fmt.Printf("RUN_OK_%s\n", ver)
}
`

func buildE2EBinary(t *testing.T, srcDir, outPath, ver string) []byte {
	t.Helper()
	cmd := exec.Command("go", "build", "-ldflags", "-X main.ver="+ver, "-o", outPath, ".")
	cmd.Dir = srcDir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build test binary v%s: %v\n%s", ver, err, out)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read built binary: %v", err)
	}
	return data
}

func packReleaseArchive(t *testing.T, goos string, binBytes []byte) []byte {
	t.Helper()
	binName := update.BinaryName(goos)
	if goos == "windows" {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, err := zw.Create(binName)
		if err != nil {
			t.Fatalf("zip create: %v", err)
		}
		if _, err := w.Write(binBytes); err != nil {
			t.Fatalf("zip write: %v", err)
		}
		if err := zw.Close(); err != nil {
			t.Fatalf("zip close: %v", err)
		}
		return buf.Bytes()
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: binName, Mode: 0o755, Size: int64(len(binBytes))}); err != nil {
		t.Fatalf("tar header: %v", err)
	}
	if _, err := tw.Write(binBytes); err != nil {
		t.Fatalf("tar write: %v", err)
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar close: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gz close: %v", err)
	}
	return buf.Bytes()
}

// TestE2EAutoUpdateSuccessCrashRollbackAndConsecutiveHandoff builds real
// executable binaries in t.TempDir() and exercises the full update lifecycle
// (soak -> download -> SHA-256 -> version -> self-test -> swap -> foreground
// supervisor -> health completion / crash rollback / consecutive v1->v2->v3)
// without touching GitHub or any real user files.
func TestE2EAutoUpdateSuccessCrashRollbackAndConsecutiveHandoff(t *testing.T) {
	srcDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(srcDir, "go.mod"), []byte("module e2etest\n\ngo 1.21\n"), 0o600); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "main.go"), []byte(testTargetSrc), 0o600); err != nil {
		t.Fatalf("write main.go: %v", err)
	}

	buildDir := t.TempDir()
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	v1Bytes := buildE2EBinary(t, srcDir, filepath.Join(buildDir, "v1"+ext), "0.7.0")
	v2Bytes := buildE2EBinary(t, srcDir, filepath.Join(buildDir, "v2"+ext), "0.7.1")
	v3Bytes := buildE2EBinary(t, srcDir, filepath.Join(buildDir, "v3"+ext), "0.7.2")

	v2Arch := packReleaseArchive(t, runtime.GOOS, v2Bytes)
	v2AssetName := update.AssetName("0.7.1", runtime.GOOS, runtime.GOARCH)
	v2CS := update.SHA256Bytes(v2Arch) + "  " + v2AssetName + "\n"

	var mu sync.Mutex
	curTag := "v0.7.1"
	curAssetName := v2AssetName
	curArch := v2Arch
	curCS := v2CS

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		tag, aName, arch, cs := curTag, curAssetName, curArch, curCS
		mu.Unlock()

		switch r.URL.Path {
		case "/releases/latest":
			_ = json.NewEncoder(w).Encode(update.ReleaseFull{
				TagName: tag,
				HTMLURL: srvURL + "/releases/tag/" + tag,
				Assets: []update.Asset{
					{Name: "checksums.txt", BrowserDownloadURL: srvURL + "/dl/checksums.txt"},
					{Name: aName, BrowserDownloadURL: srvURL + "/dl/" + aName},
				},
			})
		case "/dl/checksums.txt":
			_, _ = w.Write([]byte(cs))
		case "/dl/" + aName:
			_, _ = w.Write(arch)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	// Scenario 1: Happy path (0.7.0 -> 0.7.1 via --apply, no 72h wait),
	// health window completes, update-pending.json and machine.json.pre-update cleaned,
	// config.yaml untouched.
	t.Run("apply_and_healthy_completion", func(t *testing.T) {
		work := t.TempDir()
		stateDir := filepath.Join(work, "state")
		_ = os.MkdirAll(stateDir, 0o700)
		exePath := filepath.Join(work, "wifisentinel"+ext)
		cfgPath := filepath.Join(work, "config.yaml")
		machinePath := filepath.Join(stateDir, "machine.json")

		_ = os.WriteFile(exePath, v1Bytes, 0o755)
		_ = os.WriteFile(cfgPath, []byte("interval_sec: 15\n"), 0o600)
		_ = os.WriteFile(machinePath, []byte(`{"state":"healthy"}`), 0o600)

		res, err := update.StageAndApply(context.Background(), update.ApplyOptions{
			CurrentVersion:   "0.7.0",
			ExePath:          exePath,
			StateDir:         stateDir,
			ApplyNow:         true,
			AllowNonOfficial: true,
			HealthWindow:     100 * time.Millisecond,
			Download: update.DownloadOptions{
				BaseURL:              srv.URL + "/releases/latest",
				AllowInsecureTestURL: true,
			},
		})
		if err != nil || !res.Applied || res.ToVersion != "0.7.1" {
			t.Fatalf("StageAndApply = (%+v, %v)", res, err)
		}

		t.Setenv("E2E_MARKER_DIR", work)
		t.Setenv("E2E_CRASH_VER", "")
		t.Setenv("E2E_HANDOFF_VER", "")

		var out bytes.Buffer
		code := Run(context.Background(), Options{
			BinaryPath:   exePath,
			Args:         []string{"run"},
			StateDir:     stateDir,
			HealthWindow: 100 * time.Millisecond,
			Stdout:       &out,
			Stderr:       &bytes.Buffer{},
		})
		if code != 0 || !strings.Contains(out.String(), "RUN_OK_0.7.1") {
			t.Fatalf("supervisor Run = code=%d out=%q", code, out.String())
		}
		if _, ok := update.LoadPending(stateDir); ok {
			t.Fatal("update-pending.json should be cleaned after health window")
		}
		gotCfg, _ := os.ReadFile(cfgPath)
		if string(gotCfg) != "interval_sec: 15\n" {
			t.Fatalf("config.yaml was modified: %q", gotCfg)
		}
	})

	// Scenario 2: Crashing v2 (exit 1) triggers automatic rollback to v1,
	// restores machine.json, blacklists v2, and runs v1 cleanly.
	t.Run("crash_triggers_rollback_and_blacklist", func(t *testing.T) {
		work := t.TempDir()
		stateDir := filepath.Join(work, "state")
		_ = os.MkdirAll(stateDir, 0o700)
		exePath := filepath.Join(work, "wifisentinel"+ext)
		machinePath := filepath.Join(stateDir, "machine.json")

		_ = os.WriteFile(exePath, v1Bytes, 0o755)
		_ = os.WriteFile(machinePath, []byte(`{"state":"healthy","gen":"v1"}`), 0o600)

		if _, err := update.StageAndApply(context.Background(), update.ApplyOptions{
			CurrentVersion:   "0.7.0",
			ExePath:          exePath,
			StateDir:         stateDir,
			ApplyNow:         true,
			AllowNonOfficial: true,
			HealthWindow:     5 * time.Second,
			Download: update.DownloadOptions{
				BaseURL:              srv.URL + "/releases/latest",
				AllowInsecureTestURL: true,
			},
		}); err != nil {
			t.Fatalf("StageAndApply: %v", err)
		}

		// Simulate v2 mutating machine.json before crashing.
		_ = os.WriteFile(machinePath, []byte(`{"state":"init","gen":"v2-bad"}`), 0o600)

		t.Setenv("E2E_MARKER_DIR", work)
		t.Setenv("E2E_CRASH_VER", "0.7.1")
		t.Setenv("E2E_HANDOFF_VER", "")

		var out bytes.Buffer
		var rbFrom, rbTo string
		code := Run(context.Background(), Options{
			BinaryPath:   exePath,
			Args:         []string{"run"},
			StateDir:     stateDir,
			HealthWindow: 5 * time.Second,
			Stdout:       &out,
			Stderr:       &bytes.Buffer{},
			OnRollback: func(failedVer, restoredVer string) {
				rbTo, rbFrom = failedVer, restoredVer
			},
		})
		if code != 0 || !strings.Contains(out.String(), "RUN_OK_0.7.0") {
			t.Fatalf("rollback restart failed: code=%d out=%q", code, out.String())
		}
		if rbTo != "0.7.1" || rbFrom != "0.7.0" {
			t.Fatalf("OnRollback = (%q, %q), want (0.7.1, 0.7.0)", rbTo, rbFrom)
		}
		if !update.IsBlacklisted(stateDir, "0.7.1") {
			t.Fatal("0.7.1 must be blacklisted after crash")
		}
		gotMachine, _ := os.ReadFile(machinePath)
		if string(gotMachine) != `{"state":"healthy","gen":"v1"}` {
			t.Fatalf("machine.json was not restored: %q", gotMachine)
		}
	})

	// Scenario 3: Consecutive update v1 -> v2 -> v3 via exit 75 handoff
	// (tests versioned .old-<ver> backups and depth-1 supervisor reuse).
	t.Run("consecutive_v1_v2_v3_handoff", func(t *testing.T) {
		work := t.TempDir()
		stateDir := filepath.Join(work, "state")
		_ = os.MkdirAll(stateDir, 0o700)
		exePath := filepath.Join(work, "wifisentinel"+ext)
		stagedV3 := filepath.Join(work, "wifisentinel"+ext+".new-0.7.2.9999")

		_ = os.WriteFile(exePath, v1Bytes, 0o755)
		_ = os.WriteFile(stagedV3, v3Bytes, 0o755)

		if _, err := update.StageAndApply(context.Background(), update.ApplyOptions{
			CurrentVersion:   "0.7.0",
			ExePath:          exePath,
			StateDir:         stateDir,
			ApplyNow:         true,
			AllowNonOfficial: true,
			HealthWindow:     100 * time.Millisecond,
			Download: update.DownloadOptions{
				BaseURL:              srv.URL + "/releases/latest",
				AllowInsecureTestURL: true,
			},
		}); err != nil {
			t.Fatalf("StageAndApply v1->v2: %v", err)
		}

		t.Setenv("E2E_MARKER_DIR", work)
		t.Setenv("E2E_CRASH_VER", "")
		t.Setenv("E2E_HANDOFF_VER", "0.7.1")
		t.Setenv("E2E_STAGED_NEXT", stagedV3)

		var out bytes.Buffer
		code := Run(context.Background(), Options{
			BinaryPath:   exePath,
			Args:         []string{"run"},
			StateDir:     stateDir,
			HealthWindow: 100 * time.Millisecond,
			Stdout:       &out,
			Stderr:       &bytes.Buffer{},
		})
		if code != 0 || !strings.Contains(out.String(), "RUN_OK_0.7.2") {
			t.Fatalf("v1->v2->v3 handoff failed: code=%d out=%q", code, out.String())
		}
		runs, _ := os.ReadFile(filepath.Join(work, "runs.log"))
		if !strings.Contains(string(runs), "start:0.7.1") || !strings.Contains(string(runs), "start:0.7.2") {
			t.Fatalf("expected both 0.7.1 and 0.7.2 to run, got:\n%s", runs)
		}
	})
}
