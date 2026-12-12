# TODO.DONE — WiFi Sentinel

> **Recording Rules:**  
> 1. **Reverse Chronological:** Always prepend the latest finished item at the **top**.  
> 2. **Repeatable Verification (No Raw Log Dumps):** Record the **repeatable command + short result**; not raw logs. CI is authoritative.  
> 3. **Sync with `TODO.md`.**  
> 4. **Timestamp:** `YYYY-MM-DD HH:MM` local; include timezone.  
> 5. **Rolling Window:** last 10–15; archive to `docs/archive/todo.done/YYYY-MM.md`.  
> 6. **Archive Read Rule.**

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions -->

---

### [2026-12-12 21:41 +03:00] - v0.2.0 released
- **Changes:** `1716f6e` version 0.2.0 (`buildinfo`, `plugin.yaml`, CHANGELOG). Annotated tag `v0.2.0`; `release.yml` published 6 archives + `checksums.txt`; release notes replaced with a readable summary. Requested by Mefamex (2026-12-12: "daha sonra da release'i çıkar").
- **Verification:** CI run 49010202740 success (ubuntu, windows, macos); release run 49010448241 success; `sha256sum -c checksums.txt` -> 6 OK; linux binary `version` -> 0.2.0, `update` -> up to date, local paths in binary -> 0; Windows zips have `.exe` + `.cmd`, darwin tars have `.command`.

### [2026-12-12 21:28 +03:00] - Review of the v0.1.2..main changes + fixes for v0.2.0
- **Changes:** Read every code change since v0.1.2 and the real Linux log. Fixed: `logs export` left SSIDs in `network="\"X\""`, `ssid_safe=`, `connect to "X"` and all JSON logs, and wrote the home path in its file list (`internal/logx/redact.go`, `export.go`); Ctrl+C during a status check started a `connect` step (seen twice in the real log); one failed status command counted as a disconnect; `53649be` also cut the backoff after recovery actions (`sleepFor`); `run --replace` against v0.1.2 returned a generic error, now exit `4` with instructions; stop polling 50 ms -> 250 ms; rate-limit timestamps from the future are dropped. Added `internal/flow/decisionlog.go` (reasons, repeats, hourly line) and `docs/features/logging.md`.
- **Verification:** `go test -race -count=1 ./... -> ok`; removing the shutdown and status guards makes `TestDaemonStopDuringStatusDoesNotRecover` and `TestDaemonToleratesShortStatusFailures` fail; live on Linux with isolated XDG folders: plain second `run` -> exit 4, `run --replace` handover 257 ms, both exit 0, `running: false` after stop; real log exported in both levels -> 0 lines with the SSID or user name.

### [2026-12-12 20:50 +03:00] - PRs #7, #8, #9, #11 merged + daemon/state log-driven fixes
- **Changes:** Merged contributor PRs from `yusufyasincelik2-sys`: #11 (`logs export` dispatch, fixes #10), #7 (Windows 24H2 adapter + `probe_url`/`layers`/first-poll `recovered`, fixes #6, refs #3), #8 (cooperative `run --replace`, persisted `RateLimiter`, launchers), and #9 (`state >= 85%` + `logx`/`recover`/`contract` coverage, with synthetic `/home/` path fix for `check-leaks.sh`). Added follow-up fixes from real Linux usage logs: capped daemon sleep at `interval_sec` during `l7_exhausted`/cooldown waits, fixed first-exhaustion `slow_retry` multiplier off-by-one (`1x` then `2x`), demoted steady-state `internet reachable` and repeated wait logs to `debug`, removed duplicate `detail=` attribute in `logDecision`, and wrote `running: false` + `last_error: ""` on clean shutdown. Populated labels, issue types, and assignees across all issues and PRs.
- **Verification:** `make verify` (gofmt, `go vet ./...`, 6-target cross-vet, `go test -race -count=1 ./...`, `scripts/check-leaks.sh`, `gitleaks`, `scripts/check.sh -> 34 PASS, 0 FAIL`) all green.

