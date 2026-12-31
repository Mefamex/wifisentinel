# Safe Auto-Update and Built-In Self-Test

> **What It Does:** Keeps official GitHub Release installations of WiFi Sentinel up to date automatically (opt-out) after a 72-hour soak window, verifying `checksums.txt` SHA-256, exact `version` output, and built-in offline `wifisentinel self-test` before handing off to a foreground supervisor with automatic rollback.  
> **Status:** Active  
> **Private notes:** No  
> **Last verified:** 2026-12-31, v0.12.4  
> **Verification command:** `go test -race -count=1 ./internal/update ./internal/flow ./internal/selftest ./internal/supervisor ./internal/cli`

---

## 1. Invariants (DO NOT)

- **Official release builds only:** `internal/buildinfo.OfficialRelease` is `"false"` by default and is set to `"true"` only by `.goreleaser.yaml` during official GitHub Release builds. Local `go build` and `go install` binaries remain check-only and never overwrite themselves.
- **No `WIFISENTINEL_UPDATE_URL` or HTTP bypass in official builds:** When `OfficialRelease == "true"`, `WIFISENTINEL_UPDATE_URL`, `http://`, and non-allowlisted hosts are ignored/rejected, and the 72-hour soak window and 90-second health window cannot be shortened by any setting or environment variable.
- **Foreground only (`docs/ASKED/no-autostart.md`):** No detached process, service, or hidden background daemon is ever created. The updated binary runs in the same terminal (`stdin`/`stdout`/`stderr` attached) under a bounded depth-1 foreground supervisor.
- **Never modify `config.yaml`:** Auto-update never writes to the user's configuration file.
- **Never delete other tools' files:** Stale cleanup only touches files starting with our own binary name and matching `.old-X.Y.Z`, `.new-X.Y.Z.PID`, or `.failed-X.Y.Z.PID`.
- **Network outages are never rollback reasons:** Only a non-zero exit (including `exit 2` invalid config) before the 90-second health window elapses triggers rollback. Clean exits (`0`), user signals (`SIGINT`/`SIGTERM`/`SIGHUP`), and `exit 4` (already running) never roll back or blacklist a version.

---

## 2. How It Works

1. **72-hour soak & `checksums.txt` pin (`internal/update/soak.go`):**
   - While `wifisentinel run` is `Healthy` (once per 24h, and again as soon as a waiting release is due; wall-clock time, so sleep counts; when `update_check_enabled` and `auto_update_enabled` are both `true`), WiFi Sentinel checks the latest stable (non-draft, non-prerelease) GitHub Release over direct HTTPS (`Proxy: nil`, `ErrUseLastResponse`).
   - On first sight of a newer release, it downloads `checksums.txt` and records `version`, `first_seen`, and the `checksums.txt` SHA-256 digest in `state_dir/update-soak.json`.
   - The wait is measured with GitHub's `Date` header at both ends, so a wrong local clock neither shortens nor extends it (without the header the local clock is used). A stored `first_seen` more than an hour after the server time, written by an older version with a clock that was ahead, is replaced by the server time.
   - If `checksums.txt` changes during the 72-hour window, installation is aborted with a warning and the 72-hour timer resets. If the release is deleted (404), installation is cancelled. If a newer release appears, the timer resets for the newer release.
   - `wifisentinel update --apply` skips the 72-hour wait and installs immediately after full verification.
2. **Download & candidate verification (`internal/update/download.go`, `apply.go`, `internal/selftest`):**
   - Downloads `checksums.txt` (bound to the pinned soak digest in auto mode) and the platform archive (`.tar.gz` or `.zip`, at most 1 allowlisted HTTPS redirect, 5-minute archive timeout, 32 MiB cap).
   - Each run of a binary has 90 seconds: a virus scanner holds back the first run of a new file (Windows Defender: 11-12 s in a VM).
   - Verifies archive SHA-256, extracts only the expected binary, runs `<candidate> version` (exact line match `wifisentinel version X.Y.Z`), and runs `<candidate> self-test --json` (6 offline read-only checks inside an isolated temp dir).
3. **Swap, foreground supervisor & rollback (`internal/update/apply.go`, `internal/supervisor`):**
   - Backs up `machine.json` to `state_dir/machine.json.pre-update` and writes `state_dir/update-pending.json` BEFORE swapping binaries.
   - Saves the current binary as versioned `<exe>.old-<fromVersion>` (avoiding Windows file-lock collisions across consecutive updates) and installs the candidate.
   - On first update, the running process becomes a depth-1 foreground supervisor (Linux `Pdeathsig` + `runtime.LockOSThread`, Windows Job Object `KILL_ON_JOB_CLOSE`, macOS parent pipe EOF). On subsequent updates, the supervised child exits with code `75` so the same supervisor starts the newer binary without nesting deeper.
   - Startup `attempts` are persisted at the very start of `run` before loading config; clean exits decrement the counter. After 90 seconds the version is confirmed: the confirmation waits up to 5 minutes for a running `update --apply`, confirms only its own version, removes `.old-*` and `.failed-*` backups and never an unfinished download. If a new version crashes or exits `2` before 90 seconds, the supervisor blacklists it in `state_dir/failed-updates.json`, restores `<exe>.old-<fromVersion>` and `machine.json.pre-update`, prints a notice, and restarts the previous version.
   - The supervisor judges only the version it started. A newer one installed meanwhile is neither confirmed nor blacklisted: it is started and gets its own 90 seconds.

