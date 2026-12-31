# CHANGELOG - WiFi Sentinel

> **Recording Rules:**  
> 1. **Written for Readers:** Answers *"what changed and how does it affect me?"* Not a raw git log dump-group related commits into concise bullets.  
> 2. **Reverse Chronological:** Always prepend the latest entry at the **top**.  
> 3. **Heading Format:** `## YYYY-MM-DD | v0.1.1 | summary title`.  
> 4. **Bullet Format:** `- **short label :** description`.  
> 5. **Call Out Key Impacts:** `Removed`, `Renamed`, `Security`, `Breaking Change`.  
> 6. **Difference from `TODO.DONE.md`:** engineering log (task + verification); CHANGELOG summarizes only user-facing outcomes.

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions - latest version and other templates live there. -->

---

## Unreleased

- (nothing yet)

## 2026-12-31 | v0.12.4 | updating works on Windows

- **Update installed while another was still unconfirmed:** the foreground supervisor could mark the newer, never started version as healthy (no rollback possible) or blacklist it. It now only judges the version it actually started.
- **Windows, state files:** saving also retries when another program holds the file open, not only on "access denied".
- **macOS:** an error or warning line from `networksetup` could be taken for a network name.
- **`stop` right after `run`:** it could answer "not running" while the program was still starting, which then kept running. The program now marks itself as running before it asks the system about the adapter.
- **`doctor` without a Wi-Fi adapter:** it no longer reports the radio as on and the details as readable; it says in your language that no wireless device was found.
- **Windows, update:** installing a new version could fail with "version command failed" because the virus scanner holds back the first run of a new file longer than the 10 seconds allowed. The limit is now 90 seconds. Copies up to 0.12.3 on such a computer must be updated by hand once.
- **Update waiting period:** the 72 hours are now measured with GitHub's clock. A wrong computer clock could make the wait last for months, or end it early.

## 2026-12-30 | v0.12.3 | safer update confirmation

- **Update:** confirming an update now waits for a running `update --apply`, confirms only its own version and leaves unfinished downloads to the next start.
- **Windows, update:** saving the update state could fail while another process was reading the file; it now retries.

## 2026-12-30 | v0.12.2 | exact network for `priority system`, launcher and update fixes

- **Linux, `priority system`:** changes every saved profile of exactly that network, by UUID; before, it could change another connection with the same name or a network differing only in letter case. An unsaved network is now reported.
- **Linux launcher:** the `.desktop` file in the release archive could not be opened.
- **Example config:** the header says it is not read by the program.
- **Update:** confirming one update could delete the download of an `update --apply` running at the same moment, which then failed; the cleanup now waits for the next start.
- **Windows, `stop`:** could fail with "Access denied" while the running program was reading the request file; it now retries.

## 2026-12-28 | v0.12.1 | Turkish Windows console words, Go 1.27.5

- **Security maintenance:** built with Go 1.27.5.
- **Windows, Turkish console (experimental):** `netsh` words written in code page 857 are recognised.
- **NerveDispatch:** `plugin.yaml` names the settings command (`settings_cmd`).

## 2026-12-28 | v0.12.0 | network order and auto-connect on Windows (experimental)

- **Windows (experimental):** `priority system <ssid> <n>` moves a saved network to place n in Windows' order (1 = first), and `priority autoconnect <ssid> on|off` works too. Not yet run on a real Windows machine.
- **Windows:** `priority list` and failover now follow Windows' network order (before signal strength) and skip networks set to connect manually unless they are in your `priority`.

## 2026-12-28 | v0.11.0 | change auto-connect of a saved network

- **New command:** `priority autoconnect <ssid> on|off` changes the computer's auto-connect setting of a saved network (Linux). It runs only when you type it.
- **Fixed:** `priority list` reads saved networks correctly when two of them have the same connection name (Linux).
- **Fixed:** `stop` no longer times out when an automatic update hands over to the new version at the same moment.

