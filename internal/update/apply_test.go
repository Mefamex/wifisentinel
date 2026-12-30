package update

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mefamex/wifisentinel/internal/buildinfo"
	"github.com/Mefamex/wifisentinel/internal/lockfile"
)

func TestCheckSelfUpdateEligible(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "wifisentinel")
	if err := os.WriteFile(bin, []byte("bin"), 0o755); err != nil {
		t.Fatalf("write bin: %v", err)
	}

	// Non-official build without AllowNonOfficialForTest -> ErrNotOfficialRelease.
	if _, err := CheckSelfUpdateEligible(bin, false); !errors.Is(err, ErrNotOfficialRelease) {
		t.Fatalf("non-official err = %v, want ErrNotOfficialRelease", err)
	}

	// Non-official with test flag -> allowed in writable temp dir.
	if got, err := CheckSelfUpdateEligible(bin, true); err != nil || got == "" {
		t.Fatalf("eligible with test flag = (%q, %v)", got, err)
	}

	// Managed paths are rejected.
	for _, p := range []string{
		"/usr/bin/wifisentinel",
		"/opt/homebrew/bin/wifisentinel",
		"/nix/store/abc-wifisentinel/bin/wifisentinel",
		`C:\Program Files\wifisentinel\wifisentinel.exe`,
		`C:\Tools\scoop\apps\wifisentinel\current\wifisentinel.exe`,
	} {
		if !isManagedPath(p) {
			t.Errorf("isManagedPath(%q) = false, want true", p)
		}
	}

	// Official build ignores health window override.
	prev := buildinfo.OfficialRelease
	buildinfo.OfficialRelease = "true"
	t.Cleanup(func() { buildinfo.OfficialRelease = prev })
	if got := EffectiveHealthWindow(time.Second); got != DefaultHealthWindow {
		t.Fatalf("EffectiveHealthWindow in official build = %v, want %v", got, DefaultHealthWindow)
	}
}

func TestSwapRollbackMachineBackupAndEarlyAttempts(t *testing.T) {
	dir := t.TempDir()
	stateDir := filepath.Join(dir, "state")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatalf("mkdir state: %v", err)
	}

	exePath := filepath.Join(dir, "wifisentinel")
	candPath := filepath.Join(dir, "wifisentinel.new-0.7.1")
	machinePath := filepath.Join(stateDir, "machine.json")

	if err := os.WriteFile(exePath, []byte("OLD-BINARY-0.7.0"), 0o755); err != nil {
		t.Fatalf("write old: %v", err)
	}
	if err := os.WriteFile(candPath, []byte("NEW-BINARY-0.7.1"), 0o755); err != nil {
		t.Fatalf("write new: %v", err)
	}
	if err := os.WriteFile(machinePath, []byte(`{"state":"healthy","v":"old"}`), 0o600); err != nil {
		t.Fatalf("write machine.json: %v", err)
	}

	pending, err := SwapBinary(exePath, candPath, "0.7.0", "0.7.1", stateDir, 5*time.Second)
	if err != nil {
		t.Fatalf("SwapBinary: %v", err)
	}
	if pending.BackupBinaryPath != exePath+".old-0.7.0" {
		t.Fatalf("unexpected versioned backup path: %q", pending.BackupBinaryPath)
	}

	// Verify new binary is active and machine.json.pre-update exists.
	gotBin, _ := os.ReadFile(exePath)
	if string(gotBin) != "NEW-BINARY-0.7.1" {
		t.Fatalf("exePath after swap = %q", gotBin)
	}
	if _, err := os.Stat(pending.MachineBackupPath); err != nil {
		t.Fatalf("machine.json.pre-update missing: %v", err)
	}

	// Simulate new version overwriting machine.json with a newer schema.
	if err := os.WriteFile(machinePath, []byte(`{"state":"init","v":"new-broken"}`), 0o600); err != nil {
		t.Fatalf("overwrite machine.json: %v", err)
	}

	// Early startup attempt counter: 1st and 2nd attempts do not roll back yet,
	// 3rd attempt (> maxStartupAttempts) triggers automatic rollback.
	for i := 1; i <= 2; i++ {
		rolled, _, err := RecordStartupAttempt(stateDir, "0.7.1")
		if err != nil || rolled {
			t.Fatalf("attempt %d: rolled=%v err=%v, want false/nil", i, rolled, err)
		}
		p, ok := LoadPending(stateDir)
		if !ok || p.Attempts != i {
			t.Fatalf("attempt %d: pending.Attempts=%d, want %d", i, p.Attempts, i)
		}
	}

	rolled, fromVer, err := RecordStartupAttempt(stateDir, "0.7.1")
	if err != nil || !rolled || fromVer != "0.7.0" {
		t.Fatalf("attempt 3: rolled=%v fromVer=%q err=%v, want true/0.7.0/nil", rolled, fromVer, err)
	}

	// Binary, machine.json, blacklist, and pending file must all be restored/updated.
	restoredBin, _ := os.ReadFile(exePath)
	if string(restoredBin) != "OLD-BINARY-0.7.0" {
		t.Fatalf("exePath after rollback = %q, want OLD-BINARY-0.7.0", restoredBin)
	}
	restoredMachine, _ := os.ReadFile(machinePath)
	if string(restoredMachine) != `{"state":"healthy","v":"old"}` {
		t.Fatalf("machine.json after rollback = %q", restoredMachine)
	}
	if !IsBlacklisted(stateDir, "0.7.1") {
		t.Fatal("0.7.1 should be blacklisted after rollback")
	}
	if _, ok := LoadPending(stateDir); ok {
		t.Fatal("update-pending.json should be removed after rollback")
	}
}

