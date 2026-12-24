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

### [2026-12-24 04:30 +03:00] - Language option (`auto`/`en`/`tr`) across `i18n`, `config`, `logx`, and `cli`
- **Feature:** i18n
- **Changes:** added zero-dependency leaf package `internal/i18n` (`en`/`tr` catalogs with `TestCatalogParity`, 3-OS `CGO_ENABLED=0` locale detection), `language` setting (`auto`/`en`/`tr`, `WIFISENTINEL_LANGUAGE`), localized `internal/logx` terminal output and `logs export` preview/prompt while keeping on-disk `slog` files 100% English, localized all human-facing `internal/cli` output (including `--help` `<= 80` runes in EN/TR, `doctor`, `settings`, `status`, `paths`, `update`, `friendlyConfigError`) while keeping JSON contracts and CLI grammar English, isolated CLI tests via `WIFISENTINEL_LANGUAGE=en` in `TestMain`, and documented `docs/features/i18n.md`.
- **Verification:** `go test -race -count=1 ./internal/i18n ./internal/config ./internal/logx ./internal/cli && go vet ./... && GOOS=windows go vet ./... && GOOS=darwin go vet ./... && bash scripts/check.sh` exit 0 (0 FAIL).
### [2026-12-24 04:22 +03:00] - v0.5.0 release preparation
- **Changes:** bumped version to `0.5.0` across `CHANGELOG.md`, `internal/buildinfo/buildinfo.go`, `plugin.yaml`, `docs/NOTES.md`, `docs/TODO.md`, `README.md`, and `README.tr.md`; updated `.github/workflows/release.yml` and `.goreleaser.yaml` so tagged immutable releases publish directly with the readable CHANGELOG heading and body. Includes `max_recovery_attempts` rename (compatible alias), RSSI-ranked failover candidate selection, cross-platform Windows `netsh` parsers, and `unknown_locale` fail-safe.
- **Verification:** `make verify` (ALL_OK, 34 PASS / 0 FAIL), `goreleaser check` exit 0, and 3-OS CI via `release/v0.5.0` PR before annotated tag `v0.5.0`.

### [2026-12-24 04:01 +03:00] - Cross-platform Windows netsh parsers and unknown-locale fail-safe
- **Changes:** extracted pure Windows `netsh` parsers from `internal/wifi/adapter_windows.go` into build-tag-free `internal/wifi/windows_parse.go`, shared `normalizeNetshKey` with `internal/wifi/signal.go`, added three-way `classifyNetshState` + unknown-locale fail-safe (`wifi.L2LinkUnknownLocale` skips all recovery in `internal/state/machine.go` and warns once in `internal/flow/decisionlog.go`, keeping verified EN/TR exact matching without unverified locale guesses), added cross-platform Windows EN/TR, macOS, and invented-locale (`Zustandx : foo`) tests across `internal/wifi`, `internal/state`, and `internal/flow`, documented `wlanapi.dll` (`syscall.NewLazyDLL`, `CGO_ENABLED=0`) in `docs/NOTES.md`, fixed stale `docs/features/log-export.md` link, and tagged v0.6.0/v0.7.0 targets in `docs/TODO.md`.
- **Verification:** `go test -race -count=1 ./internal/wifi ./internal/flow ./internal/state && go vet ./... && GOOS=windows go vet ./... && GOOS=darwin go vet ./... && GOOS=windows go test -c -o /dev/null ./internal/wifi && GOOS=darwin go test -c -o /dev/null ./internal/wifi` exit 0.

### [2026-12-24 03:52 +03:00] - Candidate ranking by RSSI
- **Changes:** added optional `wifi.VisibleSignalScanner` interface and build-tag-free `nmcli`/`netsh` visible-signal parsers (`internal/wifi/signal.go`), wired `VisibleNetworks` on Linux, Windows, and `MockAdapter` with fallback to `VisibleSSIDs` in `daemonRunner.refreshProfiles`, and added `flow.SelectCandidateWithSignals` so ties after `priority`, OS `autoconnect-priority`, and `Autoconnect` prefer stronger known RSSI (`< 0` dBm, known beats unknown `0`) before alphabetical fallback.
- **Verification:** `go test -race -count=1 ./internal/wifi ./internal/flow ./internal/state && go vet ./... && GOOS=windows go vet ./... && GOOS=darwin go vet ./...` exit 0.

