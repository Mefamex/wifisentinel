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

### [2026-12-24 03:14 +03:00] - Rename `max_retries` to `max_recovery_attempts` (compatible alias)
- **Changes:** canonical setting renamed to `max_recovery_attempts` (`WIFISENTINEL_MAX_RECOVERY_ATTEMPTS`) across `internal/config`, `internal/cli`, `config.example.yaml`, `plugin.yaml`, and docs (`docs/ASK.md` V8). Legacy `max_retries` (`WIFISENTINEL_MAX_RETRIES`) remains supported as an alias in YAML, env, and `settings set` / `settings show`; when both are provided, `max_recovery_attempts` wins. `settings keys` and `settings show` display only the canonical name, and `settings set max_retries <n>` writes `max_recovery_attempts: <n>`.
- **Verification:** `go test -race -count=1 ./internal/config ./internal/cli ./internal/state ./internal/flow && go vet ./...` exit 0; `bash scripts/check.sh` 34 PASS / 0 FAIL.

### [2026-12-24 03:14 +03:00] - Local GoReleaser verification (`v2.20.7`)
- **Changes:** installed `goreleaser v2.20.7` locally (`go install github.com/goreleaser/goreleaser/v2@latest`), validated `.goreleaser.yaml`, ran snapshot build (6 platform archives + `checksums.txt`), and cleaned `dist/` with `make clean`.
- **Verification:** `goreleaser check` exit 0 (0 errors / 0 warnings); `goreleaser release --snapshot --clean` exit 0 (2s).

