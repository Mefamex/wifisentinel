package update

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/Mefamex/wifisentinel/internal/buildinfo"
	"github.com/Mefamex/wifisentinel/internal/lockfile"
	"github.com/Mefamex/wifisentinel/internal/logx"
)

const (
	// DefaultHealthWindow is the mandatory 90-second crash-free window before
	// an applied update is considered healthy. Fixed in official release builds.
	DefaultHealthWindow = 90 * time.Second

	pendingFile       = "update-pending.json"
	failedUpdatesFile = "failed-updates.json"
	machineBackupName = "machine.json.pre-update"
	applyLockFile     = "update-apply.lock"
	applyLockWait     = 3 * time.Second

	// EnvSkipVersions carries a comma-separated list of versions that failed
	// during the current supervised session (prevents infinite rollback loops
	// even if failed-updates.json cannot be written to disk).
	EnvSkipVersions = "WIFISENTINEL_SKIP_VERSIONS"

	maxStartupAttempts = 2
)

// Sentinel errors for eligibility, candidate verification, and apply.
var (
	ErrNotOfficialRelease   = errors.New("auto-update is only enabled on official release binaries")
	ErrManagedInstall       = errors.New("binary is in a package-managed or system directory")
	ErrDirNotWritable       = errors.New("binary directory is not writable")
	ErrBlacklistedVersion   = errors.New("version is blacklisted after a previous failure")
	ErrCandidateInvalid     = errors.New("downloaded candidate failed verification")
	ErrBackupMissing        = errors.New("backup binary is missing; cannot roll back")
	ErrBlacklistWriteFailed = errors.New("binary restored, but writing failed-updates.json failed")
	ErrDiskVersionMismatch  = errors.New("on-disk binary version differs from running version")
	ErrApplyInProgress      = errors.New("another update operation is already in progress")
)

// PendingUpdate is persisted atomically in state_dir/update-pending.json
// BEFORE swapping binaries so both the foreground supervisor and a rebooted
// process know how to verify or roll back the update.
type PendingUpdate struct {
	FromVersion       string    `json:"from_version"`
	ToVersion         string    `json:"to_version"`
	BinaryPath        string    `json:"binary_path"`
	BackupBinaryPath  string    `json:"backup_binary_path"`
	MachinePath       string    `json:"machine_path,omitempty"`
	MachineBackupPath string    `json:"machine_backup_path,omitempty"`
	StartedAt         time.Time `json:"started_at"`
	DeadlineSec       int       `json:"deadline_sec"`
	Attempts          int       `json:"attempts"`
}

// FailedUpdate records one blacklisted version.
type FailedUpdate struct {
	Version  string    `json:"version"`
	FailedAt time.Time `json:"failed_at"`
	Reason   string    `json:"reason"`
}

// EffectiveHealthWindow returns 90s in official release builds (cannot be
// overridden by config or env). In non-official/test builds, override > 0 is allowed.
func EffectiveHealthWindow(override time.Duration) time.Duration {
	if buildinfo.IsOfficialRelease() || override <= 0 {
		return DefaultHealthWindow
	}
	return override
}

// BackupPathFor returns the versioned backup filename "<exePath>.old-<fromVer>".
// Versioned backup names avoid Windows file-lock collisions across consecutive updates.
func BackupPathFor(exePath, fromVersion string) string {
	return exePath + ".old-" + normalizeTag(fromVersion)
}

// CheckSelfUpdateEligible reports whether exePath is allowed to self-update.
// When allowNonOfficial is true and buildinfo.IsOfficialRelease() is false,
// tests can exercise the full apply path without setting OfficialRelease="true".
func CheckSelfUpdateEligible(exePath string, allowNonOfficial bool) (string, error) {
	if !buildinfo.IsOfficialRelease() && !allowNonOfficial {
		return "", ErrNotOfficialRelease
	}
	resolved, err := resolveExecutablePath(exePath)
	if err != nil {
		return "", err
	}
	if isManagedPath(resolved) {
		return "", fmt.Errorf("%w: %s", ErrManagedInstall, resolved)
	}
	dir := filepath.Dir(resolved)
	probe, err := os.CreateTemp(dir, ".wifisentinel-writecheck-*")
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrDirNotWritable, err)
	}
	probeName := probe.Name()
	_ = probe.Close()
	_ = os.Remove(probeName)
	return resolved, nil
}

func resolveExecutablePath(exePath string) (string, error) {
	if exePath == "" {
		var err error
		exePath, err = os.Executable()
		if err != nil {
			return "", fmt.Errorf("resolve executable: %w", err)
		}
	}
	if realPath, err := filepath.EvalSymlinks(exePath); err == nil {
		return realPath, nil
	}
	return filepath.Abs(exePath)
}

