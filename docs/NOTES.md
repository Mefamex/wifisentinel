# NOTES — Engineering Memory and Technical Constraints

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions -->

## 1. Architecture Decisions and Trade-offs

- **Split:** `probe` measures, `state` decides, `recover` applies, `flow` wires. `probe` + `state` never modify the network. `recover` executes `state.Action`; it never decides.
- **Single-instance lock** before any network-changing action; atomic `runtime.json` (contract) + `machine.json` (machine persistence); `/tmp` not used for lock; `$XDG_RUNTIME_DIR` first on Linux.
- **Cancellation** uses `context.Context`; interruptible `sleep`; `signal.NotifyContext`; on shutdown flush state, release lock, close logs. `CycleRadio` cancellation attempts `EnsureRadioOn`.
- **Config:** `env > YAML > defaults`; YAML parsed, never sourced; strict known keys; validated ranges; atomic `0600`; `WIFISENTINEL_CONFIG`; `Render` template; embedded `config.example.yaml`. 
- **Logging:** `slog`; RFC3339; `version`,`os`,`arch`; size rotation 2MB×5; `Secret`; `SafeSSID`; `logs export` per-export salt; `standard`/`strict`; no raw SSID injection; `untrusted_fields`. Live logs use `SafeSSID`; pseudonymization only for export.
- **Portal safety:** `portal_grace`; `portal_blocked`; per-network `cooldown`; `portalNetworks` 24h + `portal_ssids`; at most one `renew_dhcp` per cooldown on portal-marked; `portal_helper_status_cmd` argv JSON `state`; no shell. Original reason: portal networks + sibling login helpers would otherwise loop re-login → account lock.
- **Update check (J1):** CLI `update` / `version --check` (24h disk cache) and the daemon via `flow.Options.UpdateCheck`: once per 24h, only while `Healthy`, only if `update_check_enabled`, never in `once`, never installs. Offline errors are Debug-level only, so a missing network never spams the log. `lastUpdateCheck` is in-memory (resets on restart).
- **Version string:** `buildinfo.Version` defaults to `0.1.1`; `init()` reads `debug.ReadBuildInfo()` so `go install ...@vX.Y.Z` reports the real version. `(devel)`, pseudo-versions, `+dirty` and non `x.y.z` values are ignored; `-ldflags -X` from `make`/goreleaser still wins.
- **Rate limits:** `max_actions_per_hour`, `max_radio_cycles_per_hour`, exponential backoff, `slow_retry` cap. 
- **Recovery legality:** no `modprobe -r`, no `reboot`, no auto BSSID roaming, no auto `rfkill unblock`, no password login, no random MAC toggles, no auto metered. `rssi_warn_dbm` warning only.
- **Failover:** `failover_enabled`; candidate filtering; `metered`, `exclude`, `cooldown`, `visible`, `priority`; `metered_ssids`. Failback hysteresis.
- **Replace Run (proposed; not implemented):** `docs/superpowers/specs/2026-12-09-last-run-wins-replace-run-design.md`. Currently plain `run`, `once`, no-args read-only; currently shipped launchers call `run`; currently lock `ErrLocked`→`ErrAlreadyRunning`, no stop/restart/replace. Target `wifisentinel run --replace`, last-run-wins among serialized replacements, gracefully stop matching current `run`, wait lock release after old `lockfile.Lock.Close`, no overlap, no hard kill, no wrong-instance kill, no restart-in-place. Reuse shipped `.cmd`, `.command`, `.desktop`, Linux sh; target rewire `run`→`run --replace`. Plain `run` rejects. Currently `machine.json`, `runtime.json`, cancellation + `EnsureRadioOn`, lock release are existing; `saveRuntime` runs before `defer lock.Close`. Currently `lastUpdateCheck`, keepalive, reminder, profiles, `cycles`, in-memory `RateLimiter` reset; persisted `Cooldowns`, `PortalNetworks`, `LastRenewPortal`, `SlowRetryMul`, other `PersistedState` can restore. `max_actions_per_hour`, `max_radio_cycles_per_hour` currently are **not cross-restart safe**; replacement must preserve/test or explicitly revise, not silently assume. Same resolved per-user `LockFile`, not original working directory; new invocation env/config, not restart-in-place. `make dist`, `make release`, `tools/build`, `.goreleaser`, `dist` generated + gitignored; `make dist` doesn't clean; stale artifacts can remain; `checksums.txt` has one line per artifact. Generated `dist/` contents were removed in this workspace; release still requires inventory + rebuild verification.