### [2026-12-24 03:14 +03:00] - Rename `max_retries` to `max_recovery_attempts` (compatible alias)
- **Changes:** canonical setting renamed to `max_recovery_attempts` (`WIFISENTINEL_MAX_RECOVERY_ATTEMPTS`) across `internal/config`, `internal/cli`, `config.example.yaml`, `plugin.yaml`, and docs (`docs/ASK.md` V8). Legacy `max_retries` (`WIFISENTINEL_MAX_RETRIES`) remains supported as an alias in YAML, env, and `settings set`; when both are provided, `max_recovery_attempts` wins. `settings keys` and `settings show` display only the canonical name, and `settings set max_retries <n>` writes `max_recovery_attempts: <n>`.
- **Verification:** `go test -race -count=1 ./internal/config ./internal/cli ./internal/state ./internal/flow && go vet ./...` exit 0; `bash scripts/check.sh` 34 PASS / 0 FAIL.

### [2026-12-24 03:14 +03:00] - Local GoReleaser verification (`v2.20.7`)
- **Changes:** installed `goreleaser v2.20.7` locally (`go install github.com/goreleaser/goreleaser/v2@latest`), validated `.goreleaser.yaml`, ran snapshot build (6 platform archives + `checksums.txt`), and cleaned `dist/` with `make clean`.
- **Verification:** `goreleaser check` exit 0 (0 errors / 0 warnings); `goreleaser release --snapshot --clean` exit 0 (2s).

### [2026-12-24 03:05 +03:00] - Diagnostic cause tests (`dns_only`, refused DNS, IPv6 ULA)
- **Changes:** merged `test/cause-accuracy` (`fc17bfc` / `b7fcb68`) adding test cases in `internal/diag/diag_test.go` covering `dns_only`, refused DNS, and IPv6 ULA cause classification.
- **Verification:** merged on `main` (`b7fcb68`); `go test -race -count=1 ./internal/diag` covered in CI.

### [2026-12-24 02:57 +03:00] - Staticcheck cleanup (ST1008, SA4000) and gocyclo decision
- **Changes:** moved `statusErr error` to the last return value in `internal/flow/daemon.go` (`readStatus`, `ST1008`); split the two stateful `RateLimiter.Allow` checks in `internal/recover/recover_test.go` (`SA4000`). Left `internal/wifi/cmdlog.go` (`ofScript`) untouched because it is used on Windows (`adapter_windows.go:435,487`). Dropped the standalone `gocyclo` backlog item (PR #27 already reduced complexity; `gocyclo` is kept as an optional signal only, not a gate). (`goreleaser` was verified later in the `03:14` entry above.)
- **Verification:** `staticcheck` (`linux`/`windows`/`darwin`) - zero `ST1008`/`SA4000` warnings (only `U1000 ofScript` on non-Windows); `go test -race -count=1 ./internal/flow ./internal/recover` exit 0.

### [2026-12-24 01:45 +03:00] - Skip Wi-Fi recovery on DNS/VPN-only failures
- **Changes:** merged PR #26 (`KindDNSOnly` + bounded raw TCP check to `1.1.1.1:443` / `8.8.8.8:443` on DNS failure (IPv6 targets added in `d4fb61b`); `state.Machine.onDNSOnly` stays in `L7Degraded`, logs a warning, and emits no Wi-Fi recovery or failover actions). Combined with PR #24 (`HasIP()` / IPv6-only support) and PR #22 (`onNoIP` failover).
- **Verification:** `make verify` exit 0 (after merging #25, #27, and #26).

### [2026-12-24 01:32 +03:00] - Failover when the network gives no IP address
- **Changes:** merged PR #22 (`onNoIP` and `waitPortalNoIP` trigger failover to a backup after `offline_limit` DHCP renewals and `max_retries` reconnect attempts on normal networks, or after a failed DHCP renewal on portal-marked networks when `portal_failover_enabled` is on); aligned `"no IPv4"` messages to `"no IP"` for consistency with PR #24 (`HasIP()` / IPv6-only support).
- **Verification:** `make verify` exit 0 (`gofmt`, `go vet`, `check-leaks`, `go test -race -count=1 ./...`, 6-platform cross-build, `gitleaks`, `scripts/check.sh` 34 PASS / 0 FAIL).

### [2026-12-23 21:48 +03:00] - A cut-off check page is not a login page
- **Changes:** when `success.txt` or `connecttest.txt` breaks off and the received part has no login word, the check is `dead` (`rule=cut_off`), so recovery no longer waits for a login (`internal/probe/l7.go`).
- **Verification:** `go test ./internal/probe -run 'CutOff|Portal' -count=1` (failed before the fix).

### [2026-12-23 21:40 +03:00] - Detailed log explains an outage (v0.3.4)
- **Changes:** stages of each internet check, extra tests and probable cause after a failed check, command records, decisions with counters, incident id and source line, all in the detailed file only; export masking for every new field. Started by a real outage at 21:09 whose cause could only be found in other logs. CLI tests now run in a temporary folder.
- **Verification:** `go test -race ./...`; a 12-check outage gives the same main log, terminal output and recovery steps as the version before (golden file made by that version); the built program in a network namespace with a silent DNS server reports `cause=network_dns`. Windows and macOS only compiled.