## 2026-12-27 | v0.10.1 | settings keep environment values out of the file

### Fixed

- `settings set` and `settings preset` no longer write `WIFISENTINEL_*` environment values into the config file.

## 2026-12-27 | v0.10.0 | power saving only on request

### Changed

- **Breaking Change:** Wi-Fi power saving is no longer turned off on its own. Set `disable_power_save: true` (`WIFISENTINEL_DISABLE_POWER_SAVE`) to keep the old behaviour. Values already written to the computer by earlier versions are not changed back.

## 2026-12-27 | v0.9.0 | network order inside WiFi Sentinel

### Changed

- **Breaking Change:** `priority set <ssid> <position>` now sets WiFi Sentinel's own network order (1 = first choice) and leaves the computer's settings alone. The old behaviour is `priority system <ssid> <value>`.
- `priority remove <ssid>` takes a network out of that order.
- `priority list` shows the order failover uses, what the computer's priority is and which networks are never used; `--json` adds `position`, `usable` and `saved`.
- A blocked login page is no longer left for a backup network while the portal helper reports a login in progress (at most 8 checks).

## 2026-12-27 | v0.8.2 | macOS and Windows adapter fixes

- macOS 14.4+/15: a connected Wi-Fi link is no longer taken for a disconnected one when `networksetup` says "not associated" (not verified on a real Mac).
- macOS: `priority set` no longer removes the saved network and then fails to add it back; it now says it is not supported.
- macOS: the disconnect-and-reconnect recovery step turns the radio on again before connecting.
- Windows: restoring the radio now names the interface in `netsh wlan set autoconfig`.
- `help` lists `open export`; the Turkish README no longer says the program is English only.

## 2026-12-27 | v0.8.1 | recovery after sleep, fewer profile writes on Linux

- **Fix (sleep) :** time asleep now counts toward network cooldowns, slow retries and the hourly action limit, so after waking recovery is no longer held back by the previous session.
- **Fix (stop) :** a stop request that arrives during a radio off/on cycle is reported as an interrupted action, not as a completed one.
- **Fix (Linux power save) :** when power save is already off, starting WiFi Sentinel no longer rewrites the saved network profile; the useless `nmcli device reapply` call is gone.

## 2026-12-27 | v0.8.0 | stop command, clearer status, earlier auto-update after the wait, data for graphical panels

- **New (integrations) :** `settings keys --json` lists every setting with its type, default and allowed range or values (and marks the one that runs a command); `logs --json` returns the last log lines as a JSON array with network names and addresses always masked.
- **New (update) :** `wifisentinel update` says from when a waiting release will be installed by itself.
- **Fix (auto-update) :** a release that is still in its 3-day wait is checked again as soon as the wait ends, not up to a day later, so a computer that is switched on for a few hours at a time also installs it. Time asleep now counts, and the program says once from when the new version will be installed.
- **New (stop) :** `wifisentinel stop` asks the running instance to shut down cleanly and waits until it is gone (up to 15 s, no hard kill). Exit code `0` stopped, `6` nothing was running, `1` it did not stop.
- **Fix (status) :** when WiFi Sentinel is not running, `status` no longer shows the last saved state (for example `healthy`) as if it were current; the state line now says the program is not running and names the last seen state. `status --json` is unchanged.

## 2026-12-24 | v0.7.1 | safer lock handoff during updates and replacements

- **Fix (lockfile, update) :** added bounded lock acquisition retries for supervised update handoffs (`5s`), `run --replace` step 3 (`waitForMetaOrAcquire` retries acquiring the lock on every poll), and `update-apply.lock` (`3s`), preventing transient exclusive handles (such as Windows antivirus/indexer sharing violations right after lock release) from causing false exit code `4` or `ErrUnverifiedInstance`. Plain `wifisentinel run` still fails immediately with exit code `4` if another instance is running.

## 2026-12-24 | v0.7.0 | automatic updates with 3-day wait, built-in self-test, hardened release workflows