func isManagedPath(p string) bool {
	norm := strings.ReplaceAll(strings.ToLower(p), "\\", "/")
	managedPrefixes := []string{
		"/usr/bin/",
		"/usr/sbin/",
		"/bin/",
		"/sbin/",
		"/nix/store/",
		"/snap/",
		"/var/lib/flatpak/",
		"/app/",
		"/opt/homebrew/",
		"/usr/local/cellar/",
		"/system/",
		"c:/program files/",
		"c:/program files (x86)/",
		"c:/programdata/chocolatey/",
	}
	for _, pref := range managedPrefixes {
		if strings.HasPrefix(norm, pref) {
			return true
		}
	}
	return strings.Contains(norm, "/scoop/apps/")
}

// binaryRunTimeout bounds running a downloaded or installed binary. A virus
// scanner holds back the first run of a new file: Windows Defender needed 11-12
// seconds in a VM, so a 10 second limit made every update fail there.
var binaryRunTimeout = 90 * time.Second

// runError names a timeout; a killed process only reports its exit status.
func runError(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("no answer within %s: %w", binaryRunTimeout, err)
	}
	return err
}

// VerifyCandidateBinary runs `<candidate> version` and `<candidate> self-test --json`
// to confirm the downloaded binary reports the exact expected version and passes
// all offline self-tests before touching the installed executable.
func VerifyCandidateBinary(ctx context.Context, candidatePath, expectedVersion string) error {
	wantVer := "wifisentinel version " + normalizeTag(expectedVersion)

	verCtx, verCancel := context.WithTimeout(ctx, binaryRunTimeout)
	defer verCancel()
	var verOut, verErr bytes.Buffer
	verCmd := exec.CommandContext(verCtx, candidatePath, "version")
	verCmd.Stdout = &verOut
	verCmd.Stderr = &verErr
	if err := verCmd.Run(); err != nil {
		return fmt.Errorf("%w: version command failed: %v", ErrCandidateInvalid, runError(verCtx, err))
	}
	if !matchesExactVersionLine(verOut.String(), verErr.String(), wantVer) {
		combined := strings.TrimSpace(verOut.String() + "\n" + verErr.String())
		return fmt.Errorf("%w: version output %q does not exactly match %q", ErrCandidateInvalid, combined, wantVer)
	}

	stCtx, stCancel := context.WithTimeout(ctx, binaryRunTimeout)
	defer stCancel()
	var stOut, stErr bytes.Buffer
	stCmd := exec.CommandContext(stCtx, candidatePath, "self-test", "--json")
	stCmd.Stdout = &stOut
	stCmd.Stderr = &stErr
	if err := stCmd.Run(); err != nil {
		return fmt.Errorf("%w: self-test failed: %v (%s)", ErrCandidateInvalid, runError(stCtx, err), strings.TrimSpace(stErr.String()))
	}
	var rep struct {
		OK bool `json:"ok"`
	}
	if err := json.Unmarshal(stOut.Bytes(), &rep); err != nil || !rep.OK {
		return fmt.Errorf("%w: self-test JSON did not report ok=true", ErrCandidateInvalid)
	}
	return nil
}

// matchesExactVersionLine checks that at least one trimmed output line equals
// wantVer verbatim (so "0.7.10" never matches "0.7.1").
func matchesExactVersionLine(stdout, stderr, wantVer string) bool {
	for _, stream := range []string{stdout, stderr} {
		for _, line := range strings.Split(stream, "\n") {
			if strings.TrimSpace(line) == wantVer {
				return true
			}
		}
	}
	return false
}

// LoadPending reads state_dir/update-pending.json if present.
func LoadPending(stateDir string) (PendingUpdate, bool) {
	data, err := os.ReadFile(filepath.Join(stateDir, pendingFile))
	if err != nil {
		return PendingUpdate{}, false
	}
	var p PendingUpdate
	if err := json.Unmarshal(data, &p); err != nil || p.ToVersion == "" {
		return PendingUpdate{}, false
	}
	return p, true
}

// SavePending writes state_dir/update-pending.json atomically.
func SavePending(stateDir string, p PendingUpdate) error {
	return writeJSONAtomic(filepath.Join(stateDir, pendingFile), p)
}

