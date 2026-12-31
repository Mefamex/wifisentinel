# TODO.DONE - WiFi Sentinel

> **Recording Rules:**  
> 1. **Reverse Chronological:** Always prepend the latest finished item at the **top**.  
> 2. **Repeatable Verification (No Raw Log Dumps):** Record the **repeatable command + short result**; not raw logs. CI is authoritative.  
> 3. **Sync with `TODO.md`.**  
> 4. **Timestamp:** `YYYY-MM-DD HH:MM` local; include timezone.  
> 5. **Rolling Window:** last 10-15; archive to `docs/archive/todo.done/YYYY-MM.md`.  
> 6. **Archive Read Rule.**

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions -->

---

Older entries: [`docs/archive/todo.done/2026-12.md`](./archive/todo.done/2026-12.md).

### [2026-12-31 04:10 +03:00] - v0.12.4 (Windows update, startup stop, supervisor; PR #69-#71)
- **Changes:** a new binary gets 90 s for its first run (Defender), `stop` finds a starting program, `doctor` without adapter, the supervisor judges only the version it started, Windows rename retry, macOS network line, 72 h wait by GitHub's clock.
- **Verification:** `go test -race ./...`, CI 6/6, Windows 11 VM (update, confirmation, rollback), live priority check; reviewed by a subagent, second scan by agy.

### [2026-12-30 02:51 +03:00] - v0.12.3 (safer update confirmation; PR #63)
- **Changes:** confirmation waits for a running apply, confirms only its own version and keeps unfinished downloads; the update state files are replaced with a retry on Windows.
- **Verification:** `go test -race ./...`, CI 6/6, live priority check; reviewed by a subagent.

### [2026-12-30 01:00 +03:00] - v0.12.2 (file audit fixes, update cleanup race; PR #61)
- **Changes:** Linux `priority system` changes exactly that network by UUID; the `.desktop` launcher opens; confirming an update no longer deletes a running apply's download.
- **Verification:** `go test ./...`, CI 6/6, `gio launch` of the launcher, live priority check; reviewed by subagents.

