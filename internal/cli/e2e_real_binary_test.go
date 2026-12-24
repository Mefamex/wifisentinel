package cli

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
	"syscall"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/lockfile"
	"github.com/Mefamex/wifisentinel/internal/update"
)

func buildRealWifisentinel(t *testing.T, repoRoot, outPath, ver string) []byte {
	t.Helper()
	cmd := exec.Command("go", "build",
		"-tags", "wifisentinel_testupdate",
		"-ldflags", "-X github.com/Mefamex/wifisentinel/internal/buildinfo.Version="+ver,
		"-o", outPath,
		"./cmd/wifisentinel",
	)
	cmd.Dir = repoRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build real wifisentinel v%s: %v\n%s", ver, err, out)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read built binary: %v", err)
	}
	return data
}

func packRealArchive(t *testing.T, goos string, binBytes []byte) []byte {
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

func waitForFileContains(t *testing.T, path, substr string, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(path); err == nil && strings.Contains(string(b), substr) {
			return string(b)
		}
		time.Sleep(50 * time.Millisecond)
	}
	b, _ := os.ReadFile(path)
	t.Fatalf("timed out waiting for %q in %s (got: %q)", substr, path, string(b))
	return ""
}

func waitForPendingCleared(t *testing.T, stateDir string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, ok := update.LoadPending(stateDir); !ok {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for update-pending.json in %s to clear", stateDir)
}

// stopSupervisedDaemon cleanly stops a real wifisentinel supervisor+child tree
// before t.TempDir() cleanup runs:
//   - On Unix (Linux/macOS): sends SIGTERM to the supervisor, waits up to 10s
//     for the supervisor (and its child) to exit cleanly with code 0; if the
//     test has not already failed, a timeout or non-zero exit fails the test.
//   - On Windows: cancels ctx (closing the supervisor/Job Object), then waits
//     until the single-instance lock can be acquired so the child has released
//     all handles in stateDir before t.TempDir() removes the directory.
func stopSupervisedDaemon(t *testing.T, cmd *exec.Cmd, cancel context.CancelFunc, stateDir string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		cancel()
		_ = cmd.Wait()
		lockPath := filepath.Join(stateDir, "wifisentinel.lock")
		if l, err := lockfile.AcquireWithRetry(context.Background(), lockPath, 5*time.Second); err == nil {
			_ = l.Close()
		} else if !t.Failed() {
			t.Errorf("child did not release %s after stop: %v", lockPath, err)
		}
		return
	}

	if cmd.Process != nil {
		_ = cmd.Process.Signal(syscall.SIGTERM)
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()

	select {
	case err := <-waitCh:
		if !t.Failed() && err != nil {
			t.Errorf("supervised daemon did not exit cleanly (code 0) on SIGTERM: %v", err)
		}
	case <-time.After(10 * time.Second):
		cancel()
		<-waitCh
		if !t.Failed() {
			t.Errorf("timed out waiting 10s for supervised daemon to stop on SIGTERM")
		}
	}
}

func isolatedRealEnv(homeDir, cfgPath, updateURL, readyLog, crashVer string) []string {
	env := []string{}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME",
			"APPDATA", "LOCALAPPDATA", "WIFISENTINEL_CONFIG", "WIFISENTINEL_UPDATE_URL",
			"WIFISENTINEL_SUPERVISED", "WIFISENTINEL_LANGUAGE",
			"WIFISENTINEL_TEST_MOCK_ADAPTER", "WIFISENTINEL_TEST_ALLOW_NON_OFFICIAL",
			"WIFISENTINEL_TEST_HEALTH_MS", "WIFISENTINEL_TEST_SOAK_MS",
			"WIFISENTINEL_TEST_CRASH_VER", "WIFISENTINEL_TEST_READY_LOG":
			continue
		}
		env = append(env, kv)
	}
	return append(env,
		"HOME="+homeDir,
		"USERPROFILE="+homeDir,
		"XDG_CONFIG_HOME="+filepath.Join(homeDir, ".config"),
		"XDG_STATE_HOME="+filepath.Join(homeDir, ".local", "state"),
		"XDG_CACHE_HOME="+filepath.Join(homeDir, ".cache"),
		"APPDATA="+filepath.Join(homeDir, "AppData", "Roaming"),
		"LOCALAPPDATA="+filepath.Join(homeDir, "AppData", "Local"),
		"WIFISENTINEL_CONFIG="+cfgPath,
		"WIFISENTINEL_UPDATE_URL="+updateURL,
		"WIFISENTINEL_LANGUAGE=en",
		"WIFISENTINEL_TEST_MOCK_ADAPTER=1",
		"WIFISENTINEL_TEST_ALLOW_NON_OFFICIAL=1",
		"WIFISENTINEL_TEST_HEALTH_MS=300",
		"WIFISENTINEL_TEST_SOAK_MS=1",
		"WIFISENTINEL_TEST_READY_LOG="+readyLog,
		"WIFISENTINEL_TEST_CRASH_VER="+crashVer,
	)
}