### [2026-12-11 00:20 +03:00] - v0.1.2 released
- **Changes:** `4c16fde` version 0.1.2 (`buildinfo`, `plugin.yaml`), CHANGELOG section, removed the unknown top-level `common_env` key from `.goreleaser.yaml`. Annotated tag `v0.1.2`; the tag-triggered `release.yml` (GoReleaser) published 6 archives + `checksums.txt` (first successful CI release; v0.1.1 was uploaded by hand). Release notes replaced with a readable summary. Mefamex approved ("benim yerime de onları sen yap. hallet her şeyi").
- **Verification:** CI 4c16fde success; release run 48649415261 success; `gh release download v0.1.2` + `sha256sum -c checksums.txt` -> 6 OK; linux binary `version` -> 0.1.2, `update` -> "v0.1.2 is up to date", `strings | grep -cE '/home/|/mnt/'` -> 0; Windows zip has `.exe` + `.cmd`, darwin tar has `.command`. Local `make dist VERSION=0.1.2` also built and verified as a fallback.

### [2026-12-10 23:56 +03:00] - Contributor PRs #4, #1, #5, #2 merged
- **Changes:** Squash-merged MERCANX25's fixes from the Windows 11 report (issue #3): `4582e1d` default config (`ssid` empty) now reconnects to the last connected network after the link drops (cooldown and portal guards still apply); `e13c4c0` `probe --json` `duration_ms` is milliseconds (`DurationMS int64`); `4a74ce4` CLI tests use an isolated `TestMain` home and unset `WIFISENTINEL_*`; `d54e64f` Windows `windowsBuild()` reads the build (3rd field), `AP BSSID` parsed, real `Rssi` used before the `Signal %` estimate.
- **Review:** each diff read line by line; no workflow or packaging files touched; all four merged together on a temp branch first; reverting only the #4 fix makes its new test fail (test is real).
- **Verification:** fork CI runs approved: 48353739942, 48378588709, 48358154058, 48358409238 all success. On merged `main` (`d54e64f`, code identical to the tested branch): `gofmt -l` empty; `go vet ./...` linux/windows/darwin clean; `go test -race -count=1 ./... -> ok`; `make check -> 34 PASS, 0 FAIL`.

### [2026-12-09 21:39 +03:00] - Replace-run design (docs only, not implemented)
- **Changes:** opencode (session `ses_da445abfcffeiGDn78GNpJ8C2g`, driven by Mefamex) wrote the last-run-wins design: `docs/superpowers/specs/2026-12-09-last-run-wins-replace-run-design.md`, `docs/ASKED/replace-run.md`, `docs/ASK.md` S7, `docs/NOTES.md`, `docs/TODO.md` item 13, `CHANGELOG.md` Unreleased. An independent opencode subagent recheck found 8 wording errors (lock path, launcher line, `PRE_PUSH_CHECKLIST.md` path, `stopped` vs `Stopped`, goreleaser remote publish, ...); all fixed in the docs. No Go or launcher file changed.
- **Finding kept for later:** `wifisentinel run --replace` today is **not rejected**; `cmdRun` ignores extra args and starts a normal `run`. The implementation must parse the flag and test it.
- **Verification:** `make check -> 34 PASS, 0 FAIL`; `git diff --check -> 0`; `dist/` empty. The opencode session then stopped at 22:30 (free-model limit, then "Compaction summary reached the output token limit").