### [2026-12-28 05:30 +03:00] - v0.12.1 (code page 857 words, settings_cmd, plugin.yaml test)
- **Changes:** `netsh` words in code page 857 are recognised; `plugin.yaml` names the settings command; a test keeps its defaults in step (PR #57, #58).
- **Verification:** `go test ./...`, CI 6/6; reviewed by a subagent. Not run on a real Windows machine.

### [2026-12-28 01:45 +03:00] - Windows order and auto-connect, experimental (PR #52)
- **Changes:** `priority system` and `priority autoconnect` work through netsh; `priority list` and failover follow Windows' order.
- **Verification:** `go test ./...` with a fake netsh, CI 6/6; reviewed by a subagent and OpenCode. Not run on a real Windows machine.

### [2026-12-28 00:30 +03:00] - Auto-connect on request (PR #50)
- **Changes:** `priority autoconnect <ssid> on|off` (Linux); saved networks are read by UUID; `scripts/live-priority-check.sh` checks both computer settings before a release.
- **Verification:** `go test ./...`, CI 6/6, live check OK on a temporary profile; reviewed by a subagent and OpenCode.

### [2026-12-27 18:06 +03:00] - Markdown audit and feature records
- **Changes:** outdated README, feature and example-config statements fixed; five new records in `docs/features/`; continuous checks in `TODO.md`; a test keeps `config.example.yaml` complete.
- **Verification:** `go test ./...`; audit by a subagent, cross-check by a second subagent and agy.

### [2026-12-27 17:55 +03:00] - Power saving only on request (PR #46)
- **Changes:** new `disable_power_save` setting, default false; without it the computer's Wi-Fi power saving is not touched.
- **Verification:** `go test ./...` and CI 6/6 green; reviewed by a subagent and agy.

### [2026-12-27 09:10 +03:00] - Own network order (PR #43, #44)
- **Changes:** `priority set|remove` edit WiFi Sentinel's own list; `priority system` is the only command that changes the computer; `priority list` shows the failover order with reasons; a blocked portal waits for a running login.
- **Verification:** `go test ./...` and CI 6/6 green; reviewed by a subagent and agy.

### [2026-12-27 08:40 +03:00] - macOS and Windows adapter fixes after real-system CI (PR #40, #41)
- **Changes:** CI runs the real Windows/macOS commands; macOS "not associated" fallback, `priority set` disabled on macOS, radio restored after disconnect, Windows `netsh` interface argument.
- **Verification:** `go test ./...` and CI 6/6 green; reviewed by a subagent and agy. Not verified on a real Mac or a Windows machine with Wi-Fi.

### [2026-12-27 03:00 +03:00] - v0.8.1 (waits count sleep, interrupted radio cycle, power-save profile)
- **Changes:** cooldowns, slow retries and the hourly limit use the wall clock; limiter drops entries from the future; a radio cycle cut by stop is not reported as done; Linux does not rewrite a profile whose power save is already off.
- **Verification:** `go test -race` of recover, flow, state and wifi, `go vet ./...` for three OSes, read-only cross reviews; `make verify` and 3-OS CI before the tag.

### [2026-12-27 01:50 +03:00] - v0.8.0 (stop command, stale status, update re-check, panel JSON)
- **Changes:** added `wifisentinel stop` (cooperative, follows an update handoff), labelled old data in `status`, re-check of a waiting release when its 72h end (wall clock), `settings keys --json`, masked `logs --json`, install date in `update`.
- **Verification:** `go test -race` of the changed packages, `GOOS=windows|darwin go vet ./...`, two read-only cross reviews; `make verify` and 3-OS CI via the `release/v0.8.0` PR before the tag.

### [2026-12-24 06:50 +03:00] - v0.7.1 release preparation (bounded lock retries on update handoff and --replace)
- **Changes:** merged `fix/lock-retry` (`1cd7e5f`) adding `lockfile.AcquireWithRetry`, `waitForMetaOrAcquire` lock polling in `AcquireWithReplace`, 5s lock retry for supervised update handoffs (`WIFISENTINEL_SUPERVISED=1`, keeping plain `run` fail-fast with exit 4), 3s retry for `update-apply.lock`, cross-platform + Windows exclusive-handle tests, and bumped version to `0.7.1` across `CHANGELOG.md`, `internal/buildinfo/buildinfo.go`, `plugin.yaml`, `docs/NOTES.md`, `docs/TODO.md`, `README.md`, and `README.tr.md`.
- **Verification:** `make verify` (ALL_OK, 17/17 packages `-race`, 34 PASS / 0 FAIL) and 3-OS CI via `release/v0.7.1` PR before annotated tag `v0.7.1`.

### [2026-12-24 06:04 +03:00] - v0.7.0 release preparation (safe auto-update, self-test, SHA-pinned workflows)
- **Feature:** update
- **Changes:** merged `feat/auto-update` (`4daacb5`) adding `buildinfo.OfficialRelease`, `auto_update_enabled` (default `true`), 72h soak + `checksums.txt` SHA-256 pin, background download/verification, locked version-checked swap with `.old-<ver>` backups, built-in offline `wifisentinel self-test`, depth-1 foreground supervisor (Linux `Pdeathsig` + `LockOSThread`, Windows Job Object, macOS pipe EOF) with 90s rollback + disk WARN log + in-memory skip versions, startup debris cleanup, real-binary 3-OS E2E tests, SHA-pinned workflows + weekly Dependabot, and `docs/features/update.md`. Bumped version to `0.7.0` across `CHANGELOG.md`, `internal/buildinfo/buildinfo.go`, `plugin.yaml`, `docs/NOTES.md`, `docs/TODO.md`, `README.md`, and `README.tr.md`.
- **Verification:** `make verify` (ALL_OK, 17/17 packages `-race`, 34 PASS / 0 FAIL) and 3-OS CI via `release/v0.7.0` PR (awaiting review before merge/tag).

### [2026-12-24 05:03 +03:00] - v0.6.0 release preparation
- **Changes:** fixed YAML unmarshal internal struct/type leaks in `friendlyConfigError` (EN and TR), closed Turkish CLI/config/status/paths/current/gettext `LANGUAGE` gaps with AST and disk-log regression tests (`5670b2e`), and bumped version to `0.6.0` across `CHANGELOG.md`, `internal/buildinfo/buildinfo.go`, `plugin.yaml`, `docs/NOTES.md`, `docs/TODO.md`, `README.md`, and `README.tr.md`.
- **Verification:** `make verify` (ALL_OK, 34 PASS / 0 FAIL) and 3-OS CI via `release/v0.6.0` PR before annotated tag `v0.6.0`.
