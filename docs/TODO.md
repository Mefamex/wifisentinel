# TODO - WiFi Sentinel

> **Context Anchor:**
> WiFi Sentinel is a cross-platform Go binary that monitors Wi-Fi connectivity, performs layered (L2/L3/L7) health checks, and provides bounded, careful recovery, captive portal awareness, failover, and priority management. Current release line: v0.x (latest in `CHANGELOG.md`). Goal: a v1.0 that is verified on real Linux, Windows and macOS devices; no unverified "done" claims.

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions - latest version and other templates live there. -->

---

## Agent and Developer Rules

- **Sequential Execution:** Follow the Active Sprint top-to-bottom; do not branch off into out-of-scope side quests.
- **No Guessing:** Never code on unverified assumptions; route open decisions to `ASK.md` or constraints to `NOTES.md`.
- **Private Notes:** If `docs/NOTES.local.md` exists, read it by full path at session startup (search tools hide gitignored files). When working on a feature, also read `docs/features/<feature>.local.md` by full path if present. Never copy or summarize their contents into tracked files, commits, PRs, or CHANGELOG.
- **Red Lines:** Never run `sudo`, destructive `rm`, unrequested refactors, or `git push` without explicit approval. Use the task runner's `clean` / `remove` targets for cleanup.
- **Archiving Rule:** Remove finished items from `TODO.md` and prepend them to [`docs/TODO.DONE.md`](./TODO.DONE.md) with timestamp and verification summary. Once `TODO.DONE.md` exceeds 15 items, move the oldest entries to `docs/archive/todo.done/YYYY-MM.md`.
- **Verification Rule:** No task is done without running a repeatable `build`, `test`, or `lint` command (exit code 0). In team/PR workflows, **CI is the authoritative proof**; record only the command + short result (not raw log dumps) in `TODO.DONE.md`.
- **Process Inbox First:** If "Developer Quick Inbox" is non-empty at session startup, triage every item before starting other work:
  1. Estimate Urgency and Importance if left blank; if uncertain, open a question in `ASK.md` and leave the item pending.
  2. Move the item to the right section.
  3. Delete the triaged item from the Inbox. This section stays **empty** normally.

---

## 1. Developer Quick Inbox
*Normally empty.*

---

## 2. Active Sprint

**v0.12.3** - confirming an update cannot disturb one being applied. Finished work is in [`TODO.DONE.md`](./TODO.DONE.md).