func TestCleanupStaleFilesNeverDeletesOtherTools(t *testing.T) {
	dir := t.TempDir()
	mustCreate := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
	}
	mustCreate("othertool.old-1.2")
	mustCreate("othertool.old-1.2.3")
	mustCreate("notes.new-0.7.1.999")
	mustCreate("wifisentinel-custom.old-0.6.0")
	mustCreate("wifisentinel.old-0.6.0")
	mustCreate("wifisentinel.old-0.6.1")
	mustCreate("wifisentinel.new-0.7.1.1234")
	mustCreate("wifisentinel.failed-0.7.1.1234")

	CleanupStaleFiles(dir, "wifisentinel", filepath.Join(dir, "wifisentinel.old-0.6.1"))

	for _, mustKeep := range []string{
		"othertool.old-1.2",
		"othertool.old-1.2.3",
		"notes.new-0.7.1.999",
		"wifisentinel-custom.old-0.6.0",
		"wifisentinel.old-0.6.1",
	} {
		if _, err := os.Stat(filepath.Join(dir, mustKeep)); err != nil {
			t.Errorf("CleanupStaleFiles deleted file it should have kept: %s", mustKeep)
		}
	}
	for _, mustRemove := range []string{
		"wifisentinel.old-0.6.0",
		"wifisentinel.new-0.7.1.1234",
		"wifisentinel.failed-0.7.1.1234",
	} {
		if _, err := os.Stat(filepath.Join(dir, mustRemove)); !os.IsNotExist(err) {
			t.Errorf("CleanupStaleFiles did not remove owned stale file: %s", mustRemove)
		}
	}
}

