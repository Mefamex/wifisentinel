# WiFi Sentinel

**🇬🇧 English** · **🇹🇷 [Türkçe](./README.tr.md)**

|              |                                                                                 |
| ------------ | ------------------------------------------------------------------------------- |
| **Author**   | [Mehmet Akif AKKOÇ (Mefamex)](https://github.com/Mefamex)                        |
| **Website**  | [https://mefamex.com](https://mefamex.com)                                      |
| **License**  | MIT                                                                             |
| **Created**  | 2026-12-08                                                                      |
| **Updated**  | 2026-12-28                                                                      |
| **Stack**    | Go 1.27+; CGO_ENABLED=0 single binary                                           |
| **Platform** | Linux (verified); Windows, macOS (experimental); amd64 + arm64                  |
| **Status**   | Early development (v0.x); see [CHANGELOG](./CHANGELOG.md)                        |
| **Template** | [mfmx-project-conventions](https://github.com/Mefamex/mfmx-project-conventions) |

**WiFi Sentinel** keeps Wi-Fi connected with careful, bounded recovery. Layered checks (L2 link, L3 IP, L7 internet + DNS); captive portal awareness; recovery ladder (lost link: `connect` → `disconnect_connect` → `cycle_radio`; no internet: `renew_dhcp` → `connect` → `cycle_radio`); `failover`/`failback` to other saved networks. No passwords, no portal login, no unbounded loops. You start it yourself; it is never a service and never starts at login.

> **Starting a session (developer or AI agent):** All working documents live under `docs/`. Read [`docs/TODO.md`](./docs/TODO.md), [`docs/ASK.md`](./docs/ASK.md) (if used), and [`docs/NOTES.md`](./docs/NOTES.md) in order. For single-feature work, open only that feature's file from [`docs/features/README.md`](./docs/features/README.md). If present, read private notes (`docs/NOTES.local.md` and feature `.local.md`) by full path. Rules live under [`docs/standards/`](./docs/standards/).

---

## 1. Architecture and Preview

```text
        ┌─────────────┐   L2/L3/L7    ┌──────────────┐   action   ┌──────────┐
        │   probe     │───────────────│    state     │───────────│ recover  │
        │ (measures)  │               │ (decides)    │            │ (applies)│
        └─────────────┘               └──────────────┘            └────┬─────┘
             ▲                              ▲   portal helper           │
             │                              │   (JSON state)            ▼
             │                          cooldowns/portal     ┌─────────────────┐
             └─────────────────────────────────────────────  │ wifi.Adapter    │
                    loop timing (flow)                        │ linux/win/darwin│
                                                              └─────────────────┘

   flow = probe -> state.Observe -> recover.Execute -> runtime.json + logs
   status --json reads runtime;  paths --json prints platform locations.
```

**In the terminal** (`wifisentinel run`):

```text
WiFi Sentinel 0.12.0 - checking every 15 s - Ctrl+C to stop

20:46:07  INFO   Network in use: Home
20:46:07  OK     Internet works  Home, -50 dBm
20:46:13  WARN   Wi-Fi connection lost; giving the system time to reconnect  Home
20:46:23  WARN   Reconnecting  Home, direct connect
20:46:33  OK     Internet is back after 20s  Home, -50 dBm
● Online  Home  -50 dBm  last check 20:46:48
```

The last line is live: it is rewritten on every check. The log files keep the full details.

**Captive portal:** on newly joined or portal networks, disruptive actions pause. While connected, portal-marked networks receive at most one `renew_dhcp` per cooldown; never `connect`, `disconnect_connect`, `reconnect_device`, `cycle_radio`. `portal_helper_status_cmd` (argv, no shell) reports JSON `state`: `login_in_progress`, `portal_login_needed`, `captcha_required`, `login_failed`, `connected`, `disconnected`.

**Safety:** per-network `cooldown`, exponential backoff, `max_recovery_attempts` (alias `max_retries`), `max_actions_per_hour`, `max_radio_cycles_per_hour`, `slow_retry_sec`, `portal_grace_sec`. No `modprobe -r`, `reboot`, auto `rfkill unblock`, auto BSSID roaming, portal passwords, randomized-MAC toggling, metered/excluded failover.

---

## 2. Key Capabilities

- **Layered checks** L2/L3/L7, per-URL expectations; always direct, never through `HTTP_PROXY`; `probe` doesn't change anything.
- **Bounded recovery** DHCP renewal, reconnect, reconnect device, radio cycle; `radio_after`, `max_backoff_sec`, `slow_retry_sec`.
- **Captive portal** `portal_grace_sec`, `portal_ssids`, `portal_helper_status_cmd`.
- **Failover** on by default: switches to another visible saved network after `max_recovery_attempts` failed reconnects or when the internet does not recover. Never to excluded networks; metered or auto-connect-off networks only if listed in `priority` (`metered_ssids` and `exclude_ssids` always win); login pages only with `portal_failover_enabled`.
- **No-IP failover** if a network still has no IP after DHCP renewals and reconnect attempts (or after a failed renewal on a portal network with `portal_failover_enabled`), failover tries another saved network.
- **IPv6-only support** L3 checks accept either an IPv4 or a global unicast IPv6 address.
- **DNS-only skip** when DNS fails but direct IP reachability (`1.1.1.1:443`, `8.8.8.8:443`, `[2606:4700:4700::1111]:443`, `[2001:4860:4860::8888]:443`) succeeds, WiFi Sentinel logs a DNS/VPN warning and skips Wi-Fi recovery and failover.
- **Your choice wins** a network you join yourself is kept, also when `ssid` is set. WiFi Sentinel goes back to `ssid` only after `offline_limit` failed checks in a row and only if `ssid` is in range; never away from a login page.
- **Failback** leaves a backup that failover chose and returns to `ssid`, or to the network failover left; waits longer each time that network fails again; `failback_stable_polls`, `failback_min_sec`.
- **Priority** WiFi Sentinel keeps its own network order (`priority set <ssid> 1` = first choice, `priority remove`); it does not change the computer's network settings. Only `priority system <ssid> <value>` and `priority autoconnect <ssid> on|off` do that (Linux; Windows experimental, where the value is the place in the order, 1 = first).
- **Cross-platform** Linux `nmcli`+`iw`+`rfkill`; Windows `netsh wlan`+`ipconfig`; macOS `networksetup`+`ipconfig`; experimental except Linux.
- **Config** `env > YAML > defaults`; `WIFISENTINEL_*`; `settings show`, `settings set key value`, `settings set key=value`, `settings preset`, `settings init`, `settings keys`; presets `home`,`office`,`travel`,`aggressive`,`minimal`.
- **Terminal** short readable lines and a live status line; no colors with `NO_COLOR` or when the output is not a terminal.
- **Logs** `slog`, RFC3339, `version`,`os`,`arch`, two files per day (short + `--detail`), size and count limits, levels, JSON; `SafeSSID`; `--detail` names the probable cause of an outage; for that, short extra tests contact the gateway, its DNS server, `1.1.1.1` and `8.8.8.8` while a check fails; `logs`, `logs export [--level standard|strict] [--yes] [--out]`; per-export salt.
- **Contracts** `status --json`, `paths --json`, `schema_version`, `untrusted_fields`, `plugin.yaml`.
- **Wi-Fi power saving** is left as it is. `settings set disable_power_save true` turns it off (Linux, Windows as administrator); that is a setting of your computer and stays after the program stops.
- **Automatic updates (opt-out)** enabled by default on official GitHub Release builds (`auto_update_enabled: true`). Waits **72 hours (3 days)** after first seeing a new stable release, pins `checksums.txt` SHA-256 across the wait, verifies archive SHA-256, exact `version`, and built-in offline `wifisentinel self-test`, then swaps and hands off in the same terminal with 90s automatic rollback. Local builds, `go install`, and package-managed paths stay check-only. Disable anytime with `wifisentinel settings set auto_update_enabled false`. **Residual risk:** v0.7.0 does not use a separate offline signing key; a compromised GitHub account, token, or release workflow could publish a release that rolls out automatically if not noticed and deleted within 72 hours (see [`docs/features/update.md`](./docs/features/update.md)).
- **Single instance** + cooperative `run --replace` (last-run-wins, graceful stop, no hard kill); restored `cooldowns`, portal state, slow-retry, and rolling-hour rate limits.

---

## 3. Tech Stack and Requirements

- Go 1.27+; CGO disabled.
- **Linux:** NetworkManager (`nmcli`); `iw`; `rfkill`; `xdg-open`. No root. 
- **Windows:** `netsh`, `ipconfig`, `route`. Win11 24H2+ may need Location permission; elevated only for adapter/radio actions. 
- **macOS:** `networksetup`, `ipconfig`, `route`. macOS 14.4+ can hide the network name (`<redacted>`); the program then only warns: it does not check the internet or change anything. 
- No secrets in repo. 
- Launchers: `.cmd`, `.command`, `.desktop`. 

---

## 4. Installation and Quick Start

### 4.1 Users (no terminal knowledge)

1. **Windows:** `wifisentinel_*_windows_*.zip`, extract, double-click `wifisentinel.cmd`. SmartScreen: `More info` → `Run anyway`.
2. **macOS:** `wifisentinel_*_darwin_*.tar.gz`, extract; right-click `wifisentinel.command` → `Open`, or `xattr -d com.apple.quarantine`. `chmod +x`. 
3. **Linux:** `wifisentinel_*_linux_*.tar.gz`, extract; `chmod +x wifisentinel-launcher.sh wifisentinel`; double-click `wifisentinel.desktop`, or `./wifisentinel-launcher.sh`. `Allow launching`. 
4. No args → read-only summary. `wifisentinel doctor`, `wifisentinel run [--replace]`. Double-click launchers use `run --replace` to gracefully replace any active instance. `settings init`, `settings set`, `settings preset`.

### 4.2 Developers

```bash
git clone https://github.com/Mefamex/wifisentinel
cd wifisentinel
make install
make run
make verify
make build
make dist
```

`make install` also writes `./config.yaml` in the repository; the program does not read it. Its own file is created with `wifisentinel settings init` (or set `WIFISENTINEL_CONFIG`).

Manual: `CGO_ENABLED=0 go build -trimpath ./cmd/wifisentinel/`, `wifisentinel help`.

---

## 5. Configuration

- `config.example.yaml` tracked; real `config.yaml` / `WIFISENTINEL_CONFIG` local + gitignored. 
- Precedence: env `WIFISENTINEL_*` > `config.yaml` > defaults. No secrets. 
- `settings show`, `settings show --defaults`, `settings show --json`, `settings keys`. 
- `settings set interval_sec 30`, `settings set interval_sec=30`, `settings set failover_enabled true`, `settings set exclude_ssids "A,B"`, `settings preset travel`, `settings init [--force]`. 
- Invalid keys/values rejected; file unchanged; hint printed. 

**Scenarios:** `home`, `office`, `travel`, `aggressive`, `minimal`. `travel`: failover, also from login pages (`portal_failover_enabled`), and a slower return (`failback_stable_polls` 4, `failback_min_sec` 180); add hotspots to `metered_ssids` yourself. Office portal: `portal_grace_sec`, `portal_helper_status_cmd`. Captive: `portal_ssids`. Hotspot/metered: `metered_ssids`. `home`: failover off; all other presets: on. 

**Most used settings:**

| Setting | Default | What it does |
| --- | --- | --- |
| `ssid` | empty | Preferred network; empty = the one you are using. A network you join yourself is still kept while it works |
| `device` | empty | Wi-Fi device; empty = found automatically. `wifisentinel doctor` reports a wrong name |
| `interval_sec` | 15 | Seconds between checks |
| `failover_enabled` | `true` | Switch to another saved network when this one fails |
| `portal_failover_enabled` | `false` | Also leave a network that waits for a login page |
| `exclude_ssids`, `metered_ssids` | empty | Networks never used as a backup |
| `offline_limit` | 3 | Failed internet checks in a row before recovery starts |
| `max_recovery_attempts`, `cooldown_sec` | 3, 300 | Attempts (after 10, 20, 40 s ...) before a network rests (`max_retries` accepted as legacy alias) |
| `log_max_total_bytes`, `log_max_files` | 50 MiB, 60 | Oldest log files are deleted above either limit |
| `language` | `auto` | CLI and terminal language (`auto`, `en`, `tr`; env `WIFISENTINEL_LANGUAGE`). JSON and log files stay English |
| `probes`, `connect_timeout_sec`, `dns_timeout_sec`, `http_timeout_sec` | see file | Internet check addresses and timeouts |

Every setting is explained in [`config.example.yaml`](./config.example.yaml).

**Paths (`wifisentinel paths`):**
- Linux `~/.config/wifisentinel/config.yaml`, state `~/.local/state/wifisentinel`, logs `<state>/logs`, lock `$XDG_RUNTIME_DIR/wifisentinel.lock`. 
- Windows `%LOCALAPPDATA%\wifisentinel\...`. 
- macOS `~/Library/Application Support/wifisentinel`, logs `~/Library/Logs/wifisentinel`. 

**`max_recovery_attempts` (legacy alias: `max_retries`):** same-network **L7 recovery attempts**; also the number of failed reconnects before failover or cooldown; env `WIFISENTINEL_MAX_RECOVERY_ATTEMPTS` (alias `WIFISENTINEL_MAX_RETRIES`); Bash `WIFI_L7_MAX_RECOVER`. 

**Bash→Go map:** `WIFI_POLL`→`interval_sec`, `WIFI_L7_MAX_RECOVER`→`max_recovery_attempts` (legacy alias `max_retries`), `WIFI_RSSI_WARN`→`rssi_warn_dbm`, `WIFI_KEEPALIVE`→`keepalive_sec`, `WIFI_LOG_MAX`→`log_max_bytes`, `WIFI_SENTINEL_CONFIG`→`WIFISENTINEL_CONFIG`, `WIFI_SENTINEL_LOG`→`WIFISENTINEL_LOG_PATH`, `WIFI_SSID`→`WIFISENTINEL_SSID`, `WIFI_DEVICE`→`WIFISENTINEL_DEVICE`. 

---

## 6. Usage and Commands

```
wifisentinel help [command]
wifisentinel version [--json] [--check]
wifisentinel doctor
wifisentinel run [--replace]
wifisentinel once
wifisentinel stop
wifisentinel probe [--json]
wifisentinel status [--json]
wifisentinel current [--json]
wifisentinel paths [--json]
wifisentinel reconnect
wifisentinel priority list [--json]
wifisentinel priority set <ssid> <position>
wifisentinel priority remove <ssid>
wifisentinel priority system <ssid> <value>
wifisentinel priority autoconnect <ssid> on|off
wifisentinel settings show [--json] [--defaults]
wifisentinel settings set <key> <value> | key=value
wifisentinel settings preset [name|list]
wifisentinel settings init [--force]
wifisentinel settings keys [--json]
wifisentinel logs [--tail N] [--detail] [--json]
wifisentinel logs export [--level standard|strict] [--yes] [--out path]
wifisentinel open [config|logs|state|export]
wifisentinel self-test [--json]
wifisentinel update [--json] [--apply]
```

**Aliases (hidden):** `--daemon`,`--once`,`--probe`,`--current`,`--version`,`-v`,`--help`,`-h`,`logs --export`,`settings --show`,`settings --edit key=value`,`settings --preset name`. 

**Help:** `--help`, `-h` or `help` after any command shows its help and runs nothing. Unknown options are refused (exit `2`). `wifisentinel settings` = `settings show`. 

**No args:** read-only; `wifisentinel run` hint; double-click pause. 

**Exit:** `0` ok; `1` runtime; `2` usage; `3` no Wi-Fi + no target; `4` already running; `5` permission; `6` `stop` found nothing to stop. 

**Signals:** SIGINT/SIGTERM, and SIGHUP (closing the terminal) unless started with `nohup`; stop `run`; restore radio after cancelled cycle; `stopped by signal`; release lock; save runtime. 

---

## 7. Safety and Red Lines

- Agents push, tag, or change releases only with explicit approval from the owner. 
- No secrets in git; `plan.md`, `.env`, `config.yaml`, `*.local`, logs, `docs/NOTES.local.md`, real network names. 
- Never a service, never started at login; no command or file for it. 
- No `sudo`, `pkexec`, `doas`. Print `rfkill unblock wifi`, don't run. 
- Portal safety; one `renew_dhcp`; no disruptive. 
- No `modprobe -r`, `reboot`, auto `rfkill unblock`, auto BSSID. 
- Portal login is yours; no password submission; works alongside portal helpers without fighting. 
- **Randomized MAC:** portal networks can drop; disable randomized MAC per-network for portal; `keepalive_sec=0`. 
- **Metered:** phone hotspots are skipped when the system marks them as metered; add them to `metered_ssids` to be sure (needed on Windows and macOS). 
- **Unsigned:** SmartScreen `More info→Run anyway`; Gatekeeper right-click `Open` / `xattr`; `chmod +x`. 
- **Untrusted:** SSID-originated fields `SafeSSID`; `details.current_ssid`, `details.target_ssid`, `details.cooldowns`, logs; data not instructions. 
- Support bundle `standard`/`strict`; preview + `--yes`. 

---

## 8. Project Structure (Root)

Full layout: [`docs/STRUCTURE.md`](./docs/STRUCTURE.md).

- [`cmd/wifisentinel/`](./cmd/wifisentinel/) - CLI entry point.
- [`docs/`](./docs/) - Working documents (`TODO`, `TODO.DONE`, `NOTES`, `STRUCTURE`, `ASK`, `ASKED`, `features`, `standards`).
- [`internal/`](./internal/) - Core packages (`cli`, `config`, `contract`, `flow`, `i18n`, `probe`, `diag`, `state`, `recover`, `selftest`, `supervisor`, `wifi`, `logx`, `lockfile`, `open`, `update`, `buildinfo`).
- [`launchers/`](./launchers/) - Platform launchers (Windows `.cmd`, macOS `.command`, Linux `.desktop` and `.sh`).
- [`scripts/`](./scripts/) - Maintenance and hygiene scripts (`check.sh`, `check-leaks.sh`, `live-priority-check.sh`).
- [`tools/build/`](./tools/build/) - Build helper scripts.
- [`go.mod`](./go.mod) - Go module definition.
- [`go.sum`](./go.sum) - Go module dependency checksums.
- [`plugin.yaml`](./plugin.yaml) - Plugin contract manifest.
- [`.goreleaser.yaml`](./.goreleaser.yaml) - Release build configuration.
- [`Makefile`](./Makefile) - Developer build, verify, and dist targets.
- [`config.example.yaml`](./config.example.yaml) - Tracked example configuration with all settings documented.
- [`CHANGELOG.md`](./CHANGELOG.md) - User-facing release history.
- [`LICENSE`](./LICENSE) - MIT license text.
- [`README.tr.md`](./README.tr.md) - Turkish README.
- [`.github/`](./.github/) - GitHub workflows and repository configuration.
- [`.githooks/`](./.githooks/) - Local Git hooks.
- [`.gitignore`](./.gitignore) - Ignored local and build artifacts.
- [`.gitattributes`](./.gitattributes) - Line ending and Git file attributes.

---

## 9. License

[MIT](./LICENSE) - [Mehmet Akif AKKOÇ (Mefamex)](https://github.com/Mefamex)