- **New (auto-update, enabled by default) :** automatic updates (`auto_update_enabled: true`) are now enabled by default on official GitHub Release builds (`OfficialRelease=true`; local builds, `go install`, and package-managed installs stay check-only). WiFi Sentinel waits **3 days (72 hours)** after first seeing a new stable release, pins `checksums.txt` SHA-256 across the wait, downloads and verifies archive SHA-256, exact `version`, and `self-test` in the background without pausing Wi-Fi monitoring, then swaps while `Healthy` and hands off in the same terminal under a depth-1 foreground supervisor with 90-second automatic rollback, versioned `.old-<ver>` backups, `machine.json` restore, and disk WARN logging. To disable automatic updates at any time, run `wifisentinel settings set auto_update_enabled false` (or set `WIFISENTINEL_AUTO_UPDATE_ENABLED=false`). **Residual risk:** v0.7.0 does not use a separate offline signing key; a compromised GitHub account, token, or release workflow could publish a release that rolls out automatically if not noticed and deleted within 72 hours (details and manual recovery in `docs/features/update.md`).
- **New (self-test & manual apply) :** added built-in offline read-only `wifisentinel self-test [--json]` (6 checks in an isolated temp directory) and `wifisentinel update --apply [--json]` to verify and install the latest stable release immediately without waiting 72 hours.
- **Security (CI/release) :** pinned all GitHub Actions in `.github/workflows/ci.yml` and `.github/workflows/release.yml` to full 40-character commit SHAs and added weekly `.github/dependabot.yml` checks for `github-actions`.

## 2026-12-24 | v0.6.0 | Turkish and English interface, clearer config errors

- **Changed (visible) :** if your system language is Turkish, WiFi Sentinel's CLI and live terminal output now start in Turkish automatically (`language: auto`, default). To keep the previous English output, set `language: en` (`wifisentinel settings set language en`) or `WIFISENTINEL_LANGUAGE=en`. Scripts that parse output should use `--json` (or on-disk log files); commands, flags, config keys, `wifisentinel version`, `--json` contracts, and on-disk logs remain 100% English.
- **New (i18n) :** added `language` setting (`auto`, `en`, `tr`) and `WIFISENTINEL_LANGUAGE` environment override (`env > config.yaml > OS locale > en`) with 3-OS `CGO_ENABLED=0` detection (GNU gettext `LANGUAGE` > `LC_ALL`/`LC_MESSAGES`/`LANG` on Linux/Unix, `AppleLanguages`/`AppleLocale` fallback on macOS, `GetUserDefaultUILanguage` on Windows). Localized `--help`, `doctor`, `settings`, `status`, `current`, `paths`, `update`, live terminal status/events, and `logs export` preview/prompt.
- **Fix (config errors) :** invalid settings, environment variables, and YAML type or unknown-field mistakes in `config.yaml` are now reported cleanly in the active language without leaking internal Go/YAML struct or type details.

## 2026-12-24 | v0.5.0 | stronger backup network choice, safer Windows language handling, clearer setting name

- **Fix (Windows) :** Windows `netsh` parsing now fails safe on unrecognized system locales (avoiding false disconnects or radio-off detections when a non-empty SSID is present, while still treating recognized `State`/`Durum` labels with unlisted values as disconnected) and runs in cross-platform unit tests alongside expanded Windows/macOS parser tests.
- **New (failover) :** when backup candidates tie on `priority`, OS `autoconnect-priority`, and auto-connect status, WiFi Sentinel now prefers the candidate with the strongest known signal strength (RSSI) before falling back to alphabetical name order.
- **Renamed (compatible) :** `max_retries` is now `max_recovery_attempts` (`WIFISENTINEL_MAX_RECOVERY_ATTEMPTS`). The old name `max_retries` (`WIFISENTINEL_MAX_RETRIES`) continues to work as an alias in YAML, environment variables, and `settings set`; when both are provided, `max_recovery_attempts` wins. `settings keys` and `settings show` display the canonical name, and `settings set max_retries <n>` writes `max_recovery_attempts: <n>`.