func TestCleanExitDoesNotCountTowardRollbackAndFromVersionCleansStalePending(t *testing.T) {
	dir := t.TempDir()
	stateDir := filepath.Join(dir, "state")
	exePath := filepath.Join(dir, "wifisentinel")
	candPath := filepath.Join(dir, "wifisentinel.new-0.7.1.1")
	_ = os.WriteFile(exePath, []byte("OLD"), 0o755)
	_ = os.WriteFile(candPath, []byte("NEW"), 0o755)
	_ = os.MkdirAll(stateDir, 0o700)
	_ = os.WriteFile(filepath.Join(stateDir, "machine.json"), []byte(`{}`), 0o600)

	if _, err := SwapBinary(exePath, candPath, "0.7.0", "0.7.1", stateDir, 5*time.Second); err != nil {
		t.Fatalf("SwapBinary: %v", err)
	}

	// Simulate 5 clean start/stop cycles (Ctrl+C / exit 0 / exit 4) before 90s:
	// Attempts must stay 0 and the version must NOT be rolled back or blacklisted.
	for i := 0; i < 5; i++ {
		rolled, _, err := RecordStartupAttempt(stateDir, "0.7.1")
		if err != nil || rolled {
			t.Fatalf("clean cycle %d: rolled=%v err=%v", i, rolled, err)
		}
		DecrementStartupAttempt(stateDir, "0.7.1")
	}
	if IsBlacklisted(stateDir, "0.7.1") {
		t.Fatal("healthy version was blacklisted after clean stops")
	}

	// Simulate stale pending left when old FromVersion starts after power cut
	// between SavePending and SwapBinary.
	rolled, _, err := RecordStartupAttempt(stateDir, "0.7.0")
	if err != nil || rolled {
		t.Fatalf("from_version start: rolled=%v err=%v", rolled, err)
	}
	if _, ok := LoadPending(stateDir); ok {
		t.Fatal("stale update-pending.json should be cleaned when FromVersion starts")
	}
	if _, err := os.Stat(filepath.Join(stateDir, machineBackupName)); !os.IsNotExist(err) {
		t.Fatal("stale machine.json.pre-update should be cleaned when FromVersion starts")
	}
}

func TestRollbackFailsLoudlyWhenBackupMissingOrBlacklistUnwritable(t *testing.T) {
	dir := t.TempDir()
	stateDir := filepath.Join(dir, "state")
	exePath := filepath.Join(dir, "wifisentinel")
	candPath := filepath.Join(dir, "wifisentinel.new-0.7.1.1")
	_ = os.WriteFile(exePath, []byte("OLD"), 0o755)
	_ = os.WriteFile(candPath, []byte("NEW"), 0o755)

	pending, err := SwapBinary(exePath, candPath, "0.7.0", "0.7.1", stateDir, 5*time.Second)
	if err != nil {
		t.Fatalf("SwapBinary: %v", err)
	}

	// 1. Delete backup binary -> RollbackPending MUST return ErrBackupMissing
	// and MUST keep update-pending.json on disk.
	if err := os.Remove(pending.BackupBinaryPath); err != nil {
		t.Fatalf("remove backup: %v", err)
	}
	if _, err := RollbackPending(stateDir, "crash"); !errors.Is(err, ErrBackupMissing) {
		t.Fatalf("RollbackPending(missing backup) = %v, want ErrBackupMissing", err)
	}
	if _, ok := LoadPending(stateDir); !ok {
		t.Fatal("update-pending.json was deleted even though rollback failed")
	}

	// 2. Make failed-updates.json unwritable (turn it into a directory) ->
	// RollbackPending MUST STILL restore the healthy backup binary FIRST,
	// and return ErrBlacklistWriteFailed so the caller can log it and still
	// restart the restored old version.
	stateDir2 := filepath.Join(dir, "state2")
	_ = os.WriteFile(exePath, []byte("OLD"), 0o755)
	_ = os.WriteFile(candPath, []byte("NEW"), 0o755)
	if _, err := SwapBinary(exePath, candPath, "0.7.0", "0.7.1", stateDir2, 5*time.Second); err != nil {
		t.Fatalf("SwapBinary 2: %v", err)
	}
	if err := os.Mkdir(filepath.Join(stateDir2, failedUpdatesFile), 0o700); err != nil {
		t.Fatalf("mkdir failed-updates.json: %v", err)
	}
	if _, err := RollbackPending(stateDir2, "crash"); !errors.Is(err, ErrBlacklistWriteFailed) {
		t.Fatalf("RollbackPending(unwritable blacklist) = %v, want ErrBlacklistWriteFailed", err)
	}
	restoredOnFullDisk, _ := os.ReadFile(exePath)
	if string(restoredOnFullDisk) != "OLD" {
		t.Fatalf("healthy binary MUST be restored even if blacklist write fails, got %q", restoredOnFullDisk)
	}
}

