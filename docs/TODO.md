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

**v0.3.4** - merged with PR #17, #18 and #19. Finished work is in [`TODO.DONE.md`](./TODO.DONE.md).

- [ ] Read the logs of real use next to the NetworkManager journal, first of all the next outage: does `cause=...` name it correctly? The DNS rule for v0.4.0 (Backlog) needs this.

---

## 3. High Priority

- [ ] **Real-device verification:** Linux verified; Windows/macOS stay "experimental" until run on real machines. Follow issues and PRs (`docs/ASK.md` S4). Open: Windows with v0.2.0+, `wifisentinel open` through `explorer.exe`, elevated actions, any macOS run.
- [ ] **Failover on real Windows and macOS devices:** verified live on Linux only.

---

## 4. Backlog

- [ ] **DNS/VPN failure is not a Wi-Fi failure:** when DNS fails but the Wi-Fi works, only log it (`docs/ASKED/dns-failure.md`). Seen live: all 13 DNS failures in the logs of 2026-12-12 to 2026-12-18 named the Tailscale DNS server. The evidence is in the detailed log since 2026-12-23 (`internal/diag`, `cause=network_dns` / `system_dns`); recovery does not use it yet. Planned for v0.4.0.
- [ ] **Diagnostic log on Windows and macOS:** network DNS parsing, socket error codes and command records are only compiled and tested with sample text.
- [ ] **IPv6-only networks on real devices:** L3 check accepts IPv4 or global unicast IPv6 and is unit-tested; real IPv6-only device verification remains.
- [ ] **Clearer name for `max_retries`:** the old name must keep working in YAML, env and `settings set`. Scan the whole program first (code, `plugin.yaml`, template, presets, docs). Asked for by Mefamex, not urgent (`docs/ASK.md` V8).
- [ ] **Failover when the network gives no IPv4 address:** today only a lost link or missing internet starts it. Most useful on portal networks, where only DHCP renewals are allowed.
- [ ] **Language option:** choose the language from the system settings, with a setting to override it. Large change: every user-visible text must be collected first; log keys, JSON fields and setting names stay English. Plan before coding (`docs/ASK.md` V7).
- [ ] `goreleaser check` + `goreleaser release --snapshot` on machine with goreleaser. (The tag-triggered CI GoReleaser run works since v0.1.2; a local check is still missing.)
- [ ] Look at the terminal output on real Windows and macOS (colors, live line); only compiled so far.
- [ ] `gocyclo` scan. (`staticcheck` done on 2026-12-17; one false positive left in `recover_test.go`.)
- [ ] Additional Windows netsh localization support; WLAN API investigation.
- [ ] More `wifi` parser tests from real Windows/macOS output.

---

## 5. Future Roadmap

- NerveDispatch plugin end-to-end: only after WiFi Sentinel itself is finished. NerveDispatch must be able to read the current state and control WiFi Sentinel.
- Self-update (only after checksum verification rule implemented).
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