## 2026-12-24 | v0.4.0 | IPv6-only support, DNS/VPN guard, no-IP failover, Windows/macOS fixes

- **Fix (Windows) :** `config.PermissionWarning` no longer prints a false `mode 0666; run: chmod 600` warning on Windows (NTFS does not use POSIX permission bits).
- **Fix (Windows) :** `netsh wlan show interfaces` now joins multi-line `Radio status` / `Radyo durumu` values so a software-disabled radio is detected instead of ignored; `Status` honors an explicit `device` setting on multi-adapter systems; `ListSavedProfiles` filters for profile keys and ignores `<Yok>` / non-profile headers; `RenewDHCP` no longer passes an empty argument when `device` is unset.
- **Fix (Windows) :** default gateway parsing from `route print -4` now selects the lowest-metric active default route and skips `On-link` (and localized) routes and persistent-only entries; `netsh` DNS parsing ignores interface header lines so names containing `DHCP` or IP-like tokens cannot corrupt the result.
- **Fix (macOS) :** `system_profiler SPAirPortDataType` parsing now stops before `Other Local Wi-Fi Networks:` so neighboring access points do not overwrite the current network's BSSID and signal strength, and ignores `<redacted>` BSSIDs; `route -n get default` skips non-IP gateways such as `link#...`.
- **Fix (Windows diagnostics) :** `probe.ErrorCode` also maps `WSAECONNABORTED` (10053) to `reset` and `WSAETIMEDOUT` (10060) to `timeout`.
- **New (L3) :** IPv6-only Wi-Fi networks are now supported. L3 checks treat either a usable IPv4 address or a global unicast IPv6 address (excluding loopback and link-local `fe80::/10`) as healthy, so working IPv6-only networks are no longer misclassified as `no_ip` and reconnected. `ipv6` is included in status/probe JSON when present while keeping `ipv4` unchanged.
- **New (failover) :** failover now also triggers when a connected network fails to obtain an IP address. On normal networks it switches to a backup after `offline_limit` DHCP renewals and `max_retries` reconnect attempts; on portal-marked networks it switches after a DHCP renewal fails to produce an address when `portal_failover_enabled` is enabled, keeping portal safety invariants intact when disabled.
- **Fix (update) :** `update` / `version --check` no longer follows 3xx captive-portal redirects, excludes pre-release tags from update notifications as intended, and avoids mutating global URL state when `WIFISENTINEL_UPDATE_URL` is set.
- **Fix (config) :** updating a list setting in a config file that uses block-style YAML lists no longer leaves orphaned list items behind.
- **Fix (open) :** `open` rejects empty paths and paths with control characters, and neutralizes flag-like target names before invoking the OS file manager.
- **Changed (important) :** when DNS resolution fails but direct IP reachability (`1.1.1.1:443`, `8.8.8.8:443`, `[2606:4700:4700::1111]:443`, `[2001:4860:4860::8888]:443`) succeeds, WiFi Sentinel now treats it as a DNS/VPN problem (`dns_only`), logs a warning, and skips Wi-Fi recovery and failover instead of cutting a working Wi-Fi connection. When direct IP reachability also fails, full recovery runs as before.

## 2026-12-23 | v0.3.4 | readable terminal, logs that name the cause, safer commands