---

## 3. Security Model and Residual Risk

- **What is protected:** Corrupted/truncated downloads, captive-portal or MITM tampering, downgrade/prerelease tricks, package-managed directory overwrites, and crashing releases.
- **Residual risk:** there is no separate offline signing key (owner decision, 2026-12-30: not critical enough). Updates rely on GitHub immutable releases, 2FA/passkey account protection, SHA-pinned GitHub Actions workflows, and the 72-hour soak window rather than a separate offline signing key. A compromised GitHub account, token, or release workflow could publish a malicious release that would roll out automatically if not noticed and deleted within 72 hours. Users who prefer manual updates can disable automatic installation at any time with `wifisentinel settings set auto_update_enabled false`.

---

## 4. Manual Recovery

If a binary fails at the OS level before the program can start (e.g. power loss during a Windows rename or corrupted executable), restore the versioned backup manually:

- **Linux / macOS:** `mv ~/.local/bin/wifisentinel.old-<old-version> ~/.local/bin/wifisentinel`
- **Windows:** `ren wifisentinel.exe.old-<old-version> wifisentinel.exe`

---

## 5. Settings and Commands

- `auto_update_enabled` (`WIFISENTINEL_AUTO_UPDATE_ENABLED`): default `true`. Ignored if `update_check_enabled: false`.
- `wifisentinel self-test [--json]`: run the 6 built-in offline verification checks.
- `wifisentinel update --apply [--json]`: verify and install the latest stable release immediately without waiting 72 hours.

---

## 6. Verification Matrix (10 Proof Scenarios)

| # | Scenario | Automated Test |
| :--- | :--- | :--- |
| 1 | Successful transition (`v1 -> v2`, same terminal, pending cleaned, `config.yaml` untouched) | `internal/cli/e2e_real_binary_test.go` (`real_binary_auto_handoff_and_health_completion`), `internal/supervisor/e2e_update_test.go` (`apply_and_healthy_completion`) |
| 2 | Crashing new release (`exit 1` -> rollback `.old`, restore `machine.json`, blacklist, disk WARN log, restart `v1`) | `internal/cli/e2e_real_binary_test.go` (`real_binary_crash_rollback_and_disk_log`), `internal/supervisor/e2e_update_test.go` (`crash_triggers_rollback_and_blacklist`), `internal/update/apply_test.go` (`TestRollbackWritesWarnToDiskLog`) |
| 3 | Corrupted SHA-256 or mismatched `version` output (candidate rejected, old binary untouched) | `internal/update/download_test.go` (`TestDownloadAndExtractSHA256MatchAndMismatch`), `internal/update/apply_test.go` (`TestExactVersionLineMatching`) |
| 4 | Assets not yet uploaded (`404` -> not blacklisted, retried later) | `internal/update/download_test.go` (`TestDownloadAndExtractSHA256MatchAndMismatch` -> `ErrAssetsIncomplete`) |
| 5 | Interrupted/truncated download (EOF -> partial file removed, old binary untouched) | `internal/update/download_test.go` (`TestDownloadTruncatedEOFLeavesNoDestFile`) |
| 6 | Consecutive updates (`v1 -> v2 -> v3`, depth-1 supervisor, versioned `.old-<ver>`, Windows lock safe) | `internal/cli/e2e_real_binary_test.go` (`real_binary_consecutive_v1_v2_v3`), `internal/supervisor/e2e_update_test.go` (`consecutive_v1_v2_v3_handoff`) |
| 7 | 72-hour soak window not yet elapsed (waits until >= 72h) | `internal/update/download_test.go` (`TestSoak72HourWaitChecksumChangeReleaseDeletedAndNewerVersion`) |
| 8 | `checksums.txt` digest changed during soak or before install (aborts, warns, resets 72h) | `internal/update/download_test.go` (`TestSoak72HourWaitChecksumChangeReleaseDeletedAndNewerVersion`), `internal/update/apply_test.go` (`TestSoakChecksumsDigestBoundToInstall`) |
| 9 | Release deleted (`404`) during soak (cancels install) | `internal/update/download_test.go` (`TestSoak72HourWaitChecksumChangeReleaseDeletedAndNewerVersion`) |
| 10 | Manual `wifisentinel update --apply` (skips 72h wait; running daemon preserves `.old-<fromVer>`) | `internal/cli/e2e_real_binary_test.go` (`real_binary_apply_while_running_preserves_backup`), `internal/update/apply_test.go` (`TestSwapDoesNotOverwriteBackupWhenDiskAlreadyUpdated`) |

---

## 7. Related Files

- `internal/buildinfo/buildinfo.go` - `OfficialRelease` flag and `IsOfficialRelease()`.
- `internal/update/download.go`, `soak.go`, `apply.go` - HTTPS allowlist download, 72h soak, checksum pin, swap, rollback, blacklist.
- `internal/selftest/selftest.go` - built-in offline read-only verification suite.
- `internal/supervisor/supervisor.go`, `child_*.go` - depth-1 foreground supervisor and OS orphan prevention.
- `internal/cli/update.go`, `selftest.go`, `run.go` - CLI entry points and early `RecordStartupAttempt`.

---

## 8. Links

- **Decisions:** `docs/ASKED/history-2026-12.md` (J1), `docs/ASKED/no-autostart.md`
- **History:** Search `docs/TODO.DONE.md` for `**Feature:** update`