## 2. Discarded Approaches (Dead Ends)

- `nmcli monitor` event-only monitoring rejected; periodic layered probes chosen.
- `cmd/wifisentinel/commands/` over-fragmentation dropped; `internal/cli`.
- `logx` duplicates `Tail*`, `HumanBytes`, `Summary`, `FormatLogLine`, `Logger.Log`, `LogWithFields`, `Redactor.Rotator` removed. `Logger` wrapper removed; returns `*slog.Logger`.
- `.env` + `.env.example` removed; no secrets. 
- `docs/ASKED/cgo-enabled.md` dropped; recorded as constraint.
- `plan.md` private; not in public history. 
- Portal `substring` helper matching replaced with JSON `state`.
- Connect on portal networks blocked.
- justfile not chosen; Makefile.
- **Replace-run rejected shortcuts:** silent hard kill (`SIGKILL`, `Process.Kill`, `TerminateProcess`, `taskkill /F`, `pkill`, `killall`); killing PID read from lock/request without verified instance identity + process identity + PID-reuse protection; breaking/deleting active lock; starting replacement before old cancellation + restoration + `saveRuntime` + lock release; killing unrelated / wrong-instance / wrong-user / other app / `once` / `probe` / `update`; killing `restart`-in-place + original cwd/exe/args/env restore; changing plain `run` auto-takeover; `os.Exit` shortcut; resetting persisted recovery state; silently resetting rate limits. Use cooperative `ctx` cancellation + matching instance stop request + atomic `Acquire`; fail closed + honest timeout.

## 3. Verified Constraints and Thresholds