- **New (logs) :** the detailed log (`logs --detail`) now shows why the internet was gone. For every address tried it shows how long name lookup, connection, encryption and first answer took, and which of them failed. After a failed check, extra tests run in parallel for at most 2.5 seconds and one line names the probable cause, for example `cause=network_dns`: the DNS server of the network does not answer although the internet works. It says `unknown` when the tests do not decide. The commands that were run, the decisions with their counters and the place in the source code are there too, and all lines of one outage carry the same `incident` id. The main log, the terminal and the recovery steps do not change.
- **Note :** the extra tests run only while the internet check fails. They open connections to the gateway, its DNS server, `1.1.1.1` and `8.8.8.8`; no data is sent and nothing is changed. The detailed log needs about twice the space (roughly 2 MB instead of 1 MB per day); the size limits are the same.
- **Changed (privacy) :** `logs export` also masks server names, web addresses, shortened IPv6 addresses and interface names made from a MAC address. In `standard` one server keeps one pseudonym (`host_1a2b`).
- **New :** the terminal shows short, readable lines instead of a copy of the log file, for example `20:37:25  INFO   Network in use: Home`. The last line is live: state, network, signal and time of the last check. Colors are off with `NO_COLOR` or when the output is not a terminal. The log files, `logs` and `logs export` do not change. If you read the terminal output with a script, use the log files or `log_json: true` instead.
- **Fix (Linux, important) :** network names with letters such as ç, ş, ğ or İ were read wrong when `iw` is installed, so reconnect and backup selection did not find the saved network.
- **Changed (important) :** with `ssid` set, a network you join yourself is now kept. One failed check was enough to pull you back, also from login-page networks. Now WiFi Sentinel returns to `ssid` only after `offline_limit` failed checks in a row and only when `ssid` is in range; it never leaves a login-page network for it. The automatic return (`failback`) applies only to backups that failover chose.
- **Fix :** a check page that broke off on a bad connection was taken for a login page, so recovery waited for a login. It now counts as a failed check.
- **Fix :** a Wi-Fi device that appears after the start (USB adapter, slow driver) is now used. Before, every recovery step failed until a restart.
- **Fix :** `run` and `once` ignored the `device` setting. Check the value if you set it: a wrong name now has an effect, and `wifisentinel doctor` reports it.
- **Fix :** `doctor` called a config file valid although it could not be read. It now shows the problem.
- **Removed :** the systemd user unit and the start-at-login instructions. WiFi Sentinel is started by hand.
- **Fix :** when a scan finds no network at all, failover no longer tries saved networks that are out of range.
- **Fix (important) :** asking for help no longer runs the command. `run --help` started the protection and `reconnect --help` cut the Wi-Fi; every command now answers `--help`, `-h` and `help`.
- **Fix :** `wifisentinel settings` without arguments crashed. It shows your settings.
- **Fix (important) :** `settings preset` on a config file with a mistake in it replaced the whole file with defaults, so `ssid`, `priority` and the rest were lost. It now shows the mistake and leaves the file alone.
- **Changed :** unknown options and extra arguments are refused with exit code `2` instead of being ignored. This matters most for `logs export`: `--levl strict` or `--level` without a value silently made a `standard` bundle. Check your scripts for options that never existed.
- **Fix :** `update --json` has an `error` field and exit code `1` when the check failed; before, it looked like "no update". `priority list --json` prints `[]` instead of `null`. `logs --tail` refuses values that are not a number above 0.

## 2026-12-17 | v0.3.3 | stays out of your way, logs that explain more

- **Fix (important) :** WiFi Sentinel no longer gets in your way when you change networks or wake the computer. It waits 10 seconds after the link is lost before it reconnects; before, it could cancel your own switch and pull you back.
- **Fix :** on a login-page network one failed check was enough for a DHCP renewal. It now needs `offline_limit` failures in a row, like every other network.
- **Fix :** a network that works again loses its cooldown at once. Before, a link lost shortly after a recovery stayed down for up to `cooldown_sec` (5 minutes).
- **Fix :** "portal login still required" is logged only when a login page was really seen.
- **New (logs) :** the log now shows network changes, when the computer was asleep, how long the internet was gone (`offline_for`), and at start whether the previous run ended without stopping cleanly. The hourly line counts failed checks and outages and shows the weakest signal.
- **New (logs) :** the detailed log shows the network, signal strength and check time of every check.
- **Fix :** `rssi_warn_dbm` had no effect. A weak signal is now reported in the log, and again when it is good.
- **Fix :** closing the terminal window stops WiFi Sentinel cleanly.
- **Fix (status) :** `consecutive_healthy` starts again at 0 after a failure. `last_recovery` shows the latest recovery step of any kind, and the new `last_recovery_at` shows when it ran.