func TestSwapDoesNotOverwriteBackupWhenDiskAlreadyUpdated(t *testing.T) {
	dir := t.TempDir()
	stateDir := filepath.Join(dir, "state")
	exePath := filepath.Join(dir, "wifisentinel")
	cand1 := filepath.Join(dir, "cand1")
	cand2 := filepath.Join(dir, "cand2")

	// Write minimal scripts/files representing 0.7.0 and 0.7.1 (use a stub version reader).
	_ = os.WriteFile(exePath, []byte("BIN-0.7.0"), 0o755)
	_ = os.WriteFile(cand1, []byte("BIN-0.7.1"), 0o755)
	_ = os.WriteFile(cand2, []byte("BIN-0.7.1-SECOND"), 0o755)

	// First swap (e.g. `update --apply`) replaces 0.7.0 with 0.7.1 and creates .old-0.7.0.
	p1, err := SwapBinary(exePath, cand1, "0.7.0", "0.7.1", stateDir, 5*time.Second)
	if err != nil {
		t.Fatalf("first SwapBinary: %v", err)
	}

	// Simulate running 0.7.0 attempting to swap 0.7.1 again while disk already has 0.7.1.
	prevReader := diskVersionReader
	diskVersionReader = func(context.Context, string) (string, error) { return "0.7.1", nil }
	t.Cleanup(func() { diskVersionReader = prevReader })

	alreadyOnDisk, _, err := SwapBinaryChecked(context.Background(), exePath, cand2, "0.7.0", "0.7.1", stateDir, 5*time.Second)
	if err != nil {
		t.Fatalf("SwapBinaryChecked when already on disk: %v", err)
	}
	if !alreadyOnDisk {
		t.Fatal("expected alreadyOnDisk=true when disk already holds target version 0.7.1")
	}
	// Backup .old-0.7.0 MUST still contain BIN-0.7.0 (never overwritten with 0.7.1!).
	backupBytes, _ := os.ReadFile(p1.BackupBinaryPath)
	if string(backupBytes) != "BIN-0.7.0" {
		t.Fatalf("backup .old-0.7.0 was overwritten: got %q, want BIN-0.7.0", backupBytes)
	}
}

func TestRollbackWritesWarnToDiskLog(t *testing.T) {
	logDir := t.TempDir()
	logPath := filepath.Join(logDir, "wifisentinel.log")
	WriteRollbackDiskLog(logPath, "0.7.1", "0.7.0", "exited with code 1 before health window elapsed")

	entries, err := os.ReadDir(logDir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("expected disk log file in %s, err=%v", logDir, err)
	}
	var content string
	for _, e := range entries {
		if b, err := os.ReadFile(filepath.Join(logDir, e.Name())); err == nil {
			content += string(b)
		}
	}
	for _, want := range []string{"level=WARN", `msg="update rolled back"`, "failed_version=0.7.1", "restored_version=0.7.0", "exited with code 1"} {
		if !strings.Contains(content, want) {
			t.Errorf("rollback disk log missing %q:\n%s", want, content)
		}
	}
}

func TestSessionSkipVersionsPreventsLoopWhenBlacklistUnwritable(t *testing.T) {
	stateDir := t.TempDir()
	// Make failed-updates.json unwritable (directory) so disk blacklist is absent.
	if err := os.Mkdir(filepath.Join(stateDir, failedUpdatesFile), 0o700); err != nil {
		t.Fatalf("mkdir failed-updates.json: %v", err)
	}
	if IsBlacklisted(stateDir, "0.7.1") {
		t.Fatal("0.7.1 should not be blacklisted yet")
	}
	// Supervisor passes failed version in-memory via WIFISENTINEL_SKIP_VERSIONS.
	t.Setenv(EnvSkipVersions, "0.7.1,0.7.2")
	if !IsBlacklisted(stateDir, "0.7.1") || !IsBlacklisted(stateDir, "v0.7.2") {
		t.Fatal("IsBlacklisted must honor session WIFISENTINEL_SKIP_VERSIONS")
	}
	if IsBlacklisted(stateDir, "0.7.3") {
		t.Fatal("0.7.3 should not be skipped")
	}
}