// RecordStartupAttempt MUST be called at the very start of `wifisentinel run`
// before loading config or touching Wi-Fi adapters.
//   - If update-pending.json targets currentVersion (ToVersion), Attempts is
//     incremented and persisted immediately so even an early crash is counted.
//     If Attempts exceeds maxStartupAttempts, an automatic rollback runs.
//   - If currentVersion matches FromVersion (e.g. power failed between
//     SavePending and the binary swap, or the user rolled back manually), the
//     stale update-pending.json and machine.json.pre-update are cleaned up.
func RecordStartupAttempt(stateDir, currentVersion string) (bool, string, error) {
	p, ok := LoadPending(stateDir)
	if !ok {
		return false, "", nil
	}
	cur := normalizeTag(currentVersion)
	if normalizeTag(p.FromVersion) == cur && normalizeTag(p.ToVersion) != cur {
		if p.MachineBackupPath != "" {
			_ = os.Remove(p.MachineBackupPath)
		}
		_ = os.Remove(filepath.Join(stateDir, pendingFile))
		return false, "", nil
	}
	if normalizeTag(p.ToVersion) != cur {
		return false, "", nil
	}
	p.Attempts++
	if err := SavePending(stateDir, p); err != nil {
		return false, "", err
	}
	if p.Attempts > maxStartupAttempts {
		fromVer, err := RollbackPending(stateDir, fmt.Sprintf("startup failed %d times before health window elapsed", p.Attempts))
		return true, fromVer, err
	}
	return false, "", nil
}

// DecrementStartupAttempt undoes the attempt increment recorded by
// RecordStartupAttempt when the process exits cleanly (exit 0, user signal,
// or exit 4 already-running) before the 90-second health window elapses, so
// clean restarts never cause a healthy version to be rolled back or blacklisted.
func DecrementStartupAttempt(stateDir, currentVersion string) {
	p, ok := LoadPending(stateDir)
	if !ok {
		return
	}
	if normalizeTag(p.ToVersion) != normalizeTag(currentVersion) || p.Attempts <= 0 {
		return
	}
	p.Attempts--
	_ = SavePending(stateDir, p)
}

// confirmLockWait bounds how long a confirmation waits for a running
// `update --apply`.
var confirmLockWait = 5 * time.Minute

// CompletePending marks the update to version healthy: removes
// update-pending.json and machine.json.pre-update, and best-effort cleans old
// backup binaries. A pending update to any other version is left alone.
//
// It runs under update-apply.lock, so it cannot remove the records of an
// update being applied at the same moment; it may block while one runs.
// Unfinished downloads are not touched here: the next start removes them.
func CompletePending(stateDir, version string) error {
	if _, ok := LoadPending(stateDir); !ok {
		return nil
	}
	lock, err := lockfile.AcquireWithRetry(context.Background(), filepath.Join(stateDir, applyLockFile), confirmLockWait)
	if err != nil {
		return err
	}
	defer lock.Close()

	p, ok := LoadPending(stateDir)
	if !ok || normalizeTag(p.ToVersion) != normalizeTag(version) {
		return nil
	}
	if p.MachineBackupPath != "" {
		_ = os.Remove(p.MachineBackupPath)
	}
	_ = os.Remove(filepath.Join(stateDir, pendingFile))
	if p.BinaryPath != "" {
		removeBackups(filepath.Dir(p.BinaryPath), filepath.Base(p.BinaryPath))
	}
	return nil
}

// removeBackups deletes the `.old-*` and `.failed-*` files of binaryBase.
func removeBackups(dir, binaryBase string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() && isOwnedStaleFile(name, binaryBase) && !reNewSuffix.MatchString(strings.TrimPrefix(name, binaryBase)) {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

// IsBlacklisted reports whether ver is listed in state_dir/failed-updates.json
// or in the session-scoped WIFISENTINEL_SKIP_VERSIONS env var passed by the
// foreground supervisor after an in-session rollback.
func IsBlacklisted(stateDir, ver string) bool {
	ver = normalizeTag(ver)
	if ver == "" {
		return false
	}
	if env := strings.TrimSpace(os.Getenv(EnvSkipVersions)); env != "" {
		for _, part := range strings.Split(env, ",") {
			if normalizeTag(part) == ver {
				return true
			}
		}
	}
	for _, f := range loadBlacklist(stateDir) {
		if normalizeTag(f.Version) == ver {
			return true
		}
	}
	return false
}

// BlacklistVersion appends ver to state_dir/failed-updates.json.
func BlacklistVersion(stateDir, ver, reason string) error {
	ver = normalizeTag(ver)
	list := loadBlacklist(stateDir)
	for _, f := range list {
		if normalizeTag(f.Version) == ver {
			return nil
		}
	}
	list = append(list, FailedUpdate{
		Version:  ver,
		FailedAt: time.Now().UTC(),
		Reason:   reason,
	})
	return writeJSONAtomic(filepath.Join(stateDir, failedUpdatesFile), list)
}

func loadBlacklist(stateDir string) []FailedUpdate {
	data, err := os.ReadFile(filepath.Join(stateDir, failedUpdatesFile))
	if err != nil {
		return nil
	}
	var list []FailedUpdate
	if err := json.Unmarshal(data, &list); err != nil {
		return nil
	}
	return list
}

// diskVersionReader executes `<exePath> version` to learn what version is
// currently installed on disk before swapping. Overridable in unit tests.
var diskVersionReader = readBinaryVersion

func readBinaryVersion(ctx context.Context, exePath string) (string, error) {
	vCtx, cancel := context.WithTimeout(ctx, binaryRunTimeout)
	defer cancel()
	var out, errBuf bytes.Buffer
	cmd := exec.CommandContext(vCtx, exePath, "version")
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return "", err
	}
	for _, stream := range []string{out.String(), errBuf.String()} {
		for _, line := range strings.Split(stream, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "wifisentinel version ") {
				return normalizeTag(strings.TrimPrefix(line, "wifisentinel version ")), nil
			}
		}
	}
	return "", fmt.Errorf("version line not found")
}