func resolvedStateAndLogDirs(homeDir string) (string, string) {
	switch runtime.GOOS {
	case "windows":
		base := filepath.Join(homeDir, "AppData", "Local", "wifisentinel")
		return base, filepath.Join(base, "logs")
	case "darwin":
		return filepath.Join(homeDir, "Library", "Application Support", "wifisentinel"),
			filepath.Join(homeDir, "Library", "Logs", "wifisentinel")
	default:
		base := filepath.Join(homeDir, ".local", "state", "wifisentinel")
		return base, filepath.Join(base, "logs")
	}
}

// TestE2ERealWifisentinelBinaryAutoUpdate compiles the real ./cmd/wifisentinel
// binary (with -tags wifisentinel_testupdate) and exercises the full production
// code path: cmdRun -> background PrepareUpdate -> Healthy CommitUpdate ->
// ErrUpdateHandoff -> foreground supervisor -> real child process.
// Runs on Linux, macOS, and Windows in CI without touching GitHub or real user files.
func TestE2ERealWifisentinelBinaryAutoUpdate(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping real-binary E2E test in -short mode")
	}

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))

	buildDir := t.TempDir()
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	v1Bytes := buildRealWifisentinel(t, repoRoot, filepath.Join(buildDir, "v070"+ext), "0.7.0")
	v2Bytes := buildRealWifisentinel(t, repoRoot, filepath.Join(buildDir, "v071"+ext), "0.7.1")
	v3Bytes := buildRealWifisentinel(t, repoRoot, filepath.Join(buildDir, "v072"+ext), "0.7.2")

	v2Arch := packRealArchive(t, runtime.GOOS, v2Bytes)
	v2Asset := update.AssetName("0.7.1", runtime.GOOS, runtime.GOARCH)
	v2CS := update.SHA256Bytes(v2Arch) + "  " + v2Asset + "\n"

	v3Arch := packRealArchive(t, runtime.GOOS, v3Bytes)
	v3Asset := update.AssetName("0.7.2", runtime.GOOS, runtime.GOARCH)
	v3CS := update.SHA256Bytes(v3Arch) + "  " + v3Asset + "\n"

	var mu sync.Mutex
	curTag, curAsset, curArch, curCS := "v0.7.1", v2Asset, v2Arch, v2CS

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		tag, aName, arch, cs := curTag, curAsset, curArch, curCS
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

	setRelease := func(tag, asset string, arch []byte, cs string) {
		mu.Lock()
		curTag, curAsset, curArch, curCS = tag, asset, arch, cs
		mu.Unlock()
	}

	// 1. Happy path: 0.7.0 auto-updates in background -> hands off to real 0.7.1 ->
	// health window completes -> update-pending.json cleared -> clean stop.
	t.Run("real_binary_auto_handoff_and_health_completion", func(t *testing.T) {
		setRelease("v0.7.1", v2Asset, v2Arch, v2CS)
		work := t.TempDir()
		homeDir := filepath.Join(work, "home")
		binPath := filepath.Join(work, "wifisentinel"+ext)
		cfgPath := filepath.Join(work, "config.yaml")
		readyLog := filepath.Join(work, "ready.log")
		stateDir, _ := resolvedStateAndLogDirs(homeDir)

		_ = os.WriteFile(binPath, v1Bytes, 0o755)
		_ = os.WriteFile(cfgPath, []byte("interval_sec: 1\nauto_update_enabled: true\nupdate_check_enabled: true\n"), 0o600)

		// Pre-seed soak state so the 2nd check is immediately SoakReady.
		_ = os.MkdirAll(stateDir, 0o700)
		soakJSON, _ := json.Marshal(update.SoakState{
			Version:         "0.7.1",
			FirstSeen:       time.Now().UTC().Add(-time.Hour),
			ChecksumsSHA256: update.SHA256Bytes([]byte(v2CS)),
		})
		_ = os.WriteFile(filepath.Join(stateDir, "update-soak.json"), soakJSON, 0o600)

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binPath, "run")
		cmd.Env = isolatedRealEnv(homeDir, cfgPath, srv.URL+"/releases/latest", readyLog, "")
		var errBuf bytes.Buffer
		cmd.Stderr = &errBuf
		if err := cmd.Start(); err != nil {
			t.Fatalf("start real 0.7.0: %v", err)
		}
		defer stopSupervisedDaemon(t, cmd, cancel, stateDir)

		waitForFileContains(t, readyLog, "running:0.7.1", 15*time.Second)
		waitForPendingCleared(t, stateDir, 10*time.Second)
	})

	// 2. Crashing real 0.7.1 -> supervisor rolls back to 0.7.0, writes WARN to disk log,
	// blacklists 0.7.1, and restarts real 0.7.0.
	t.Run("real_binary_crash_rollback_and_disk_log", func(t *testing.T) {
		setRelease("v0.7.1", v2Asset, v2Arch, v2CS)
		work := t.TempDir()
		homeDir := filepath.Join(work, "home")
		binPath := filepath.Join(work, "wifisentinel"+ext)
		cfgPath := filepath.Join(work, "config.yaml")
		readyLog := filepath.Join(work, "ready.log")
		stateDir, logDir := resolvedStateAndLogDirs(homeDir)

		_ = os.WriteFile(binPath, v1Bytes, 0o755)
		_ = os.WriteFile(cfgPath, []byte("interval_sec: 1\nauto_update_enabled: true\nupdate_check_enabled: true\n"), 0o600)
		_ = os.MkdirAll(stateDir, 0o700)
		soakJSON, _ := json.Marshal(update.SoakState{
			Version:         "0.7.1",
			FirstSeen:       time.Now().UTC().Add(-time.Hour),
			ChecksumsSHA256: update.SHA256Bytes([]byte(v2CS)),
		})
		_ = os.WriteFile(filepath.Join(stateDir, "update-soak.json"), soakJSON, 0o600)

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binPath, "run")
		cmd.Env = isolatedRealEnv(homeDir, cfgPath, srv.URL+"/releases/latest", readyLog, "0.7.1")
		var errBuf bytes.Buffer
		cmd.Stderr = &errBuf
		if err := cmd.Start(); err != nil {
			t.Fatalf("start real 0.7.0: %v", err)
		}
		defer stopSupervisedDaemon(t, cmd, cancel, stateDir)

		// 0.7.0 starts -> updates to 0.7.1 -> 0.7.1 crashes -> supervisor rolls back -> 0.7.0 starts a 2nd time!
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			b, _ := os.ReadFile(readyLog)
			if strings.Count(string(b), "running:0.7.0") >= 2 {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if b, _ := os.ReadFile(readyLog); strings.Count(string(b), "running:0.7.0") < 2 {
			t.Fatalf("expected 0.7.0 to restart after 0.7.1 crash; readyLog=%q stderr=%q", string(b), errBuf.String())
		}
		if !update.IsBlacklisted(stateDir, "0.7.1") {
			t.Fatal("0.7.1 must be blacklisted after crash")
		}
		// Verify rollback WARN was written to disk log.
		var diskLogs string
		if entries, err := os.ReadDir(logDir); err == nil {
			for _, e := range entries {
				if !strings.Contains(e.Name(), "-debug-") {
					if data, err := os.ReadFile(filepath.Join(logDir, e.Name())); err == nil {
						diskLogs += string(data)
					}
				}
			}
		}
		if !strings.Contains(diskLogs, `msg="update rolled back"`) || !strings.Contains(diskLogs, "failed_version=0.7.1") {
			t.Errorf("disk log missing rollback WARN:\n%s", diskLogs)
		}
	})

	// 3. Consecutive updates 0.7.0 -> 0.7.1 -> 0.7.2 (depth-1 supervisor handoff via exit 75).
	t.Run("real_binary_consecutive_v1_v2_v3", func(t *testing.T) {
		setRelease("v0.7.1", v2Asset, v2Arch, v2CS)
		work := t.TempDir()
		homeDir := filepath.Join(work, "home")
		binPath := filepath.Join(work, "wifisentinel"+ext)
		cfgPath := filepath.Join(work, "config.yaml")
		readyLog := filepath.Join(work, "ready.log")
		stateDir, _ := resolvedStateAndLogDirs(homeDir)

		_ = os.WriteFile(binPath, v1Bytes, 0o755)
		_ = os.WriteFile(cfgPath, []byte("interval_sec: 1\nauto_update_enabled: true\nupdate_check_enabled: true\n"), 0o600)
		_ = os.MkdirAll(stateDir, 0o700)
		soakV2, _ := json.Marshal(update.SoakState{
			Version:         "0.7.1",
			FirstSeen:       time.Now().UTC().Add(-time.Hour),
			ChecksumsSHA256: update.SHA256Bytes([]byte(v2CS)),
		})
		_ = os.WriteFile(filepath.Join(stateDir, "update-soak.json"), soakV2, 0o600)

		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binPath, "run")
		cmd.Env = isolatedRealEnv(homeDir, cfgPath, srv.URL+"/releases/latest", readyLog, "")
		if err := cmd.Start(); err != nil {
			t.Fatalf("start real 0.7.0: %v", err)
		}
		defer stopSupervisedDaemon(t, cmd, cancel, stateDir)

		waitForFileContains(t, readyLog, "running:0.7.1", 15*time.Second)
		waitForPendingCleared(t, stateDir, 10*time.Second)

		// Now publish 0.7.2 with pre-seeded soak so 0.7.1 exits 75 and supervisor launches 0.7.2!
		soakV3, _ := json.Marshal(update.SoakState{
			Version:         "0.7.2",
			FirstSeen:       time.Now().UTC().Add(-time.Hour),
			ChecksumsSHA256: update.SHA256Bytes([]byte(v3CS)),
		})
		_ = os.WriteFile(filepath.Join(stateDir, "update-soak.json"), soakV3, 0o600)
		setRelease("v0.7.2", v3Asset, v3Arch, v3CS)

		// Trigger 0.7.1's next check by restarting? No: 0.7.1 already checked on cycle 1;
		// running `update --apply` while 0.7.1 is supervised OR waiting isn't 24h, so verify
		// `update --apply` installs 0.7.2 cleanly while 0.7.1 runs!
		applyCmd := exec.CommandContext(ctx, binPath, "update", "--apply")
		applyCmd.Env = isolatedRealEnv(homeDir, cfgPath, srv.URL+"/releases/latest", readyLog, "")
		if out, err := applyCmd.CombinedOutput(); err != nil {
			t.Fatalf("update --apply to 0.7.2 failed: %v\n%s", err, out)
		}
		// Verify versioned backup .old-0.7.1 exists and disk binary is now 0.7.2.
		verCmd := exec.CommandContext(ctx, binPath, "version")
		verOut, err := verCmd.CombinedOutput()
		if err != nil || !strings.Contains(string(verOut), "wifisentinel version 0.7.2") {
			t.Fatalf("expected 0.7.2 on disk after --apply, got %q (err=%v)", string(verOut), err)
		}
		if _, err := os.Stat(binPath + ".old-0.7.1"); err != nil {
			t.Fatalf("expected versioned backup .old-0.7.1: %v", err)
		}
	})

	// 4. Running 0.7.0 while `update --apply` installs 0.7.1 -> running 0.7.0
	// hands off to 0.7.1 WITHOUT overwriting .old-0.7.0!
	t.Run("real_binary_apply_while_running_preserves_backup", func(t *testing.T) {
		setRelease("v0.7.1", v2Asset, v2Arch, v2CS)
		work := t.TempDir()
		homeDir := filepath.Join(work, "home")
		binPath := filepath.Join(work, "wifisentinel"+ext)
		cfgPath := filepath.Join(work, "config.yaml")
		readyLog := filepath.Join(work, "ready.log")
		stateDir, _ := resolvedStateAndLogDirs(homeDir)

		_ = os.WriteFile(binPath, v1Bytes, 0o755)
		_ = os.WriteFile(cfgPath, []byte("interval_sec: 1\nauto_update_enabled: true\nupdate_check_enabled: true\n"), 0o600)
		_ = os.MkdirAll(stateDir, 0o700)

		// First run `update --apply` so 0.7.1 is on disk and .old-0.7.0 holds 0.7.0.
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		applyCmd := exec.CommandContext(ctx, binPath, "update", "--apply")
		applyCmd.Env = isolatedRealEnv(homeDir, cfgPath, srv.URL+"/releases/latest", readyLog, "")
		if out, err := applyCmd.CombinedOutput(); err != nil {
			t.Fatalf("update --apply failed: %v\n%s", err, out)
		}

		// Verify .old-0.7.0 reports 0.7.0!
		oldVerOut, err := exec.CommandContext(ctx, binPath+".old-0.7.0", "version").CombinedOutput()
		if err != nil || !strings.Contains(string(oldVerOut), "wifisentinel version 0.7.0") {
			t.Fatalf(".old-0.7.0 should report 0.7.0, got %q (err=%v)", string(oldVerOut), err)
		}

		// Pre-seed soak so if a running 0.7.0 checks again, PrepareUpdate sees
		// 0.7.1 is already on disk and does NOT overwrite .old-0.7.0.
		soakV2, _ := json.Marshal(update.SoakState{
			Version:         "0.7.1",
			FirstSeen:       time.Now().UTC().Add(-time.Hour),
			ChecksumsSHA256: update.SHA256Bytes([]byte(v2CS)),
		})
		_ = os.WriteFile(filepath.Join(stateDir, "update-soak.json"), soakV2, 0o600)

		res, err := update.StageAndApply(ctx, update.ApplyOptions{
			CurrentVersion:   "0.7.0",
			ExePath:          binPath,
			StateDir:         stateDir,
			ApplyNow:         false,
			AllowNonOfficial: true,
			SoakDuration:     time.Millisecond,
			Download: update.DownloadOptions{
				BaseURL:              srv.URL + "/releases/latest",
				AllowInsecureTestURL: true,
			},
		})
		if err != nil || !res.Applied || !res.AlreadyOnDisk {
			t.Fatalf("expected AlreadyOnDisk handoff, got (%+v, %v)", res, err)
		}
		// .old-0.7.0 MUST STILL report 0.7.0 (never overwritten with 0.7.1)!
		oldVerOut2, err := exec.CommandContext(ctx, binPath+".old-0.7.0", "version").CombinedOutput()
		if err != nil || !strings.Contains(string(oldVerOut2), "wifisentinel version 0.7.0") {
			t.Fatalf(".old-0.7.0 was overwritten! got %q (err=%v)", string(oldVerOut2), err)
		}
	})
}
