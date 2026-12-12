# TODO.DONE - WiFi Sentinel

> **Recording Rules:**  
> 1. **Reverse Chronological:** Always prepend the latest finished item at the **top**.  
> 2. **Repeatable Verification (No Raw Log Dumps):** Record the **repeatable command + short result**; not raw logs. CI is authoritative.  
> 3. **Sync with `TODO.md`.**  
> 4. **Timestamp:** `YYYY-MM-DD HH:MM` local; include timezone.  
> 5. **Rolling Window:** last 10–15; archive to `docs/archive/todo.done/YYYY-MM.md`.  
> 6. **Archive Read Rule.**

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions -->

---

Older entries: [`docs/archive/todo.done/2026-12.md`](./archive/todo.done/2026-12.md).

### [2026-12-13 00:21 +03:00] - Contributor PR #12 merged + follow-up fixes
- **Changes:** PR #12 from `yusufyasincelik2-sys`: probes ignore the proxy variables, IPv6 redirect hosts, `explorer.exe` without `cmd`, no disconnect or radio cycle on portal networks without an IPv4 address. Merge allowed by Mefamex (2026-12-13: "incele pr'ı eğer uygunsa merge edebilirsin"). Fixed right after the merge: the PR stopped asking for an address after `offline_limit` tries and then waited forever; it also kept the user on a backup without an address when the main network was a portal; its proxy test passed without the fix; decoded invisible characters could reach the log. Every md file reviewed.
- **Verification:** two-hour simulation of a network without an address, before and after; each new test fails when its fix is removed; `go vet` linux/windows/darwin, `go test -race -count=1 ./... -> ok`; `make verify -> 34 PASS, 0 FAIL`. `explorer.exe` not tried on a real Windows device.

### [2026-12-12 23:19 +03:00] - v0.3.1 released
- **Changes:** version 0.3.1 (`ac7e28c`), annotated tag `v0.3.1`; `release.yml` published 6 archives + `checksums.txt`. Approved by Mefamex (2026-12-12: "Evet, yayınla").
- **Verification:** CI run 49020655280 success; release run 49020912689 success; `sha256sum -c checksums.txt` -> 6 OK; linux binary `version` -> 0.3.1, `update` -> up to date, local paths in binary -> 0; Windows zips have `.exe` + `.cmd`, darwin tars have `.command`.

### [2026-12-12 23:06 +03:00] - Live failover test on Linux + metered fix
- **Changes:** a network in `priority` may be metered (`SelectCandidate`, `markMetered`). Found live: the phone hotspot was used once and then ignored.
- **Verification:** real Wi-Fi card, two real networks (captive portal network and phone hotspot), short test timings, rescue script in the background. (1) Link cut -> reconnected at the first attempt. (2) Main network refusing connections (outage injected for that network only) -> 3 attempts -> hotspot online after 99 s -> back on the main network 13 s after it worked again. (3) Link up but no internet (portal logout): before the fix no failover, after the fix hotspot online after 178 s, then return. `go test -race ./internal/flow ./internal/state -> ok`.

### [2026-12-12 22:41 +03:00] - v0.3.0 released
- **Changes:** version 0.3.0 (`a3f48b2`), annotated tag `v0.3.0`; `release.yml` published 6 archives + `checksums.txt`. Every md file reviewed. Requested by Mefamex (2026-12-12: "release de çıkarabilirsin").
- **Verification:** CI run 49016171047 success (ubuntu, windows, macos); release run 49016589699 success; `sha256sum -c checksums.txt` -> 6 OK; linux binary `version` -> 0.3.0, `update` -> up to date, local paths in binary -> 0; Windows zips have `.exe` + `.cmd`, darwin tars have `.command`.

### [2026-12-12 22:25 +03:00] - Daily logs, patient reconnect, failover on by default
- **Changes:** Answers from Mefamex (2026-12-12, `docs/ASK.md` S3, S9, S10, V7). Two log files per day with a size and count limit (`internal/logx/daily.go` replaces `rotate.go`); reconnect pauses 10/20/40/60 s and the cooldown starts after `max_retries` failures; `failover_enabled: true` by default. Found on the way and fixed: failover never started while the lost network was cooling down; the lost network could be offered as its own backup; without `ssid` there was no way back to the first network; the return check used the signal of the wrong network; Linux ignored `connection.metered` and auto-connect off; a failed return could interrupt a working backup every 5 minutes. New setting `portal_failover_enabled` (off). macOS launcher and `plugin.yaml` texts are English. All md files reviewed.
- **Verification:** `go test -race -count=1 ./... -> ok`; `GOOS=windows|darwin go vet ./... -> ok`; `make verify -> 0 FAIL`; simulation with the built binary, fake `nmcli`/`iw`/`rfkill` and isolated XDG folders: link lost -> tries after 0, 10 and 30 s -> backup after 77 s (metered and manual networks skipped) -> failed return -> return home when it works again. Not tested between two real networks.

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