// SwapBinaryChecked acquires state_dir/update-apply.lock, checks the on-disk
// binary's reported version BEFORE touching any backup or executable, and then
// performs the atomic swap.
//   - If the on-disk binary already reports toVersion (e.g. `update --apply`
//     already installed it while `run` was active), it does NOT overwrite the
//     existing backup and returns (alreadyOnDisk=true, existingPending, nil).
//   - If the on-disk binary reports some other version different from
//     fromVersion, it refuses to overwrite the backup and returns ErrDiskVersionMismatch.
func SwapBinaryChecked(ctx context.Context, exePath, candidatePath, fromVersion, toVersion, stateDir string, healthWindow time.Duration) (bool, PendingUpdate, error) {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return false, PendingUpdate{}, err
	}
	lock, err := lockfile.AcquireWithRetry(ctx, filepath.Join(stateDir, applyLockFile), applyLockWait)
	if err != nil {
		if errors.Is(err, lockfile.ErrLocked) {
			return false, PendingUpdate{}, ErrApplyInProgress
		}
		return false, PendingUpdate{}, err
	}
	defer lock.Close()

	return swapBinaryCheckedLocked(ctx, exePath, candidatePath, fromVersion, toVersion, stateDir, healthWindow)
}

func swapBinaryCheckedLocked(ctx context.Context, exePath, candidatePath, fromVersion, toVersion, stateDir string, healthWindow time.Duration) (bool, PendingUpdate, error) {
	fromNorm := normalizeTag(fromVersion)
	toNorm := normalizeTag(toVersion)
	if diskVer, err := diskVersionReader(ctx, exePath); err == nil && diskVer != "" {
		if diskVer == toNorm {
			existing, _ := LoadPending(stateDir)
			return true, existing, nil
		}
		if diskVer != fromNorm {
			return false, PendingUpdate{}, fmt.Errorf("%w: disk has v%s, running v%s", ErrDiskVersionMismatch, diskVer, fromNorm)
		}
	}

	p, err := SwapBinary(exePath, candidatePath, fromVersion, toVersion, stateDir, healthWindow)
	return false, p, err
}

// SwapBinary backs up machine.json, writes update-pending.json BEFORE touching
// the installed executable, then swaps candidatePath into exePath using a
// versioned backup `<exePath>.old-<fromVersion>`.
func SwapBinary(exePath, candidatePath, fromVersion, toVersion, stateDir string, healthWindow time.Duration) (PendingUpdate, error) {
	backupPath := BackupPathFor(exePath, fromVersion)
	machinePath := filepath.Join(stateDir, "machine.json")
	machineBackup := ""
	if _, err := os.Stat(machinePath); err == nil {
		machineBackup = filepath.Join(stateDir, machineBackupName)
		if err := copyFileAtomic(machinePath, machineBackup, 0o600); err != nil {
			return PendingUpdate{}, fmt.Errorf("backup machine.json: %w", err)
		}
	}

	hw := EffectiveHealthWindow(healthWindow)
	pending := PendingUpdate{
		FromVersion:       normalizeTag(fromVersion),
		ToVersion:         normalizeTag(toVersion),
		BinaryPath:        exePath,
		BackupBinaryPath:  backupPath,
		MachinePath:       machinePath,
		MachineBackupPath: machineBackup,
		StartedAt:         time.Now().UTC(),
		DeadlineSec:       int(hw.Seconds()),
		Attempts:          0,
	}
	if pending.DeadlineSec < 1 {
		pending.DeadlineSec = 1
	}
	if err := SavePending(stateDir, pending); err != nil {
		return PendingUpdate{}, fmt.Errorf("write update-pending.json: %w", err)
	}

	if err := swapExecutableFiles(exePath, candidatePath, backupPath); err != nil {
		_ = os.Remove(filepath.Join(stateDir, pendingFile))
		if machineBackup != "" {
			_ = os.Remove(machineBackup)
		}
		return PendingUpdate{}, err
	}
	return pending, nil
}