### [2026-12-24 02:57 +03:00] - Staticcheck cleanup (ST1008, SA4000) and gocyclo decision
- **Changes:** moved `statusErr error` to the last return value in `internal/flow/daemon.go` (`readStatus`, `ST1008`); split the two stateful `RateLimiter.Allow` checks in `internal/recover/recover_test.go` (`SA4000`). Left `internal/wifi/cmdlog.go` (`ofScript`) untouched because it is used on Windows (`adapter_windows.go:435,487`). Dropped the standalone `gocyclo` backlog item (PR #27 already reduced complexity; `gocyclo` is kept as an optional signal only, not a gate). `goreleaser` remains in `TODO.md` until installed locally.
- **Verification:** `staticcheck` (`linux`/`windows`/`darwin`) — zero `ST1008`/`SA4000` warnings (only `U1000 ofScript` on non-Windows); `go test -race -count=1 ./internal/flow ./internal/recover` exit 0.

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

### [2026-12-23 20:59 +03:00] - Every command checked, argument handling fixed
- **Changes:** one table of allowed arguments for all commands (`internal/cli/args.go`). Fixed: `--help` ran the command, `settings` crashed, a preset replaced a broken config file with defaults, ignored typos, failed `update --json`, `null` list, `1abc` as a number, `open` on a missing file, wrong tip in the config template. Requested by Mefamex (2026-12-23: "`wifisentinel settings` gibi yazdığımız her şeyi kontrol et. düzelt onları da").
- **Verification:** nine new tests seen failing first; 117 command lines run with the built program, an isolated home and scripted `nmcli`/`iw`, before and after; `make verify` ok. Windows and macOS only compiled.

### [2026-12-23 20:50 +03:00] - v0.3.4-dev installed for a trial in real use
- **Changes:** built from the fix branch (20:37), then from `feat/readable-console` (20:50), and started by hand in a terminal; the previous binary is kept as `wifisentinel.bak-0.3.3`. Install and watch requested by Mefamex (2026-12-23: "tamam kur çalıştır ve takibini de yap").
- **Verification:** `doctor` all checks ok on the real network; first check online; the live line is rewritten in a real terminal. The result of the watch is still open (`TODO.md`).

### [2026-12-23 20:49 +03:00] - Readable terminal output (v0.3.4)
- **Changes:** own console handler with short lines and a live status line; the log files are unchanged. Requested by Mefamex (2026-12-23: "loglamada ne yazarsa aynısı cmd ekranında da yazıyor... bu bence pek iyi bir şey değil"). Branch `feat/readable-console`, on top of `fix/network-names-and-device`.
- **Verification:** `make verify`; the built program in a pseudo terminal with scripted `nmcli` and `iw` through a lost and restored link. Windows and macOS terminals only compiled, not seen.

### [2026-12-23 20:31 +03:00] - Six bugs from a code review (v0.3.4)
- **Changes:** `iw` name escapes, chosen network with `ssid` set, late Wi-Fi device, `device` setting, `doctor` on a broken config, empty scan. Service unit and start-at-login text removed. Two older tests expected the return to `ssid` from any network and now use a failover backup.
- **Verification:** new tests seen failing first; `go test -race -count=1 ./... -> ok`; `go vet` linux/windows/darwin. The built program with scripted `nmcli` and `iw`: lost link on `Kafeçi` -> `connect Kafeçi`. Not tested on a real network; Windows and macOS only compiled.

### [2026-12-17 00:21 +03:00] - v0.3.3 released, installed, starts at login
- **Later:** the start at login was removed on 2026-12-23 ([decision](./ASKED/no-autostart.md)).
- **Changes:** PR #15, annotated tag `v0.3.3`; `release.yml` published 6 archives + `checksums.txt` with readable notes. Installed on the Linux machine of Mefamex as a systemd user service; the previous binary is kept as `wifisentinel.bak-0.3.2`. Asked before: publish, install and turn on start at login; answer from Mefamex (2026-12-16): "evet hepsini yap ama pr açarak yap".
- **Verification:** CI run 49906209042 success; release run 49906694612 success; `sha256sum -c checksums.txt` -> 6 OK; Windows zips have `.exe` + `.cmd`, darwin tars have `.command`; local paths in the binary -> 0. Service: `enabled`, `active`; link cut -> online again after 14 s; `logs export --level strict` -> 0 lines with SSID, user name or IP. Start after a real login not seen yet.

### [2026-12-17 00:15 +03:00] - Log review of real use: PR #13 and PR #14
- **Changes:** read about 42 hours of real v0.3.2 logs next to the NetworkManager journal. PR #13: wait 10 s before reconnecting a lost link, `offline_limit` failures before a DHCP renewal on portal networks, cooldown ends when the network works again, `last_recovery_at`. PR #14: network changes, sleep, outage length, hourly summary, unclean stop, weak signal, measurements in the detailed log; `rssi_warn_dbm` was never read before. Work through PRs requested by Mefamex (2026-12-16: "evet hepsini yap ama pr açarak yap ki geçmiş kayıtlarda da görünsün ne yaptığımız.").
- **Verification:** new tests seen failing first; `go test -race -count=1 ./... -> ok`; `go vet` linux/windows/darwin; `make verify -> 34 PASS, 0 FAIL`; CI success on both PRs. Live on Linux: a manual network switch is left alone (v0.3.2 interfered after 2 s), lost link back after 21 s, exactly one renewal after 3 failures. Real suspend and the weak signal warning were not tested live.

### [2026-12-13 00:56 +03:00] - v0.3.2 released and installed on this machine
- **Changes:** version 0.3.2 (`548a12a`), annotated tag `v0.3.2`; `release.yml` published 6 archives + `checksums.txt` with readable release notes. Installed the linux/amd64 package over `~/.local/bin/wifisentinel`; the previous 0.3.1 binary is kept as `wifisentinel.bak-0.3.1`. Release requested by Mefamex (2026-12-12: "daha sonra da release'i çıkarıp bilgisayarıma kurabilirsin").
- **Verification:** CI run 49029145913 success; release run 49029335218 success; `sha256sum -c checksums.txt` -> 6 OK; Windows zips have `.exe` + `.cmd`, darwin tars have `.command`; `/home/` and `/mnt/` in the binary -> 0. Live on this machine: `version` -> 0.3.2, `update` -> up to date, `doctor` -> all checks ok, `status`/`probe` healthy on GSBWIFI, `once` -> internet reachable (exit 0), `run` 55 s -> clean start and stop, today's daily log files written, `logs export --level strict` -> 0 lines with SSID, user name, home path or IP.

### [2026-12-13 00:33 +03:00] - Linux check of the contributor code + Linux adapter fixes
- **Changes:** re-read the shared (non-Windows) code of PRs #7, #8, #9, #11 and #12 for Linux: nothing Linux-specific to fix. Two older bugs of our own found in `internal/wifi/adapter_linux.go`: `renew_dhcp` never renewed, and a device that was still connecting counted as connected (with the profile name as SSID). Also fixed: names with `:`, gateway of the wrong interface, BSSID with ` (on wlan0)`. New Linux tests with scripted `nmcli` and `iw`. No open issues or PRs.
- **Verification:** live on Linux: link cut -> online again after 8 s; `run --replace` -> first instance stopped; unreachable probes on a portal-marked network -> exactly one renewal, new lease in the NetworkManager journal after 40 ms, link and portal session kept. `go vet` linux/windows/darwin, `go test -race -count=1 ./... -> ok`.