- `go` directive `1.27.4`; binary `CGO_ENABLED=0`; `-trimpath`. Single binary; no CGO.
- Linux NetworkManager required; `nmcli` + `iw` (RSSI); `rfkill`; `LC_ALL=C`. Linux verified. `nmcli` profile name != SSID; `GENERAL.CONNECTION` not used as SSID; `GENERAL.STATE` checked `100 (connected)`; `802-11-wireless.ssid`. Gateway filtered per interface. 
- Windows: Win11 24H2+ location permission hides SSID/BSSID. `errorSharingViolation=32`. `netsh` output localization; English+Turkish keys; `ipconfig /renew` + `route print`; elevated actions return `ErrNeedsAdmin`/logged; `CycleRadio` needs elevated prompt; `EnsureRadioOn` uses real interface. **Not real-device verified.**
  - **Revision 2026-12-09:** first real-device report (issue #3, Windows 11 build 26300, English UI, Turkish locale, Intel AX201, not elevated): read-only commands, `once`, `reconnect`, single instance and stale lock all OK. Found: default config never reconnects (#4), `duration_ms` in ns (#1), build/BSSID/RSSI parsing (#2), `DisablePowerSave` never matches. Still experimental until those merge. **Revision 2026-12-10:** #1, #2, #4 merged; `DisablePowerSave`, profile vs SSID and empty `l2_link`/`l3_ip` still open, so Windows stays experimental.
- macOS: macOS 14+ `<redacted>`/empty SSID; `networksetup -getairportnetwork`; location permission requires signed app bundle; reduced L3/L7-only mode; don't `disconnect` by `airportpower off`; don't run `system_profiler` per poll; `ipconfig` may need admin. **Not real-device verified.**
- Captive portal probes: 4 URLs; `generate_204`→204; `success.txt`→200 "success"; `connecttest.txt`→200 "Microsoft Connect Test"; unknown→2xx; other 200=portal; 3xx portal; `Location` host only 64; DNS all hosts; per URL 3s. 
- `SafeSSID` max 32 bytes; control + invalid UTF-8 escape; quoted; bound. 
- `status` `state` lowercase; `schema_version` integer 1; SSID safe. 
- `Failover` default `failover_enabled=false`; `failback` inert when failover off. 
- Release remote actions NOT performed by agent; require explicit approval. `v0.1.0` remote tag/release pre-exists; local tag history was rewritten; remote cleanup commands prepared in `docs/ASK.md` S1. 
  - **Revision 2026-12-09 05:23:** S1 option A was applied (history squashed, `v0.1.0` tag + release deleted, `v0.1.1` published). The rule stays: remote actions only with explicit approval.

## 4. Platform Quirks and Gotchas

- `systemd` user unit; no `sudo`; `WIFISENTINEL_*`; `Reload`. 
- Linux `.desktop` `Terminal=true`; `%k`; `wifisentinel-launcher.sh`. Windows `.cmd` CRLF + `chcp 65001`. macOS `.command` + `Kapatmak için Enter`.
- Unsigned binaries: Windows SmartScreen `More info -> Run anyway`; macOS Gatekeeper right-click `Open` or `xattr -d com.apple.quarantine`. 
- Randomized MAC on portal networks can drop session; disable per-network randomized MAC; `keepalive_sec` default 0. 
- Metered / phone hotspot: set `metered_ssids`, `exclude_ssids`. 
- **netsh state text:** `strings.Contains(state, "connected")` also matches `disconnected`; use exact match (`isConnectedState`). netsh labels change by build (`BSSID` -> `AP BSSID`; `Radio status` missing on 24H2+) and by language; values are localized too (`Durum: Bağlı`).
- **Windows adapter properties:** `-DisplayName 'Power Saving Mode'` is driver-localized and vendor-specific; it never matched on the test machine. Prefer `RegistryKeyword` or make it opt-in (open, issue #3).
- **Windows file mode:** `os.Chmod(0600)` does not give POSIX `0600` on NTFS; tests must skip the permission bit check on Windows.
- **macOS tests:** a daemon goroutine still writing into `t.TempDir()` makes cleanup fail with "directory not empty"; cancel and wait for the goroutine (`done` channel) before the test returns.
- **GitHub Actions YAML:** a plain scalar containing `: ` (`echo "...; fallback: make"`) is parsed as a mapping and the whole workflow fails to load; use a block scalar (`run: |`). Local check: `python3 -c 'import yaml,sys; yaml.safe_load(open(sys.argv[1]))' file`.
- **GoReleaser config:** v2 rejects unknown top-level keys; a YAML anchor holder like `common_env:` breaks `goreleaser release`. Keep `.goreleaser.yaml` to known keys only. With that removed, the tag-triggered `release.yml` published v0.1.2 on its first real run (2026-12-11).
- **Fork PR CI:** first-time contributor runs stay `action_required` until approved (`gh api -X POST repos/Mefamex/wifisentinel/actions/runs/<id>/approve`).
- **CLI output streams:** `App.printf` writes human output to **stderr** (`ErrOut`); JSON goes to stdout. Tests for human text must read `ErrOut`.

## 5. Lessons Learned and Heuristics

- **No verification theater.** Run `go vet`, `go test -race`, `make verify`, `make dist`, real binary `--help`, `paths`, `status`, `settings`, `doctor`. Record real outputs. 
- **No stubs in advertised commands.** 
- **No remote push/tag/release delete/force without approval.** Local history cleanup only. 
- **Atomic commits.** 
- **"Gizli dosyayı amend ile çıkardıysan etiketleri de kontrol et"** — check `git tag --contains`. 
- **"-trimpath olmadan binary kişisel yol sızdırır"** — verify `strings`. 
- **Self-update rule (future):** verify SHA-256 from checksums.txt (same release, HTTPS); never run unverified download. 
- **Feature docs in same commit.**
- **Default config must work (2026-12-09):** `ssid` is empty by default, so any recovery path that uses `cfg.SSID` / `cfg.Target(current)` after the link is gone has no target. Always fall back to the last connected SSID (#4). Test the default config, not only a configured one.
- **Tests must be hermetic:** CLI tests that resolve real `contract.Paths` read the developer's `runtime.json` and fail on machines that ran `wifisentinel run` (#5). Point every path env var at `t.TempDir()`.
- **Empty values stay empty:** helpers that quote or escape (`SafeSSID`) must return `""` for `""`; otherwise JSON shows `"\"\""` and humans see `""`.
- **Weak coding agents (opencode free models):** they report "done" when it is not (README missing, `.gitignore` overwritten with one line, `.desktop` workaround the user rejected) and ran `git filter-branch` + `push --force` + `reset --hard` without asking. Give one narrow task per brief, forbid git writes, review the diff and rerun the tests yourself before commit.