func swapExecutableFiles(exePath, candidatePath, backupPath string) error {
	if runtime.GOOS == "windows" {
		// Windows allows renaming a running .exe within the same directory.
		_ = os.Remove(backupPath)
		if err := os.Rename(exePath, backupPath); err != nil {
			return fmt.Errorf("rename current executable to backup: %w", err)
		}
		if err := os.Rename(candidatePath, exePath); err != nil {
			// Immediately restore original on failure.
			_ = os.Rename(backupPath, exePath)
			return fmt.Errorf("install new executable: %w", err)
		}
		return nil
	}

	// POSIX: keep exePath present at every instant by copying to backupPath
	// first, then atomically renaming candidatePath over exePath.
	if err := copyFileAtomic(exePath, backupPath, 0o755); err != nil {
		return fmt.Errorf("backup current executable: %w", err)
	}
	if err := os.Chmod(candidatePath, 0o755); err != nil {
		return fmt.Errorf("chmod candidate: %w", err)
	}
	if err := os.Rename(candidatePath, exePath); err != nil {
		return fmt.Errorf("replace executable: %w", err)
	}
	syncDir(filepath.Dir(exePath))
	return nil
}

// RollbackPending restores the backup binary and machine.json.pre-update FIRST,
// removes update-pending.json, and then records the failed target version in
// failed-updates.json.
//   - If the backup binary is missing or binary restore fails, RollbackPending
//     returns an error and leaves update-pending.json on disk so recovery
//     metadata is never lost.
//   - If the binary is restored successfully but writing failed-updates.json
//     fails (e.g. disk full), the healthy binary is STILL restored on disk and
//     ErrBlacklistWriteFailed is returned so the supervisor can log the error
//     and still restart the restored previous version.
func RollbackPending(stateDir, reason string) (string, error) {
	p, ok := LoadPending(stateDir)
	if !ok {
		return "", fmt.Errorf("no pending update to roll back")
	}

	if p.BackupBinaryPath == "" || p.BinaryPath == "" {
		return p.FromVersion, ErrBackupMissing
	}
	if _, err := os.Stat(p.BackupBinaryPath); err != nil {
		return p.FromVersion, fmt.Errorf("%w: %s", ErrBackupMissing, p.BackupBinaryPath)
	}

	// 1. Restore the healthy backup binary FIRST (never leave a broken binary
	// on disk just because disk is full or failed-updates.json cannot be written).
	if runtime.GOOS == "windows" {
		failedCopy := fmt.Sprintf("%s.failed-%s.%d", p.BinaryPath, normalizeTag(p.ToVersion), os.Getpid())
		movedCur := false
		if err := os.Rename(p.BinaryPath, failedCopy); err == nil {
			movedCur = true
		}
		if err := os.Rename(p.BackupBinaryPath, p.BinaryPath); err != nil {
			// Put the moved executable back so the user is never left without a binary.
			if movedCur {
				_ = os.Rename(failedCopy, p.BinaryPath)
			}
			return p.FromVersion, fmt.Errorf("restore backup binary: %w", err)
		}
		if movedCur {
			_ = os.Remove(failedCopy)
		}
	} else {
		if err := copyFileAtomic(p.BackupBinaryPath, p.BinaryPath, 0o755); err != nil {
			return p.FromVersion, fmt.Errorf("restore backup binary: %w", err)
		}
		syncDir(filepath.Dir(p.BinaryPath))
	}

	// 2. Restore machine.json if backed up; only remove backup on success.
	if p.MachineBackupPath != "" && p.MachinePath != "" {
		if _, err := os.Stat(p.MachineBackupPath); err == nil {
			if err := copyFileAtomic(p.MachineBackupPath, p.MachinePath, 0o600); err == nil {
				_ = os.Remove(p.MachineBackupPath)
			}
		}
	}

	// 3. Remove update-pending.json now that the healthy binary is back in place.
	_ = os.Remove(filepath.Join(stateDir, pendingFile))

	// 4. Record the failed version in the blacklist last; report failure without
	// undoing the already-succeeded binary restore.
	if err := BlacklistVersion(stateDir, p.ToVersion, reason); err != nil {
		return p.FromVersion, fmt.Errorf("%w: v%s: %v", ErrBlacklistWriteFailed, p.ToVersion, err)
	}
	return p.FromVersion, nil
}