### [2026-12-09 21:24 +03:00] - Empty SSID + startup log key (issue #3)
- **Changes:** `logx.SafeSSID("")` returns `""` (was `"\"\""`, so `status --json` showed a quoted empty string after a disconnect); human `status`/`once` print `(none)`; daemon start log key `version_state` -> `state`. Commit `20a3713`.
- **Verification:** `go test -race -count=1 ./... -> ok`; CI run 48373441385 success. Re-tested on Windows by MERCANX25 (issue #3).

### [2026-12-09 20:07 +03:00] - `settings show` lists every key (issue #3)
- **Changes:** hand-written field list replaced by a loop over `config.Keys()` + `currentValue`; new `settings_show_test.go` (reads `ErrOut`, because human output goes to stderr via `App.printf`). Commit `44f0a87`. README / README.tr: Go 1.27+ and lowercase clone folder (`6720bba`).
- **Verification:** `go test ./internal/cli -count=1 -> ok`; CI runs 48357708647 and 48357394955 success.

### [2026-12-09 20:05 +03:00] - Daemon update check (J1 finished)
- **Changes:** opencode (detailed brief, model `opencode/seaglass-alpha-free`) added `flow.Options.UpdateCheck`; the daemon checks GitHub Releases once per 24h, only while `Healthy`, only if `update_check_enabled`, never in `once`; logs Info "update available", errors at Debug. `internal/cli/run.go` wires `update.Check`. Tests: `TestDaemonUpdateCheckOncePerDayWhenHealthy`, `...Disabled`, `...SkippedInOnce`. Diff reviewed by the Claude orchestrator before commit `bbcad15`.
- **Verification:** `go test -race -count=1 ./internal/flow ./internal/cli -> ok`; `GOOS=windows go vet ./...`, `GOOS=darwin go vet ./...` clean; CI run 48357275471 success.

### [2026-12-09 19:54 +03:00] - `internal/wifi` parser tests + netsh fix
- **Changes:** opencode (detailed brief) added `cmd_test.go`, `adapter_linux_test.go`, `adapter_windows_test.go`, `adapter_darwin_test.go` (10 tests) and `isConnectedState` in `adapter_windows.go`: `strings.Contains(state, "connected")` also matched `"disconnected"`; now exact match on `connected` / `bağlı` / `bağlandı`. opencode also checked the Windows/Darwin tests on Linux in a scratch copy (build tags removed). Commit `00c4b2e`.
- **Verification:** `go test -count=1 ./internal/wifi -> ok`; `GOOS=windows go test -c -o /dev/null ./internal/wifi`, same for darwin -> builds; CI run 48354954549 success.

### [2026-12-09 18:55 +03:00] - CI green on all OSes + version fallback
- **Changes:** `config_test` skips POSIX 0600 check on Windows; `TestDaemonSingleInstance` waits for the background daemon before TempDir cleanup (macOS race); `release.yml` YAML fixed (`fallback: make` in a plain scalar broke parsing, so every push showed a failed Release run); `buildinfo.Version` default 0.1.1 + `go install ...@vX.Y.Z` reads the module version.
- **Verification:** GitHub Actions CI run 48339800341: 6/6 jobs success (ubuntu, windows, macos, cross-compile, gitleaks, checks); `go test -count=1 ./... -> ok`.

### [2026-12-09 05:23 +03:00] - v0.1.1 released (clean history)
- **Changes:** History squashed to one commit, old v0.1.0 tag/release removed, `v0.1.1` published with 6 archives + `checksums.txt` (decision A in `docs/ASK.md` S1; Mefamex: "A seçeneği tabiki"). Done by the Claude orchestrator in night mode after the opencode rework (`147fec7` local) was reviewed.
- **Verification:** `gh release view v0.1.1` lists 6 archives + checksums.txt.

### [2026-12-09 05:02 +03:00] — Feedback-driven rework + verification
- **Changes:** Applied review findings: removed tracked `wifisentinel` binary + `.env.example`, `wifisentinel.desktop`, `cmd/wifisentinel/commands/`; added `internal/cli`, `internal/flow`, `internal/recover`, `internal/update`, `internal/logx/safe.go`; rewritten `internal/state` (portal/ladder/cooldown/failback/persist); probe per-URL checks; config `Cmd`, portal/failover/rate-limit keys; launchers (`.cmd`, `.command`, `.desktop`, sh); `plugin.yaml`; `.goreleaser.yaml`; `Makefile`; hooks; CI; `scripts/check.sh`, `scripts/check-leaks.sh`; `tools/build`; README + README.tr + CHANGELOG + conventions docs; `.gitignore`. 
- **Root Cause / Problem:** Full review found broken build, stubs, hygiene leaks, CLI contract mismatches, missing safety (H1/H2/H3/H4/H10), docs inaccuracies, missing packaging.
- **Verification:** `make verify → 34 PASS, 0 FAIL + ALL_OK`, `go test -race -count=1 ./... → ok`, `make dist VERSION=0.1.0 → 6 artifacts + checksums`, `go build -trimpath`, `strings ... grep -cE '/home/|/mnt/' → 0`, cross `GOOS={linux,windows,darwin} GOARCH={amd64,arm64} go build ./...`. 
- **Feature:** core + cli + logx + packaging + docs + release-prep

### [2026-12-09 05:01 +03:00] — CLI restructure + safe logging + tests
- **Changes:** `cmd/wifisentinel/main.go` slim; `internal/cli`; `settings show/set/preset/init/keys`; `logs export`; `doctor`; `version`, `paths`, `status`; `SafeSSID`. 
- **Verification:** `go test ./internal/cli/ -count=1 → ok`; manual `help`, `version`, `paths`, `status`, `settings`. 
- **Feature:** cli