- [ ] Read the logs of real use next to the NetworkManager journal, first of all the next outage: does `cause=...` name it correctly? The DNS-only skip rule (PR #26) is implemented; real outage logs will confirm whether tuning is needed. So far `no_link` matched the journal twice (2026-12-24 wake from sleep, 2026-12-27 manual disconnect); no DNS outage has been recorded with a cause yet.

---

## Continuous Checks
*Never "done": go through these before every release, and whenever work runs out.*

- [ ] All tracked `*.md` against the code: commands, flags, settings, defaults, version, dates, links; README EN and TR say the same. Cross-check with a subagent.
- [ ] `docs/features/`: every user-facing feature has a record, updated in the same commit as the behaviour; refresh "Last verified" after running its command.
- [ ] `config.example.yaml`, `internal/config/template.go`, `settings keys` and `plugin.yaml` list the same settings; every `plugin.yaml` `config_schema` key and default matches them (it is a subset).
- [ ] Computer settings change only when the user asks; list new ones in `docs/NOTES.md`.
- [ ] Code written for Windows or macOS without a run on a real device gets its own "check on a real device" item in this file, in the same change.
- [ ] Before each release, on Linux: `scripts/live-priority-check.sh <new binary>` prints OK (`priority system` and `priority autoconnect` really change the computer; temporary profile, removed afterwards).
- [ ] Real logs next to the NetworkManager journal: wrong causes, noise, unexpected actions.
- [ ] No names, secrets or local paths in tracked files, releases and support bundles.
- [ ] CI and releases: workflows green, no open PR or issue left unanswered, dependencies and Go version current.
- [ ] CHANGELOG `Unreleased` and `docs/TODO.DONE.md` (max 15, older ones archived) are in order.

---

## 3. High Priority

- [ ] **Real-device verification:** Linux verified; Windows 11 non-elevated verified (issue #29, `08c55b3` + PR #28, 2026-12-24); macOS remains "experimental" until run on a real machine. Follow issues and PRs ([`history-2026-12.md`](./ASKED/history-2026-12.md) S4). Open: elevated Windows actions (`CycleRadio`), `wifisentinel open` through `explorer.exe`, live failover on Windows, any macOS run.
- [ ] **`priority system|autoconnect` on a real Windows device (PR #52):** check both commands without administrator, and that `priority list` shows the new values.
- [ ] **`priority system|autoconnect` on macOS:** the owner wants it on every platform. No safe `networksetup` way is known yet (reordering means removing and adding the network again, which may lose the saved password; no auto-join switch). Check on a real Mac.
- [ ] **Failover on real Windows and macOS devices:** verified live on Linux only.

---

## 4. Backlog

- [ ] **Diagnostic log on Windows and macOS:** refused and timeout socket errors, the gateway, the network DNS reader and command records now run on the CI machines (PR #40, no Wi-Fi there). Left: the same on real devices with Wi-Fi, localized `netsh` output.
- [ ] **Closed DNS port on Windows:** Go does not report the ICMP answer on a UDP socket, so it reads as `timeout` instead of `refused`. With a silent gateway the cause can say `nothing answers` instead of `no internet`. Fix only if real Windows logs show it.
- [ ] **IPv6-only networks on real devices:** L3 check accepts IPv4 or global unicast IPv6 and is unit-tested; real IPv6-only device verification remains.
- [ ] **macOS with a hidden network name (14.4+/15):** the program only warns there, so a missing address or dead internet is not detected. Decide after a real Mac run whether to keep the internet checks without recovery.
- [ ] **Automatic update on real Windows and macOS:** verified on 2026-12-31 in a Windows 11 VM without Wi-Fi: `update --apply` while running, 90 s confirmation, clean close before it, rollback and blacklist. Left (needs Wi-Fi): the 72 h automatic path and the supervisor handoff; all of it on macOS.
- [ ] **Windows retry when a state file is in use (v0.12.2, v0.12.3):** `stop` showed no "Access denied" in 75 rounds in a Windows 11 VM (2026-12-31). Left: the update state files on a real device while another process reads them.
- [ ] **`stop` during a Windows update handoff:** the lock is free between the old and the new process; `stop` waits 1.5 s for the new one. The new file was already scanned during verification, so a longer gap is unlikely; check on a real device.
- [ ] **Turkish Windows console code page (check on a real device):** CP857 labels and values are read since v0.12.1 (unit tests only). Check that `status` shows connected and radio on/off correctly, capture the real `netsh` output, and see whether network names with `ğ`/`ı` come through (they are not converted).
- [ ] Look at the terminal output on real Windows and macOS (colors, live line); only compiled so far.
- [ ] Additional Windows netsh localization support / `wlanapi.dll` (`syscall.NewLazyDLL`, `CGO_ENABLED=0`) migration: EN/TR verified and unknown-locale fail-safe are done in `internal/wifi/windows_parse.go`; additional locales require verified real `netsh` captures or `wlanapi.dll` migration.

---

## 5. Future Roadmap

- NerveDispatch plugin end-to-end: only after WiFi Sentinel itself is finished. NerveDispatch must be able to read the current state and control WiFi Sentinel.
- More L7 probes; DNS-over-HTTPS checks.
- Web dashboard.

---

## 6. Rejected / Out of Scope

- ~~service, start at login, install command for it~~ never (`docs/ASKED/no-autostart.md`).
- ~~`modprobe -r`~~ kernel module removal; safety.
- ~~`reboot`~~ outside scope.
- ~~automatic BSSID roaming~~ no.
- ~~automatic `rfkill unblock`~~ requires root; instructions printed only.
- ~~shell for portal helper~~ argv only, no shell injection.
- ~~`.env`~~ no secrets; `.env.example` removed.
- ~~justfile~~ Makefile chosen (V4).
- ~~`docs/standards` removal~~ copied conventions; CI uses `scripts/check.sh`.