// WriteRollbackDiskLog appends a WARN record to the daily disk log file so
// rollbacks are preserved in logs (not only printed to the terminal).
func WriteRollbackDiskLog(logPath, failedVer, restoredVer, reason string) {
	if strings.TrimSpace(logPath) == "" {
		return
	}
	logger, closer, err := logx.New(logx.Options{
		LogPath: logPath,
		Level:   "info",
		Version: buildinfo.Version,
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
		Console: false,
	})
	if err != nil {
		return
	}
	defer closer.Close()
	logger.Warn("update rolled back",
		"failed_version", normalizeTag(failedVer),
		"restored_version", normalizeTag(restoredVer),
		"reason", reason,
	)
}

var (
	reOldSuffix    = regexp.MustCompile(`^\.old-[0-9]+\.[0-9]+\.[0-9]+$`)
	reNewSuffix    = regexp.MustCompile(`^\.new-[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$`)
	reFailedSuffix = regexp.MustCompile(`^\.failed-[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$`)
)

// isOwnedStaleFile reports whether name is a stale temp/backup file created by
// wifisentinel for binaryBase (e.g. "wifisentinel.old-0.6.0",
// "wifisentinel.new-0.7.1.1234", "wifisentinel.exe.failed-0.7.1.1234").
// Files belonging to other tools in shared directories such as ~/.local/bin
// are never matched.
func isOwnedStaleFile(name, binaryBase string) bool {
	if binaryBase == "" || !strings.HasPrefix(name, binaryBase) {
		return false
	}
	suffix := strings.TrimPrefix(name, binaryBase)
	return reOldSuffix.MatchString(suffix) || reNewSuffix.MatchString(suffix) || reFailedSuffix.MatchString(suffix)
}

// CleanupStaleFiles removes leftover temp/backup files owned by binaryBase
// and interrupted `.wifisentinel-dl-*` download directories (never removing
// keepBackupPath or files belonging to other programs).
// Errors are ignored (e.g. Windows locks on an active supervisor binary).
func CleanupStaleFiles(dir, binaryBase, keepBackupPath string) {
	cleanupStale(dir, binaryBase, keepBackupPath, false)
}

func cleanupStale(dir, binaryBase, keepBackupPath string, keepAllOld bool) {
	if binaryBase == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	keepBase := filepath.Base(keepBackupPath)
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			if strings.HasPrefix(name, ".wifisentinel-dl-") {
				_ = os.RemoveAll(filepath.Join(dir, name))
			}
			continue
		}
		if keepBackupPath != "" && name == keepBase {
			continue
		}
		if keepAllOld && strings.HasPrefix(name, binaryBase) && reOldSuffix.MatchString(strings.TrimPrefix(name, binaryBase)) {
			continue
		}
		if isOwnedStaleFile(name, binaryBase) {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

// CleanupOnStartup removes leftover `.new-*`, `.failed-*`, and
// `.wifisentinel-dl-*` download debris after acquiring the single-instance
// daemon lock. It acquires state_dir/update-apply.lock first (skipping
// silently if `update --apply` is currently running) and preserves all
// `.old-*` backups while update-pending.json is active.
func CleanupOnStartup(exePath, stateDir string) {
	if stateDir == "" {
		return
	}
	resolved, err := resolveExecutablePath(exePath)
	if err != nil || resolved == "" {
		return
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return
	}
	lock, err := lockfile.Acquire(filepath.Join(stateDir, applyLockFile))
	if err != nil {
		// Another update (--apply) is in progress; do not touch its files.
		return
	}
	defer lock.Close()

	_, hasPending := LoadPending(stateDir)
	cleanupStale(filepath.Dir(resolved), filepath.Base(resolved), "", hasPending)
}

func copyFileAtomic(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".wifisentinel-copy-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return lockfile.RenameReplacing(tmpName, dst)
}

func syncDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = d.Sync()
	_ = d.Close()
}

// ApplyOptions configures StageAndApply.
type ApplyOptions struct {
	CurrentVersion   string
	ExePath          string
	StateDir         string
	ApplyNow         bool // true for `update --apply` (skips 72h soak)
	AllowNonOfficial bool // test-only; ignored when OfficialRelease=="true"
	Now              func() time.Time
	SoakDuration     time.Duration
	HealthWindow     time.Duration
	Download         DownloadOptions
}