## 2026-12-13 | v0.3.2 | real DHCP renewal on Linux, networks without an IP address

- **Fix (Linux, important) :** the first recovery step (`renew_dhcp`) did nothing: it reported success but never asked for a new address. It now renews for real, without dropping the Wi-Fi link.
- **Fix (Linux) :** while NetworkManager was still connecting, WiFi Sentinel could think it was already connected, show the profile name as the network name and restart the attempt.
- **Fix (Linux) :** network names with `:` are read correctly, and the gateway shown is the one of the Wi-Fi device, not of another connection.
- **Fix (#12) :** a login-page network that gives no IP address is no longer disconnected or radio-cycled. WiFi Sentinel asks for an address once per `cooldown_sec` until it gets one.
- **Fix :** when a backup network gives no IP address, WiFi Sentinel goes back to the network it came from; with the default config it kept retrying the backup.
- **Changed (#12) :** internet checks ignore `HTTP_PROXY` / `HTTPS_PROXY` and test the Wi-Fi connection directly. If your network reaches the internet only through a proxy, set `probes` to an address you can open without it.
- **Fix (#12) :** IPv6 login-page addresses are shown correctly in the log.
- **Changed (#12) :** Windows: `wifisentinel open` starts Explorer directly instead of through `cmd`. Thanks yusufyasincelik2-sys for all of #12.

## 2026-12-12 | v0.3.1 | phone hotspot stays available as backup

- **Fix :** a phone hotspot listed in `priority` worked as a backup only once: it was then remembered as metered and never used again. A network in `priority` is now always allowed; `metered_ssids` and `exclude_ssids` still block it.

## 2026-12-12 | v0.3.0 | automatic backup network, patient reconnect, daily logs

- **Changed (important) :** `failover_enabled` is on by default. When your network is lost or its internet does not recover, WiFi Sentinel switches to another saved network and returns later. Skipped: metered networks (phone hotspots), `metered_ssids`, `exclude_ssids`, and networks with auto-connect turned off. A config file that already contains `failover_enabled: false` keeps it off; run `wifisentinel settings set failover_enabled true` to turn it on.
- **Changed :** a lost network is retried after 10, 20, 40 ... seconds. The 5-minute cooldown starts only after `max_retries` failed attempts; before, one failure was enough.
- **New (logs) :** two files per day: `wifisentinel-YYYY-MM-DD.log` (short) and `wifisentinel-debug-YYYY-MM-DD.log` (every check). The oldest files are deleted above 50 MiB or 60 files in total (`log_max_total_bytes`, `log_max_files`). `wifisentinel logs --detail` shows the detailed one. The old `wifisentinel.log` files are still read and are removed first.
- **New :** `portal_failover_enabled` (off): failover leaves a network that waits for a portal login only if you turn this on. If you already use `failover_enabled: true` and want the old behaviour, turn it on; the `travel` preset does.
- **Fix :** failover did not start while the lost network was in cooldown.
- **Fix :** with the default config (no `ssid`) WiFi Sentinel now returns to the network it came from. It stays on the backup longer each time the first network fails again.
- **Changed :** the presets `office`, `aggressive` and `minimal` turn failover on; `home` keeps it off.
- **Changed :** the macOS launcher text and the `plugin.yaml` labels are English.

## 2026-12-12 | v0.2.0 | replace a running instance, safer log sharing, better logs

- **Upgrade note :** stop a running v0.1.2 once by hand (Ctrl+C or close its window) before you start v0.2.0. Older versions cannot be replaced automatically; from v0.2.0 on they can.
- **Security (privacy) :** `logs export` bundles could still contain your Wi-Fi name, even with `--level strict`, and always contained your home folder path. Both are masked now, in text and JSON logs. If you shared a bundle made with v0.1.2 or older, treat the network name in it as visible.
- **New (#8) :** `wifisentinel run --replace` stops the running instance gracefully and takes its place; nothing is ever killed. The double-click launchers use it. Plain `run` still refuses a second instance (exit code `4`). Hourly recovery limits now survive a restart. Thanks yusufyasincelik2-sys.
- **New (logs) :** warnings and recovery steps say why they happened (`reason`, `l2`, `l3`, `l7`, `l7_detail`, `rssi_dbm`); finished recovery steps are logged with their duration; unchanged messages are repeated at most every 10 minutes; a "still running" line appears once an hour.
- **Changed :** the repeated `internet reachable` line is `debug` now; set `log_level: debug` to see every check.
- **Fix :** stopping the program during a check no longer logs a false disconnect or starts a recovery step.
- **Fix :** one failed Wi-Fi status reading no longer counts as a lost connection (mostly Windows).
- **Fix :** after recovery gives up, the connection is still checked every `interval_sec`; before, it could wait 15-30 minutes without looking. The first slow retry comes after 15 minutes, not 30.
- **Fix (#11) :** `wifisentinel logs export` writes the bundle; before, it only printed the log. Thanks yusufyasincelik2-sys.
- **Fix (#7) :** Windows 11 24H2+: missing or Turkish `Radio status`, profile names that differ from the network name, and power saving on non-English systems. `status --json` fills `probe_url` and `layers`. No false "recovered" message right after start. Thanks yusufyasincelik2-sys and MERCANX25 (report #3).
- **Fix :** a clean stop writes `running: false` and an empty `last_error`.
- **Tests (#9, #11) :** many new offline tests. Thanks yusufyasincelik2-sys.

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

- **Breaking Change - CLI naming :** Primary commands are `run`, `once`, `probe`, `status`, `paths`, `priority`, `settings`, `logs`, `doctor`, `reconnect`, `version`, `help`, `update`. `settings` uses `show`, `set`, `preset`, `init`, `keys`. `settings set key value` or `key=value`. `logs export`. `logs --export`, `settings --edit`, `settings --preset`, `settings --show`, `--once`, `--probe`, `--current`, `--daemon`, `--help`, `--version` remain hidden aliases. `--redact-level` accepted for `logs export`, `--level` preferred.
- **Safety limits :** New settings `max_actions_per_hour`, `max_radio_cycles_per_hour`, `portal_ssids`, `update_check_enabled`. Portal-marked networks cannot receive disruptive recovery. Hard rate limiting for disruptive actions. Slow retry backoff. Graceful shutdown restores radio after cancelled radio cycles.
- **Contracts :** `status --json` and `paths --json` emit real `schema_version: 1` JSON. Safe-encoded SSIDs; `untrusted_fields`. `paths` shows `config_file`, `log_dir`, `state_dir`, `lock_file`.
- **Config :** `settings init`, presets (`home`, `office`, `travel`, `aggressive`, `minimal`). `portal_helper_status_cmd` accepts argv list; reads JSON `state`. Env `WIFISENTINEL_*`. 
- **Logging :** rotation, redaction (`standard`, `strict`), `SafeSSID`, `logs export` preview + `--yes`. 
- **Cross-platform :** Linux verified; Windows/macOS experimental adaptors. Six cross-compile targets. Launchers (`.cmd`, `.command`, `.desktop`, sh). `.goreleaser.yaml`, `Makefile`, `plugin.yaml`, systemd user unit.
- **Docs :** rewritten README + Turkish README, conventions docs, features, standards, corrected CHANGELOG/TODO, honest verification.
- **Security :** removed tracked build artifacts; no personal paths; `check-leaks`; hooks + CI gitleaks; `plan.md` private; `.env` removed.
- **Removed :** `.env.example`, `wifisentinel.desktop` at root (moved to `launchers/linux/`), tracked `wifisentinel` binary, `.gitignore` Python/Node scaffolding, `cmd/wifisentinel/commands`.