func TestCleanupOnStartupRespectsPendingAndApplyLock(t *testing.T) {
	dir := t.TempDir()
	stateDir := filepath.Join(dir, "state")
	_ = os.MkdirAll(stateDir, 0o700)
	exePath := filepath.Join(dir, "wifisentinel")
	_ = os.WriteFile(exePath, []byte("BIN"), 0o755)

	oldBackup := filepath.Join(dir, "wifisentinel.old-0.7.0")
	staleNew := filepath.Join(dir, "wifisentinel.new-0.7.1.999")
	staleDL := filepath.Join(dir, ".wifisentinel-dl-12345")
	otherFile := filepath.Join(dir, "othertool.old-1.2")

	_ = os.WriteFile(oldBackup, []byte("OLD"), 0o755)
	_ = os.WriteFile(staleNew, []byte("PARTIAL"), 0o755)
	_ = os.MkdirAll(staleDL, 0o700)
	_ = os.WriteFile(filepath.Join(staleDL, "part.tar.gz"), []byte("x"), 0o600)
	_ = os.WriteFile(otherFile, []byte("OTHER"), 0o600)

	// 1. While update-apply.lock is held (simulating active `update --apply`),
	// CleanupOnStartup must NOT delete anything.
	lock, err := lockfile.Acquire(filepath.Join(stateDir, applyLockFile))
	if err != nil {
		t.Fatalf("acquire apply lock: %v", err)
	}
	CleanupOnStartup(exePath, stateDir)
	for _, p := range []string{oldBackup, staleNew, staleDL, otherFile} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("CleanupOnStartup deleted %s while apply lock was held", p)
		}
	}
	_ = lock.Close()

	// 2. With update-pending.json active (lock released), `.old-0.7.0` and
	// `othertool.old-1.2` MUST stay, while `.new-*` and `.wifisentinel-dl-*` are removed.
	if err := SavePending(stateDir, PendingUpdate{FromVersion: "0.7.0", ToVersion: "0.7.1"}); err != nil {
		t.Fatalf("SavePending: %v", err)
	}
	CleanupOnStartup(exePath, stateDir)
	for _, keep := range []string{oldBackup, otherFile} {
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("CleanupOnStartup deleted %s while pending active", keep)
		}
	}
	for _, gone := range []string{staleNew, staleDL} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("CleanupOnStartup did not remove stale %s", gone)
		}
	}
}

func TestSwapBinaryCheckedRetriesTransientApplyLock(t *testing.T) {
	dir := t.TempDir()
	stateDir := filepath.Join(dir, "state")
	_ = os.MkdirAll(stateDir, 0o700)
	exePath := filepath.Join(dir, "wifisentinel")
	candPath := filepath.Join(dir, "wifisentinel.new-0.7.1.1")
	_ = os.WriteFile(exePath, []byte("OLD"), 0o755)
	_ = os.WriteFile(candPath, []byte("NEW"), 0o755)

	prevReader := diskVersionReader
	diskVersionReader = func(context.Context, string) (string, error) { return "0.7.0", nil }
	t.Cleanup(func() { diskVersionReader = prevReader })

	// Hold update-apply.lock briefly (300ms) to simulate transient contention.
	lock, err := lockfile.Acquire(filepath.Join(stateDir, applyLockFile))
	if err != nil {
		t.Fatalf("acquire apply lock: %v", err)
	}
	go func() {
		time.Sleep(300 * time.Millisecond)
		_ = lock.Close()
	}()

	alreadyOnDisk, _, err := SwapBinaryChecked(context.Background(), exePath, candPath, "0.7.0", "0.7.1", stateDir, 5*time.Second)
	if err != nil || alreadyOnDisk {
		t.Fatalf("SwapBinaryChecked under transient apply lock = (%v, %v), want (false, nil)", alreadyOnDisk, err)
	}
}