// ApplyResult summarizes StageAndApply / CommitPreparedUpdate.
type ApplyResult struct {
	Applied       bool
	AlreadyOnDisk bool
	Decision      SoakDecision
	FromVersion   string
	ToVersion     string
	Pending       PendingUpdate
	SoakWaitLeft  time.Duration
	Warning       string
}

// PreparedUpdate holds a downloaded and verified candidate binary ready to be
// committed on the main loop while Healthy. Safe to produce in a background
// goroutine without touching the installed executable.
type PreparedUpdate struct {
	Ready         bool
	AlreadyOnDisk bool
	Decision      SoakDecision
	FromVersion   string
	ToVersion     string
	ExePath       string
	CandidatePath string
	StateDir      string
	HealthWindow  time.Duration
	SoakWaitLeft  time.Duration
	Warning       string
}

// Cleanup removes any unconsumed staged candidate binary.
func (p *PreparedUpdate) Cleanup() {
	if p != nil && p.CandidatePath != "" {
		_ = os.Remove(p.CandidatePath)
		p.CandidatePath = ""
	}
}

// PrepareUpdate runs eligibility, soak/release check, blacklist check, SHA-256
// download, and candidate `version` + `self-test` verification without touching
// the installed binary. Intended to run in a background goroutine so the main
// Wi-Fi monitor loop is never blocked during slow downloads.
func PrepareUpdate(ctx context.Context, opts ApplyOptions) (PreparedUpdate, error) {
	exePath, err := CheckSelfUpdateEligible(opts.ExePath, opts.AllowNonOfficial)
	if err != nil {
		return PreparedUpdate{}, err
	}

	var rel ReleaseFull
	var targetVer string
	dlOpts := opts.Download

	if opts.ApplyNow {
		rel, err = FetchRelease(ctx, dlOpts)
		if err != nil {
			return PreparedUpdate{}, err
		}
		if rel.Draft || rel.Prerelease || !IsStableSemver(rel.TagName) {
			return PreparedUpdate{Decision: SoakNoUpdate}, ErrNoUpdateAvailable
		}
		targetVer = normalizeTag(rel.TagName)
		if !semverLess(opts.CurrentVersion, targetVer) {
			return PreparedUpdate{Decision: SoakNoUpdate, FromVersion: opts.CurrentVersion, ToVersion: targetVer}, ErrNoUpdateAvailable
		}
	} else {
		soakRes, err := EvaluateSoak(ctx, SoakOptions{
			CurrentVersion: opts.CurrentVersion,
			StateDir:       opts.StateDir,
			Now:            opts.Now,
			SoakDuration:   opts.SoakDuration,
			Download:       dlOpts,
		})
		if err != nil {
			return PreparedUpdate{}, err
		}
		if soakRes.Decision != SoakReady {
			return PreparedUpdate{
				Decision:     soakRes.Decision,
				FromVersion:  opts.CurrentVersion,
				ToVersion:    soakRes.Version,
				SoakWaitLeft: soakRes.Remaining,
				Warning:      soakRes.Warning,
			}, nil
		}
		rel = soakRes.Release
		targetVer = soakRes.Version
		dlOpts.ExpectedChecksumsSHA256 = soakRes.ChecksumsSHA256
	}

	// If another process (e.g. `update --apply`) already installed targetVer
	// onto disk, skip re-downloading and let the running daemon hand off.
	if diskVer, err := diskVersionReader(ctx, exePath); err == nil && diskVer == targetVer {
		return PreparedUpdate{
			Ready:         true,
			AlreadyOnDisk: true,
			Decision:      SoakReady,
			FromVersion:   normalizeTag(opts.CurrentVersion),
			ToVersion:     targetVer,
			ExePath:       exePath,
			StateDir:      opts.StateDir,
			HealthWindow:  opts.HealthWindow,
		}, nil
	}

	if IsBlacklisted(opts.StateDir, targetVer) {
		return PreparedUpdate{FromVersion: opts.CurrentVersion, ToVersion: targetVer}, fmt.Errorf("%w: v%s", ErrBlacklistedVersion, targetVer)
	}

	candidatePath := fmt.Sprintf("%s.new-%s.%d", exePath, targetVer, os.Getpid())
	if err := DownloadAndVerifyRelease(ctx, rel, candidatePath, dlOpts); err != nil {
		_ = os.Remove(candidatePath)
		return PreparedUpdate{}, err
	}
	if err := VerifyCandidateBinary(ctx, candidatePath, targetVer); err != nil {
		_ = os.Remove(candidatePath)
		return PreparedUpdate{}, err
	}

	return PreparedUpdate{
		Ready:         true,
		Decision:      SoakReady,
		FromVersion:   normalizeTag(opts.CurrentVersion),
		ToVersion:     targetVer,
		ExePath:       exePath,
		CandidatePath: candidatePath,
		StateDir:      opts.StateDir,
		HealthWindow:  opts.HealthWindow,
	}, nil
}

