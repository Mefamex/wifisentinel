# CHANGELOG — WiFi Sentinel

> **Recording Rules:**  
> 1. **Written for Readers:** Answers *"what changed and how does it affect me?"* Not a raw git log dump—group related commits into concise bullets.  
> 2. **Reverse Chronological:** Always prepend the latest entry at the **top**.  
> 3. **Heading Format:** `## YYYY-MM-DD | v0.1.1 | summary title`.  
> 4. **Bullet Format:** `- **short label :** description`.  
> 5. **Call Out Key Impacts:** `Removed`, `Renamed`, `Security`, `Breaking Change`.  
> 6. **Difference from `TODO.DONE.md`:** engineering log (task + verification); CHANGELOG summarizes only user-facing outcomes.

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions — latest version and other templates live there. -->

---

## Unreleased

- **Feature (#8) :** Cooperative `wifisentinel run --replace` (last-run-wins single instance) with verified instance metadata, serialized replacement lock, bounded graceful stop (no hard kill), persisted rolling-hour rate-limiter budgets in `machine.json`, and updated platform launchers (`wifisentinel.cmd`, `wifisentinel.command`, `wifisentinel-launcher.sh`). Plain `wifisentinel run` still rejects duplicate instances with exit code `4`.
- **Fix (#7, #6) :** Populate `details.probe_url`, fallback `details.layers` when L7 probing is skipped, and `link.l2_link`/`link.l3_ip` in JSON diagnostics; prevent false `recovered: internet reachable` log on the first healthy poll after restoring a non-healthy state; handle Windows 11 24H2+ omitted/Turkish `Radio status`, profile-name-to-SSID resolution, and `RegistryKeyword`-based power-save disabling.
- **Fix (#11, #10) :** `wifisentinel logs export` now dispatches to the redacted bundle exporter instead of silently tailing logs.
- **Fix (daemon & state) :** Cap daemon sleep at `interval_sec` during `l7_exhausted` / cooldown waits so passive recovery and `runtime.json` updates stay live (no 15–30 minute blind sleep); fix first-exhaustion `slow_retry` multiplier off-by-one (starts at `1x` instead of `2x`); move steady-state `internet reachable` and repeated wait ticks to `DEBUG` and drop duplicate `detail=` log attributes; write `running: false` and empty `last_error` on clean shutdown.
- **Tests (#9, #11) :** Expanded hermetic unit tests across `internal/state` (`>= 85%`), `internal/logx`, `internal/recover`, `internal/contract`, `internal/cli`, `internal/config`, and `internal/lockfile`.

## 2026-12-11 | v0.1.2 | reconnect with default config + Windows fixes

- **Upgrade note :** if you run with the default config (no `ssid` set), please update: v0.1.1 never reconnected after the link dropped.
- **Fix (#4, important) :** with the default config (no `ssid` set) `run` now reconnects to the last network after the link drops; before, it only logged "no wireless connection". Thanks MERCANX25.
- **Fix :** Windows `netsh` state `disconnected` was read as connected; exact match now (`connected`, `bağlı`, `bağlandı`).
- **Fix :** `settings show` lists every setting (some keys were missing).
- **Fix :** after a disconnect `status --json` shows an empty SSID instead of `"\"\""`; human output prints `(none)`.
- **Fix :** `go install ...@vX.Y.Z` builds report the real version.
- **Docs :** README needs Go 1.27+; clone folder is `wifisentinel`.
- **Fix (#1) :** `probe --json` `duration_ms` is milliseconds (was nanoseconds).
- **Fix (#2) :** Windows: correct build number (24H2+ location check works), `AP BSSID` read, real `Rssi` in dBm.
- **Tests (#5) :** CLI tests no longer read your real wifisentinel state.
- **Update check :** GitHub Releases check once per 24h; only when healthy; never installs; runs inside `run` too (not in `once`); `update`, `version --check`, `update_check_enabled`, `WIFISENTINEL_UPDATE_CHECK_ENABLED`, `WIFISENTINEL_UPDATE_URL` (hidden testing). Failure is silent in daemon; `update` reports why it could not check.

## 2026-12-09 | v0.1.1 | working engine, safe CLI and clean public history

- **Breaking Change — CLI naming :** Primary commands are `run`, `once`, `probe`, `status`, `paths`, `priority`, `settings`, `logs`, `doctor`, `reconnect`, `version`, `help`, `update`. `settings` uses `show`, `set`, `preset`, `init`, `keys`. `settings set key value` or `key=value`. `logs export`. `logs --export`, `settings --edit`, `settings --preset`, `settings --show`, `--once`, `--probe`, `--current`, `--daemon`, `--help`, `--version` remain hidden aliases. `--redact-level` accepted for `logs export`, `--level` preferred.
- **Safety limits :** New settings `max_actions_per_hour`, `max_radio_cycles_per_hour`, `portal_ssids`, `update_check_enabled`. Portal-marked networks cannot receive disruptive recovery. Hard rate limiting for disruptive actions. Slow retry backoff. Graceful shutdown restores radio after cancelled radio cycles.
- **Contracts :** `status --json` and `paths --json` emit real `schema_version: 1` JSON. Safe-encoded SSIDs; `untrusted_fields`. `paths` shows `config_file`, `log_dir`, `state_dir`, `lock_file`.
- **Config :** `settings init`, presets (`home`, `office`, `travel`, `aggressive`, `minimal`). `portal_helper_status_cmd` accepts argv list; reads JSON `state`. Env `WIFISENTINEL_*`. 
- **Logging :** rotation, redaction (`standard`, `strict`), `SafeSSID`, `logs export` preview + `--yes`. 
- **Cross-platform :** Linux verified; Windows/macOS experimental adaptors. Six cross-compile targets. Launchers (`.cmd`, `.command`, `.desktop`, sh). `.goreleaser.yaml`, `Makefile`, `plugin.yaml`, systemd user unit.
- **Docs :** rewritten README + Turkish README, conventions docs, features, standards, corrected CHANGELOG/TODO, honest verification.
- **Security :** removed tracked build artifacts; no personal paths; `check-leaks`; hooks + CI gitleaks; `plan.md` private; `.env` removed.
- **Removed :** `.env.example`, `wifisentinel.desktop` at root (moved to `launchers/linux/`), tracked `wifisentinel` binary, `.gitignore` Python/Node scaffolding, `cmd/wifisentinel/commands`.
