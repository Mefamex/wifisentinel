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
)

const (
	// DefaultHealthWindow is the mandatory 90-second crash-free window before
	// an applied update is considered healthy. Fixed in official release builds.
	DefaultHealthWindow = 90 * time.Second

	pendingFile       = "update-pending.json"
	failedUpdatesFile = "failed-updates.json"
	machineBackupName = "machine.json.pre-update"

	maxStartupAttempts = 2
)

// Sentinel errors for eligibility, candidate verification, and apply.
var (
	ErrNotOfficialRelease = errors.New("auto-update is only enabled on official release binaries")
	ErrManagedInstall     = errors.New("binary is in a package-managed or system directory")
	ErrDirNotWritable     = errors.New("binary directory is not writable")
	ErrBlacklistedVersion = errors.New("version is blacklisted after a previous failure")
	ErrCandidateInvalid   = errors.New("downloaded candidate failed verification")
	ErrBackupMissing      = errors.New("backup binary is missing; cannot roll back")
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

// VerifyCandidateBinary runs `<candidate> version` and `<candidate> self-test --json`
// to confirm the downloaded binary reports the exact expected version and passes
// all offline self-tests before touching the installed executable.
func VerifyCandidateBinary(ctx context.Context, candidatePath, expectedVersion string) error {
	wantVer := "wifisentinel version " + normalizeTag(expectedVersion)

	verCtx, verCancel := context.WithTimeout(ctx, 10*time.Second)
	defer verCancel()
	var verOut, verErr bytes.Buffer
	verCmd := exec.CommandContext(verCtx, candidatePath, "version")
	verCmd.Stdout = &verOut
	verCmd.Stderr = &verErr
	if err := verCmd.Run(); err != nil {
		return fmt.Errorf("%w: version command failed: %v", ErrCandidateInvalid, err)
	}
	if !matchesExactVersionLine(verOut.String(), verErr.String(), wantVer) {
		combined := strings.TrimSpace(verOut.String() + "\n" + verErr.String())
		return fmt.Errorf("%w: version output %q does not exactly match %q", ErrCandidateInvalid, combined, wantVer)
	}

	stCtx, stCancel := context.WithTimeout(ctx, 30*time.Second)
	defer stCancel()
	var stOut, stErr bytes.Buffer
	stCmd := exec.CommandContext(stCtx, candidatePath, "self-test", "--json")
	stCmd.Stdout = &stOut
	stCmd.Stderr = &stErr
	if err := stCmd.Run(); err != nil {
		return fmt.Errorf("%w: self-test failed: %v (%s)", ErrCandidateInvalid, err, strings.TrimSpace(stErr.String()))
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

// CompletePending marks an active update healthy: removes update-pending.json
// and machine.json.pre-update, and best-effort cleans old backup binaries.
func CompletePending(stateDir string) error {
	p, ok := LoadPending(stateDir)
	if !ok {
		return nil
	}
	if p.MachineBackupPath != "" {
		_ = os.Remove(p.MachineBackupPath)
	}
	_ = os.Remove(filepath.Join(stateDir, pendingFile))
	if p.BinaryPath != "" {
		CleanupStaleFiles(filepath.Dir(p.BinaryPath), filepath.Base(p.BinaryPath), "")
	}
	return nil
}

// IsBlacklisted reports whether ver is listed in state_dir/failed-updates.json.
func IsBlacklisted(stateDir, ver string) bool {
	ver = normalizeTag(ver)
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

// RollbackPending restores the backup binary and machine.json.pre-update,
// blacklists the failed target version, and removes update-pending.json.
// If the backup binary is missing, binary restore fails, or blacklisting fails,
// RollbackPending returns an error and leaves update-pending.json on disk so
// recovery metadata is never lost.
func RollbackPending(stateDir, reason string) (string, error) {
	p, ok := LoadPending(stateDir)
	if !ok {
		return "", fmt.Errorf("no pending update to roll back")
	}

	if err := BlacklistVersion(stateDir, p.ToVersion, reason); err != nil {
		return p.FromVersion, fmt.Errorf("blacklist failed version v%s: %w", p.ToVersion, err)
	}

	if p.BackupBinaryPath == "" || p.BinaryPath == "" {
		return p.FromVersion, ErrBackupMissing
	}
	if _, err := os.Stat(p.BackupBinaryPath); err != nil {
		return p.FromVersion, fmt.Errorf("%w: %s", ErrBackupMissing, p.BackupBinaryPath)
	}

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

	if p.MachineBackupPath != "" && p.MachinePath != "" {
		if _, err := os.Stat(p.MachineBackupPath); err == nil {
			if err := copyFileAtomic(p.MachineBackupPath, p.MachinePath, 0o600); err == nil {
				_ = os.Remove(p.MachineBackupPath)
			}
		}
	}

	_ = os.Remove(filepath.Join(stateDir, pendingFile))
	return p.FromVersion, nil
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
// (never removing keepBackupPath or files belonging to other programs).
// Errors are ignored (e.g. Windows locks on an active supervisor binary).
func CleanupStaleFiles(dir, binaryBase, keepBackupPath string) {
	if binaryBase == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	keepBase := filepath.Base(keepBackupPath)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if keepBackupPath != "" && name == keepBase {
			continue
		}
		if isOwnedStaleFile(name, binaryBase) {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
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
	return os.Rename(tmpName, dst)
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

// ApplyResult summarizes StageAndApply.
type ApplyResult struct {
	Applied      bool
	Decision     SoakDecision
	FromVersion  string
	ToVersion    string
	Pending      PendingUpdate
	SoakWaitLeft time.Duration
	Warning      string
}

// StageAndApply orchestrates eligibility check, soak/release check, blacklist
// check, SHA-256 download, candidate `version` + `self-test` verification, and
// atomic binary swap.
func StageAndApply(ctx context.Context, opts ApplyOptions) (ApplyResult, error) {
	exePath, err := CheckSelfUpdateEligible(opts.ExePath, opts.AllowNonOfficial)
	if err != nil {
		return ApplyResult{}, err
	}

	var rel ReleaseFull
	var targetVer string
	dlOpts := opts.Download

	if opts.ApplyNow {
		rel, err = FetchRelease(ctx, dlOpts)
		if err != nil {
			return ApplyResult{}, err
		}
		if rel.Draft || rel.Prerelease || !IsStableSemver(rel.TagName) {
			return ApplyResult{Decision: SoakNoUpdate}, ErrNoUpdateAvailable
		}
		targetVer = normalizeTag(rel.TagName)
		if !semverLess(opts.CurrentVersion, targetVer) {
			return ApplyResult{Decision: SoakNoUpdate, FromVersion: opts.CurrentVersion, ToVersion: targetVer}, ErrNoUpdateAvailable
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
			return ApplyResult{}, err
		}
		if soakRes.Decision != SoakReady {
			return ApplyResult{
				Decision:     soakRes.Decision,
				FromVersion:  opts.CurrentVersion,
				ToVersion:    soakRes.Version,
				SoakWaitLeft: soakRes.Remaining,
				Warning:      soakRes.Warning,
			}, nil
		}
		rel = soakRes.Release
		targetVer = soakRes.Version
		// Bind the installation strictly to the exact checksums.txt digest
		// that survived the 72-hour soak window.
		dlOpts.ExpectedChecksumsSHA256 = soakRes.ChecksumsSHA256
	}

	if IsBlacklisted(opts.StateDir, targetVer) {
		return ApplyResult{FromVersion: opts.CurrentVersion, ToVersion: targetVer}, fmt.Errorf("%w: v%s", ErrBlacklistedVersion, targetVer)
	}

	candidatePath := fmt.Sprintf("%s.new-%s.%d", exePath, targetVer, os.Getpid())
	defer os.Remove(candidatePath) // no-op once renamed into place

	if err := DownloadAndVerifyRelease(ctx, rel, candidatePath, dlOpts); err != nil {
		return ApplyResult{}, err
	}
	if err := VerifyCandidateBinary(ctx, candidatePath, targetVer); err != nil {
		return ApplyResult{}, err
	}

	pending, err := SwapBinary(exePath, candidatePath, opts.CurrentVersion, targetVer, opts.StateDir, opts.HealthWindow)
	if err != nil {
		return ApplyResult{}, err
	}

	return ApplyResult{
		Applied:     true,
		Decision:    SoakReady,
		FromVersion: normalizeTag(opts.CurrentVersion),
		ToVersion:   targetVer,
		Pending:     pending,
	}, nil
}