// CommitPreparedUpdate performs the locked, version-checked binary swap for a
// PreparedUpdate. Must run on the main loop while Healthy (or in `--apply`).
func CommitPreparedUpdate(ctx context.Context, prep *PreparedUpdate) (ApplyResult, error) {
	if prep == nil || !prep.Ready {
		return ApplyResult{}, fmt.Errorf("no prepared update ready")
	}
	defer prep.Cleanup()

	if prep.AlreadyOnDisk {
		existing, _ := LoadPending(prep.StateDir)
		return ApplyResult{
			Applied:       true,
			AlreadyOnDisk: true,
			Decision:      SoakReady,
			FromVersion:   prep.FromVersion,
			ToVersion:     prep.ToVersion,
			Pending:       existing,
		}, nil
	}

	alreadyOnDisk, pending, err := SwapBinaryChecked(ctx, prep.ExePath, prep.CandidatePath, prep.FromVersion, prep.ToVersion, prep.StateDir, prep.HealthWindow)
	if err != nil {
		return ApplyResult{}, err
	}
	if !alreadyOnDisk {
		prep.CandidatePath = "" // renamed into place
	}
	return ApplyResult{
		Applied:       true,
		AlreadyOnDisk: alreadyOnDisk,
		Decision:      SoakReady,
		FromVersion:   prep.FromVersion,
		ToVersion:     prep.ToVersion,
		Pending:       pending,
	}, nil
}

// StageAndApply runs PrepareUpdate and CommitPreparedUpdate sequentially
// (used by `wifisentinel update --apply` and synchronous tests).
// When opts.ApplyNow is true, state_dir/update-apply.lock is held across the
// entire download, verification, and swap so startup cleanup in `run` never
// deletes in-flight `.new-*` or `.wifisentinel-dl-*` files.
func StageAndApply(ctx context.Context, opts ApplyOptions) (ApplyResult, error) {
	var applyLock *lockfile.Lock
	if opts.ApplyNow && opts.StateDir != "" {
		if err := os.MkdirAll(opts.StateDir, 0o700); err != nil {
			return ApplyResult{}, err
		}
		var err error
		applyLock, err = lockfile.AcquireWithRetry(ctx, filepath.Join(opts.StateDir, applyLockFile), applyLockWait)
		if err != nil {
			if errors.Is(err, lockfile.ErrLocked) {
				return ApplyResult{}, ErrApplyInProgress
			}
			return ApplyResult{}, err
		}
		defer applyLock.Close()
	}

	prep, err := PrepareUpdate(ctx, opts)
	if err != nil {
		return ApplyResult{
			Decision:     prep.Decision,
			FromVersion:  prep.FromVersion,
			ToVersion:    prep.ToVersion,
			SoakWaitLeft: prep.SoakWaitLeft,
			Warning:      prep.Warning,
		}, err
	}
	if !prep.Ready {
		return ApplyResult{
			Decision:     prep.Decision,
			FromVersion:  prep.FromVersion,
			ToVersion:    prep.ToVersion,
			SoakWaitLeft: prep.SoakWaitLeft,
			Warning:      prep.Warning,
		}, nil
	}
	if applyLock != nil {
		defer prep.Cleanup()
		if prep.AlreadyOnDisk {
			existing, _ := LoadPending(prep.StateDir)
			return ApplyResult{
				Applied:       true,
				AlreadyOnDisk: true,
				Decision:      SoakReady,
				FromVersion:   prep.FromVersion,
				ToVersion:     prep.ToVersion,
				Pending:       existing,
			}, nil
		}
		alreadyOnDisk, pending, err := swapBinaryCheckedLocked(ctx, prep.ExePath, prep.CandidatePath, prep.FromVersion, prep.ToVersion, prep.StateDir, prep.HealthWindow)
		if err != nil {
			return ApplyResult{}, err
		}
		if !alreadyOnDisk {
			prep.CandidatePath = ""
		}
		return ApplyResult{
			Applied:       true,
			AlreadyOnDisk: alreadyOnDisk,
			Decision:      SoakReady,
			FromVersion:   prep.FromVersion,
			ToVersion:     prep.ToVersion,
			Pending:       pending,
		}, nil
	}
	return CommitPreparedUpdate(ctx, &prep)
}
