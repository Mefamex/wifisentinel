# NOTES - Engineering Memory and Technical Constraints

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions -->

## 1. Architecture Decisions and Trade-offs

- **Split:** `probe` measures, `state` decides, `recover` applies, `flow` wires. `probe` + `state` never modify the network. `recover` executes `state.Action`; it never decides.
- **Single-instance lock** before any network-changing action; atomic `runtime.json` (contract) + `machine.json` (machine persistence); `/tmp` not used for lock; `$XDG_RUNTIME_DIR` first on Linux.
- **Cancellation** uses `context.Context`; interruptible `sleep`; `signal.NotifyContext`; on shutdown flush state, release lock, close logs. `CycleRadio` cancellation attempts `EnsureRadioOn`.
- **Config:** `env > YAML > defaults`; YAML parsed, never sourced; strict known keys; validated ranges; atomic `0600`; `WIFISENTINEL_CONFIG`; `Render` template; embedded `config.example.yaml`. 
- **Logging:** `slog`; RFC3339; `version`,`os`,`arch`; two files per day (`log_level` + debug), pruned by total size and count; `Secret`; `SafeSSID`; `logs export` per-export salt; `standard`/`strict`; no raw SSID injection; `untrusted_fields`. Live logs use `SafeSSID`; pseudonymization only for export. The terminal has its own handler (`internal/logx/console.go`) and is not a copy of the file; a new log message is shown as it is, so write it as a sentence and add a case in `eventText` only when its values belong in the sentence.
- **Diagnostic records:** `slog` level `LevelDetail` (one below debug, printed as `DEBUG`) goes to the detailed file only. `diag` measures after a failed check and `flow/detail.go` writes; nothing reads the result back, so logging cannot change a decision. The incident id is added by a handler around the logger and dropped again for the main file, so existing log calls need no change. External commands report through the context (`wifi.WithCommandLog`), so the `Adapter` interface stays the same.
- **DNS/VPN failure guard:** when `probe.Run` sees a DNS failure (`checkDNS` fails, or every `ProbeURLs` attempt fails at `StageDNS`), it runs a bounded, proxy-free raw TCP check to `1.1.1.1:443` and `8.8.8.8:443` (`directIPTimeout = 2s`). If either answers, `L7Result.Kind` is `KindDNSOnly`; `state.Machine` stays in `L7Degraded`, logs a warning, and emits no Wi-Fi recovery or failover actions (`docs/ASKED/dns-failure.md`). If direct IP also fails, `KindDNSDead` / `KindDead` runs the normal recovery ladder. Kept strictly in `probe` -> `state`; `diag` remains diagnostic-only. Note: `directIPTargets` is currently IPv4-only (`1.1.1.1:443`, `8.8.8.8:443`), so IPv6-only networks conservatively fall back to `KindDNSDead`.
- **Portal safety:** `portal_grace`; `portal_blocked`; per-network `cooldown`; `portalNetworks` 24h + `portal_ssids`; at most one `renew_dhcp` per cooldown on portal-marked, repeated while there is no IP address (or failover to a backup after a failed renewal when `portal_failover_enabled` is on); `portal_helper_status_cmd` argv JSON `state`; no shell. Original reason: portal networks + sibling login helpers would otherwise loop re-login → account lock.
- **Update check (J1):** CLI `update` / `version --check` (24h disk cache) and the daemon via `flow.Options.UpdateCheck`: once per 24h, only while `Healthy`, only if `update_check_enabled`, never in `once`, never installs. Offline errors are Debug-level only, so a missing network never spams the log. `lastUpdateCheck` is in-memory (resets on restart).
- **Version string:** `buildinfo.Version` defaults to `0.3.4`; `init()` reads `debug.ReadBuildInfo()` so `go install ...@vX.Y.Z` reports the real version. `(devel)`, pseudo-versions, `+dirty` and non `x.y.z` values are ignored; `-ldflags -X` from `make`/goreleaser still wins.
- **Rate limits:** `max_actions_per_hour`, `max_radio_cycles_per_hour`, exponential backoff, `slow_retry` cap. 
- **Recovery legality:** no `modprobe -r`, no `reboot`, no auto BSSID roaming, no auto `rfkill unblock`, no password login, no random MAC toggles, no auto metered. `rssi_warn_dbm` warning only.
- **Failover:** on by default; candidate filtering (`metered`, `exclude_ssids`, auto-connect off, cooldown, visible), `priority`. The state machine remembers the network it left (`failover_from` in `machine.json`) and returns with growing hold times. Login pages are left only with `portal_failover_enabled`. Details: `docs/features/failover.md`.
- **Replace Run (implemented; PR #8):** `wifisentinel run --replace` implements cooperative last-run-wins replacement (`internal/lockfile/replace.go`, `internal/flow/daemon.go`, `internal/cli/run.go`). Serialized via `.replace` lock, targets only a verified matching `instance_id` (`.meta`) via `.stop` request, waits with bounded timeout (fail-closed, zero hard-kills), and runs `saveRuntime` (`running: false`, `last_error: ""`) before `defer lock.Close`. Rolling-hour `RateLimiter` timestamps (`rate_actions`, `rate_radio_cycles`) persist in `machine.json` so `max_actions_per_hour` and `max_radio_cycles_per_hour` survive replacement and restarts. Shipped launchers (`.cmd`, `.command`, Linux `.sh`) invoke `run --replace`; plain `wifisentinel run` retains `ErrAlreadyRunning` (exit 4) and no-args remains read-only. Same resolved per-user `LockFile`; new invocation config/env applies (not restart-in-place). `dist/` is generated + gitignored (`make dist` does not clean stale artifacts; clean before cutting a new release).

## 2. Discarded Approaches (Dead Ends)

- **Service or start at login: never** (Mefamex, 2026-12-23). No unit file, no install command, no instructions. See [`docs/ASKED/no-autostart.md`](./ASKED/no-autostart.md).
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
- Windows: Win11 24H2+ location permission hides SSID/BSSID. `errorSharingViolation=32`. `netsh` output localization; English+Turkish keys; `ipconfig /renew` + `route print`; elevated actions return `ErrNeedsAdmin`/logged; `CycleRadio` needs elevated prompt; `EnsureRadioOn` uses real interface. Partly checked on a real device:
  - **Revision 2026-12-09:** first real-device report (issue #3, Windows 11 build 26300, English UI, Turkish locale, Intel AX201, not elevated): read-only commands, `once`, `reconnect`, single instance and stale lock all OK. Found: default config never reconnects (#4), `duration_ms` in ns (#1), build/BSSID/RSSI parsing (#2), `DisablePowerSave` never matches. **Revision 2026-12-10:** #1, #2, #4 merged. **Revision 2026-12-12:** PR #7 addressed the remaining items (`RegistryKeyword` `DisablePowerSave`, profile-name-to-SSID lookup, `link.l2_link`/`l3_ip`, omitted/Turkish `Radio status`, first-poll `recovered` guard) and issue #3 was closed; Windows remains marked experimental until re-verified on a real device in the next release.
- macOS: macOS 14+ `<redacted>`/empty SSID; `networksetup -getairportnetwork`; location permission requires signed app bundle; reduced L3/L7-only mode; don't `disconnect` by `airportpower off`; don't run `system_profiler` per poll; `ipconfig` may need admin. **Not verified on a real device.**
- Captive portal probes: 4 URLs; `generate_204`→204; `success.txt`→200 "success"; `connecttest.txt`→200 "Microsoft Connect Test"; unknown→2xx; other 200=portal; 3xx portal; `Location` host only 64; DNS all hosts; per URL 3s. Always direct: `transport.Proxy = nil` (PR #12), because a local proxy or VPN client must not decide whether the Wi-Fi works. Proxy-only networks need their own `probes`. 
- `SafeSSID` max 32 bytes; control + invalid UTF-8 escape; quoted; bound. 
- `status` `state` lowercase; `schema_version` integer 1; SSID safe. 
- `Failover` default `failover_enabled=true` since 2026-12-12 (was `false`), `portal_failover_enabled=false`; `failback` inert when failover off. 
- Remote actions (push, tag, release) only with explicit approval from Mefamex. History was squashed and `v0.1.0` removed on 2026-12-09 (`docs/ASK.md` S1).

## 4. Platform Quirks and Gotchas

- **Linux DHCP renewal:** `nmcli device reapply` without a change does nothing. `nmcli device modify <dev> ipv4.dhcp-timeout <N>` restarts DHCP when `N` differs from the last value; the link stays up and the saved profile is not changed (NetworkManager 1.58, live). While the device state is 40-90 NetworkManager is already connecting: leave it alone.
- **nmcli `-t` / `-g` output is escaped** (`a\:b`): read single values with `terseValue`.
- **`iw` escapes names:** every byte outside printable ASCII is printed as `\xNN`, also a backslash and a space at either end. Decode with `unescapeIW`. `nmcli` prints UTF-8 even with `LC_ALL=C`.
- **Two DNS servers:** with a VPN such as Tailscale the system resolver is not the server of the network. `wifi.DNSReader` reads the one from DHCP: `nmcli` `DHCP4` option `domain_name_servers` (verified live), `netsh interface ipv4 show dnsservers` and `ipconfig getpacket` (parsers tested with sample text). `parseNetshDNS` skips header lines without `:` (only bare IP continuation lines are accepted without `:`) so an interface name containing `DHCP` or an IP-like token cannot corrupt the result. It is asked directly over UDP, not through the Go resolver.
- **Windows `route print -4`:** Active Routes rows always have 5 columns (`0.0.0.0 0.0.0.0 <gw> <iface> <metric>`), whereas Persistent Routes rows have 4 columns (`<gw> <Default|metric>`). Multiple default routes can exist (Wi-Fi + Ethernet/VPN), and VPN routes can have `On-link` (or localized `Bağlantıda`) as gateway; `parseWindowsDefaultGateway` picks the lowest-metric 5-column active route with a valid IP gateway.
- **macOS `system_profiler SPAirPortDataType` and `route -n get default`:** `SPAirPortDataType` prints `Other Local Wi-Fi Networks:` after `Current Network Information:` with each neighbor's `BSSID:` and `Signal / Noise:`; `parseDarwinAirport` stops at `Other Local Wi-Fi Networks:` and ignores `<redacted>` BSSIDs. `route -n get default` can print `link#N` on tunnel interfaces; `parseDarwinDefaultGateway` validates the address with `netip.ParseAddr`.
- **Socket errors on Windows** have their own numbers (10051, 10053, 10054, 10060, 10061, 10065) that `syscall.ECONNREFUSED` etc. do not match; `probe.ErrorCode` knows both.
- **Scan result:** an empty list means nothing in range, `nil` means unknown. Do not return a nil slice for an empty scan.
- Linux `.desktop` `Terminal=true`; `%k`; `wifisentinel-launcher.sh`. Windows `.cmd` CRLF + `chcp 65001`. macOS `.command` + `Press Enter to close`.
- Unsigned binaries: Windows SmartScreen `More info -> Run anyway`; macOS Gatekeeper right-click `Open` or `xattr -d com.apple.quarantine`. 
- Randomized MAC on portal networks can drop session; disable per-network randomized MAC; `keepalive_sec` default 0. 
- Metered / phone hotspot: set `metered_ssids`, `exclude_ssids`. 
- **`check-leaks.sh` in a git worktree fails:** there `.git` is a file with a local path in it. Run `make verify` in the main folder or a clone.
- **netsh state text:** `strings.Contains(state, "connected")` also matches `disconnected`; use exact match (`isConnectedState`). netsh labels change by build (`BSSID` -> `AP BSSID`; `Radio status` missing on 24H2+) and by language; values are localized too (`Durum: Bağlı`). On builds that print `Radio status` / `Radyo durumu`, `Software On/Off` appears on a continuation line without `:`, so `parseNetshInterfaces` joins continuation lines onto `radio`. `netsh wlan show profiles` must filter on profile keys and skip `<None>` / `<Yok>` so localized headers are not mistaken for saved networks.
- **Windows adapter properties:** `-DisplayName 'Power Saving Mode'` is driver-localized and vendor-specific; fixed in PR #7 to match `RegistryKeyword` (`*PowerSavingMode`, `PowerSavingMode`, `MIMOPowerSaveMode`, `*MIMOPowerSaveMode`) and return `ErrNotSupported` cleanly when absent.
- **Windows file mode:** `os.Chmod(0600)` does not give POSIX `0600` on NTFS; tests must skip the permission bit check on Windows.
- **macOS tests:** a daemon goroutine still writing into `t.TempDir()` makes cleanup fail with "directory not empty"; cancel and wait for the goroutine (`done` channel) before the test returns.
- **GitHub Actions YAML:** a plain scalar containing `: ` (`echo "...; fallback: make"`) is parsed as a mapping and the whole workflow fails to load; use a block scalar (`run: |`). Local check: `python3 -c 'import yaml,sys; yaml.safe_load(open(sys.argv[1]))' file`.
- **GoReleaser config:** v2 rejects unknown top-level keys; a YAML anchor holder like `common_env:` breaks `goreleaser release`. Keep `.goreleaser.yaml` to known keys only. With that removed, the tag-triggered `release.yml` published v0.1.2 on its first real run (2026-12-11).
- **Fork PR CI:** first-time contributor runs stay `action_required` until approved (`gh api -X POST repos/Mefamex/wifisentinel/actions/runs/<id>/approve`).
- **CLI arguments:** a new command or option must be added to `argSpecs` (`internal/cli/args.go`), otherwise it is refused. Never act before the arguments are checked: `reconnect --help` once cut the Wi-Fi.
- **CLI output streams:** `App.printf` writes human output to **stderr** (`ErrOut`); JSON goes to stdout. Tests for human text must read `ErrOut`.

## 5. Lessons Learned and Heuristics

- **No verification theater.** Run `go vet`, `go test -race`, `make verify`, `make dist`, real binary `--help`, `paths`, `status`, `settings`, `doctor`. Record real outputs. 
- **No stubs in advertised commands.** 
- **No remote push/tag/release delete/force without approval.** Local history cleanup only. 
- **Atomic commits.** 
- **"Gizli dosyayı amend ile çıkardıysan etiketleri de kontrol et"** - check `git tag --contains`. 
- **"-trimpath olmadan binary kişisel yol sızdırır"** - verify `strings`. 
- **Self-update rule (future):** verify SHA-256 from checksums.txt (same release, HTTPS); never run unverified download. 
- **Feature docs in same commit.**
- **Default config must work (2026-12-09):** `ssid` is empty by default, so any recovery path that uses `cfg.SSID` / `cfg.Target(current)` after the link is gone has no target. Always fall back to the last connected SSID (#4). Test the default config, not only a configured one.
- **Tests must be hermetic:** CLI tests that resolve real `contract.Paths` read the developer's `runtime.json` and fail on machines that ran `wifisentinel run` (#5). Point every path env var at `t.TempDir()`.
- **Empty values stay empty:** helpers that quote or escape (`SafeSSID`) must return `""` for `""`; otherwise JSON shows `"\"\""` and humans see `""`.
- **Test failover without touching the real network (2026-12-12):** put fake `nmcli`, `iw` and `rfkill` scripts first in `PATH`, use isolated `XDG_*` folders, a local HTTP server as the probe, and the name of a real interface (its IPv4 is read from the system). This found a return rule that unit tests missed.
- **A captive portal can be silent (live, 2026-12-12):** after a logout the network accepted TCP but never answered HTTP, so there was no redirect. The probe sees `dead`, not `portal`, and the normal recovery ladder runs; failover is what brings the internet back.
- **"Never disrupt" must not become "never act" (2026-12-13, PR #12 review):** the first version waited forever on a portal network without an address, and on a useless backup when the main network was a portal. Simulate two hours of the same bad observation and look at the actions, not only at the first two steps.
- **Testing that a proxy is ignored:** Go never proxies local addresses and reads the proxy variables once per process, so a test with `httptest` + `t.Setenv("HTTP_PROXY")` always passes. Set `Proxy` on the default transport and use a non-local name.
- **`url.Parse` decodes `%` escapes in host names:** filter after parsing (`unicode.IsPrint`), or a portal can put invisible characters into the log.
- **Read real logs after a release (2026-12-16):** 42 hours of normal use showed three behaviour bugs that no test or live test had covered, because the tests never had a user switching networks at the same time. Compare our log with the NetworkManager journal.
- **Exit code 0 is not proof (2026-12-13):** `nmcli device reapply` returned success on every `renew_dhcp` since v0.1.1 but never sent a DHCP request (10 of 10 in the NetworkManager journal). Check the effect of a recovery step, not only its exit code.
- **The signal in `Observation` belongs to the network in use,** not to the network we want to return to.
- **Whole program in a network namespace (2026-12-23):** `unshare -rnm` with a dummy `wlan0`, own `resolv.conf`, a small DNS and HTTP server and fake `nmcli`/`iw` tests a DNS outage end to end without root and without the real network. It found a masking error that unit tests missed.
- **Daemon tests on a fake clock:** `testing/synctest` runs minutes of outage in milliseconds with exact times (`internal/flow/outage_test.go`).
- **Look at terminal output in a real terminal (2026-12-23):** a buffer in a test does not take the terminal path. Run the program under `script -qec "..." file` with fake `nmcli`/`iw`, then replay the carriage returns.
- **Changed defaults hide in old tests (2026-12-23):** two tests encoded "always return to `ssid`". When a decision changes behaviour, change such a test on purpose and say so in `TODO.DONE.md`.
- **Weak coding agents (opencode free models):** they report "done" when it is not (README missing, `.gitignore` overwritten with one line, `.desktop` workaround the user rejected) and ran `git filter-branch` + `push --force` + `reset --hard` without asking. Give one narrow task per brief, forbid git writes, review the diff and rerun the tests yourself before commit.
