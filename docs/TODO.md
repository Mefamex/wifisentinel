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

**v0.5.0** - stronger backup network choice (RSSI ranking), safer Windows language handling (build-tag-free `windows_parse.go` + `unknown_locale` fail-safe), and `max_recovery_attempts` setting rename. Finished work is in [`TODO.DONE.md`](./TODO.DONE.md).

- [ ] Read the logs of real use next to the NetworkManager journal, first of all the next outage: does `cause=...` name it correctly? The DNS-only skip rule (PR #26) is implemented; real outage logs will confirm whether tuning is needed.

---

## 3. High Priority

- [ ] **Real-device verification:** Linux verified; Windows 11 non-elevated verified (issue #29, `08c55b3` + PR #28, 2026-12-24); macOS remains "experimental" until run on a real machine. Follow issues and PRs ([`history-2026-12.md`](./ASKED/history-2026-12.md) S4). Open: elevated Windows actions (`CycleRadio`), `wifisentinel open` through `explorer.exe`, live failover on Windows, any macOS run.
- [ ] **Failover on real Windows and macOS devices:** verified live on Linux only.

---

## 4. Backlog

- [ ] **Diagnostic log on Windows and macOS:** network DNS parsing, socket error codes and command records are only compiled and tested with sample text.
- [ ] **IPv6-only networks on real devices:** L3 check accepts IPv4 or global unicast IPv6 and is unit-tested; real IPv6-only device verification remains.
- [ ] **Language option (target: v0.6.0):** choose the language from the system settings, with a setting to override it. Large change: every user-visible text must be collected first; log keys, JSON fields and setting names stay English. Plan before coding ([`history-2026-12.md`](./ASKED/history-2026-12.md) V7).
- [ ] Look at the terminal output on real Windows and macOS (colors, live line); only compiled so far.
- [ ] Additional Windows netsh localization support / `wlanapi.dll` (`syscall.NewLazyDLL`, `CGO_ENABLED=0`) migration: EN/TR verified and unknown-locale fail-safe are done in `internal/wifi/windows_parse.go`; additional locales require verified real `netsh` captures or `wlanapi.dll` migration.

---

## 5. Future Roadmap

- NerveDispatch plugin end-to-end: only after WiFi Sentinel itself is finished. NerveDispatch must be able to read the current state and control WiFi Sentinel.
- Self-update (target: v0.7.0; `auto_update_enabled`, default `true`, opt-out; [`history-2026-12.md`](./ASKED/history-2026-12.md) J1, Mefamex 2026-12-24): GitHub HTTPS + `ErrUseLastResponse` + `checksums.txt` SHA-256 verify first -> comprehensive built-in `wifisentinel self-test` (single binary, isolated temp dir, read-only) -> graceful `run --replace` handoff while `Healthy` with terminal notice -> `.old` backup + auto-rollback (60-120s) + failed-version blacklist (Windows file-lock safe).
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