func TestExactVersionLineMatching(t *testing.T) {
	if matchesExactVersionLine("wifisentinel version 0.7.10\n", "", "wifisentinel version 0.7.1") {
		t.Fatal("0.7.10 must NOT match 0.7.1")
	}
	if !matchesExactVersionLine("wifisentinel version 0.7.1\n", "", "wifisentinel version 0.7.1") {
		t.Fatal("exact 0.7.1 should match")
	}
	if !matchesExactVersionLine("", "wifisentinel version 0.7.1\r\n", "wifisentinel version 0.7.1") {
		t.Fatal("exact 0.7.1 on stderr with CRLF should match")
	}
}

func TestSoakChecksumsDigestBoundToInstall(t *testing.T) {
	dir := t.TempDir()
	stateDir := filepath.Join(dir, "state")
	exePath := filepath.Join(dir, "wifisentinel")
	_ = os.WriteFile(exePath, []byte("OLD"), 0o755)

	tgz := makeTarGz(t, map[string][]byte{"wifisentinel": []byte("NEW")})
	csOriginal := SHA256Bytes(tgz) + "  wifisentinel_0.7.1_linux_amd64.tar.gz\n"
	csTampered := SHA256Bytes([]byte("other")) + "  wifisentinel_0.7.1_linux_amd64.tar.gz\n"

	var csFetches atomic.Int32
	var srvURL string
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Date", now.Format(http.TimeFormat))
		switch r.URL.Path {
		case "/releases/latest":
			_ = json.NewEncoder(w).Encode(ReleaseFull{
				TagName: "v0.7.1",
				HTMLURL: srvURL + "/releases/tag/v0.7.1",
				Assets: []Asset{
					{Name: "checksums.txt", BrowserDownloadURL: srvURL + "/dl/checksums.txt"},
					{Name: "wifisentinel_0.7.1_linux_amd64.tar.gz", BrowserDownloadURL: srvURL + "/dl/linux.tar.gz"},
				},
			})
		case "/dl/checksums.txt":
			// First two fetches (initial soak sight + soak ready check) return original;
			// third fetch (during DownloadAndVerifyRelease) returns tampered checksums.txt.
			if csFetches.Add(1) >= 3 {
				_, _ = w.Write([]byte(csTampered))
				return
			}
			_, _ = w.Write([]byte(csOriginal))
		case "/dl/linux.tar.gz":
			_, _ = w.Write(tgz)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	opts := ApplyOptions{
		CurrentVersion:   "0.7.0",
		ExePath:          exePath,
		StateDir:         stateDir,
		AllowNonOfficial: true,
		Now:              func() time.Time { return now },
		SoakDuration:     72 * time.Hour,
		Download: DownloadOptions{
			BaseURL:              srv.URL + "/releases/latest",
			AllowInsecureTestURL: true,
			GOOS:                 "linux",
			GOARCH:               "amd64",
		},
	}

	// Sight 1: starts soak.
	res, err := StageAndApply(context.Background(), opts)
	if err != nil || res.Decision != SoakWaiting {
		t.Fatalf("sight 1 = (%+v, %v), want SoakWaiting", res, err)
	}

	// After 72h: EvaluateSoak succeeds (fetch 2), then DownloadAndVerifyRelease
	// sees altered checksums.txt (fetch 3) and MUST reject with ErrChecksumMismatch.
	now = now.Add(73 * time.Hour)
	_, err = StageAndApply(context.Background(), opts)
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("tampered checksums.txt between soak and download: err = %v, want ErrChecksumMismatch", err)
	}
	gotBin, _ := os.ReadFile(exePath)
	if string(gotBin) != "OLD" {
		t.Fatalf("exePath was modified despite checksum mismatch: %q", gotBin)
	}
}
