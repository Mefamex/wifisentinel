# TODO — WiFi Sentinel

> **Context Anchor:**
> WiFi Sentinel is a cross-platform Go binary that monitors Wi-Fi connectivity, performs layered (L2/L3/L7) health checks, and provides bounded, careful recovery, captive portal awareness, failover, and priority management. Final deliverable: a verified v0.1.x release with working core, docs, launchers, and public repo; no unverified "done" claims.

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions — latest version and other templates live there. -->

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

Apply order from the review. Each item has verification.

- [x] **1. Hygiene + build:** Remove tracked binary, `.gitignore` (Go artifacts, private files, no placeholders), `-trimpath`, `check-leaks`, hooks + CI, `Makefile`. `go vet` + `go test` + 6-target cross build.
- [x] **2. State machine tests + safety (H1/H2/H3/H4/H10):** Portal-marked networks; new-network grace; JSON `state` helper; failback checks; snapshot/restore.
- [x] **3. Working core:** `internal/cli`, `internal/flow`, `internal/recover`. `run`, `once`, `probe`, `status`, `paths`, `priority`, `settings`, `logs`, `doctor`, `reconnect`, `version`, `help`, `update`. Real daemon with lock + signals + probe + recover + runtime. No 100% CPU loop. No stubs on advertised commands.
- [x] **4. User experience:** Help (aligned, quick start, grouped, per-command examples, real paths, exit codes); read-only no-arg; `settings show/set/preset/init/keys`; `doctor [ok]/[warn]/[fail]` + fix; first-run; F1/F2/F3/F4/F5/F6.
- [x] **5. Platform correctness:** Windows `syscall.ERROR_SHARING_VIOLATION`, cross-vet; Linux SSID vs profile name + gateway per interface + connected state + iw vs nmcli; probe expectations; cancelled radio restore; Windows location permission (conditional + message); macOS reduced mode; `VisibleSSIDs`.
- [x] **6. Simplify:** `internal/logx` single slog + rotate + redact + export + safe SSID; split `internal/state`; `internal/cli`; config field table-ish. 
- [x] **7. Packaging + plugin:** `plugin.yaml`, `.goreleaser.yaml`, `Makefile`, systemd user unit, launchers (Windows `.cmd`, macOS `.command`, Linux `.desktop` + sh). 
- [x] **8. Documentation:** README rewritten (users + devs, safe + private + metered + randomized MAC + SmartScreen/Gatekeeper + unknown-signed), README.tr.md, CHANGELOG honest, conventions docs, features, standards, NOTES, ASK, STRUCTURE.
- [x] **9. Release prep (local only):** `make dist` cross artifacts + checksums + launchers. No remote push/tag/release; see `docs/ASK.md` S1. `make verify`.
- [x] **10. J1 update check:** CLI (`update`, `version --check`, 24h cache) + daemon check via `flow.Options.UpdateCheck` (healthy only, once per 24h, `update_check_enabled`, offline silent). Tests: `internal/update` 7, `internal/flow` 3.
- [x] **11. `internal/wifi` parser tests:** `splitTerse`, `parseIWLink`, `parseNetshInterfaces` (EN + TR), `parseDarwinAirport`; fix netsh `"disconnected"` matching `"connected"`. Done in `00c4b2e` (see `TODO.DONE.md`).
- [ ] **12. Contributor PRs + Windows report (issue #3):** MERCANX25 tested v0.1.1 on a real Windows 11 (24H2+, build 26300) machine. All four PRs reviewed and merged 2026-12-10 with Mefamex's approval ("eğer uygunsa pr'ları main'e alabilirsin"); issue #3 leftovers remain.
  - [x] **#4 (critical, `4582e1d`):** with default config (`ssid` empty) `run` never reconnects after the link drops; fix uses the last connected SSID. Real-device: back online 8 s after the drop.
  - [x] **#1 (`e13c4c0`):** `probe --json` `duration_ms` printed nanoseconds; fix `DurationMS int64`.
  - [x] **#5 (`4a74ce4`):** CLI tests read the developer's real `runtime.json`; fix `TestMain` isolates state dirs.
  - [x] **#2 (`d54e64f`):** Windows `windowsBuild()` read the revision instead of the build (24H2 location check never fired), `AP BSSID` not parsed, real `Rssi` ignored. Contributor rebased it onto `00c4b2e` (head `ca1fc34`, mergeable); the agent's local `pr2` merge branch is obsolete.
  - [x] Approve fork CI runs before merge (`gh api -X POST repos/Mefamex/wifisentinel/actions/runs/<id>/approve`), then `go vet ./...` + `go test -race -count=1 ./...` on `main`.
  - [ ] **Issue #3 leftovers after the PRs:** `link.l2_link` / `link.l3_ip` always empty (copy from layers); Windows profile name vs SSID; `DisablePowerSave` matches localized `-DisplayName 'Power Saving Mode'` (never matches on non-English drivers; use `RegistryKeyword` or make it opt-in); `Radio status` not printed by netsh on new builds; `recovered` logged right after start.
  - [x] Reply on issue #3 (thanks + plan): posted 2026-12-11 (issuecomment-7600313939).
- [ ] **13. Replace Run - last-run-wins single instance:** Do after item 12 (#4 and #5 touch `internal/flow` and CLI tests). Direction accepted by Mefamex on 2026-12-09 ("tamam kodlamadan md dosyalarını tamamen güncelle"); **docs only, no code yet**. Full proposed target + explicit phases + test matrix + multi-perspective recheck + release checklist: [`docs/superpowers/specs/2026-12-09-last-run-wins-replace-run-design.md`](./superpowers/specs/2026-12-09-last-run-wins-replace-run-design.md); decision [`docs/ASKED/replace-run.md`](./ASKED/replace-run.md).
  - [ ] **Goal / purpose:** one sentinel per resolved `paths.LockFile`; new `wifisentinel run --replace` gracefully stops currently running `wifisentinel run`, waits lock release + cancellation/restoration + persistence, starts new; last run wins; no overlap; no hard kill; plain `run` still rejects `ErrAlreadyRunning`.
  - [ ] **CLI:** add `wifisentinel run --replace`; preserve `run`, `once`, no-args read-only; help + error docs; `Once`; compatibility `ErrAlreadyRunning`, `ExitAlreadyRunning`, `ErrNoConnection`, `SIGINT`, `SIGTERM`.
  - [ ] **Lifecycle:** verified matching `instanceID` + stop request + concurrent replacement serialization + stale request safety + timeout fail-closed; `ctx` cancellation; no killing wrong/unrelated/old-version process; no bypass lockfile; no start before old releases; no old write after new acquisition; no hard kill.
  - [ ] **Shutdown + recovery:** `ctx`; `saveRuntime`; atomic `runtime.json` + `machine.json`; `defer lock.Close`; logger close; `CycleRadio` `EnsureRadioOn`; other cancellation restoration; honestly record unavoidable already-issued OS/network side effects + restoration failure; no duplicate recovery.
  - [ ] **State + safety:** preserve persisted `Cooldowns`, `PortalNetworks`, `LastRenewPortal`, `SlowRetryMul`, `PortalUntil`, `PortalExtended`, `LastSSID`, `ConnectedAt`, `Offline`, `L3Fails`, `L7Recover`, `ConnectFails`, `ConsecutiveOK`, `LastRecovery`, `LastSlowRetry`, `LastFailback`; identify in-memory reset `lastUpdateCheck`, `lastKeepalive`, `lastPortalReminder`, `cycles`, `profiles`, `visible`, `RateLimiter`. **Hourly `max_actions_per_hour`, `max_radio_cycles_per_hour` reset on restart unless preserved; implement + test + document; don't silently claim preserved.** `internal/update` disk cache separate.
  - [ ] **Packaging:** rewire shipped `launchers/windows/wifisentinel.cmd`, `launchers/darwin/wifisentinel.command`, `launchers/linux/wifisentinel-launcher.sh` `run`→`run --replace`; confirm `wifisentinel.desktop`; visible terminal `pause` / `read`; `.cmd` CRLF + `.sh` LF + executable; `.command` executable; `tools/build` + `.goreleaser.yaml`; no raw `.exe` / `wifisentinel-start` if shipped launcher satisfies requirement. Two files conceptually main + starter; not no-args change.
  - [ ] **Tests:** CLI flag; replace no-existing; replace existing; plain `run` reject + old running; timeout; stop error; stale + wrong `instanceID` + `requestID`; concurrent replace ×N + old/none; replace + ordinary + `once`; ordering honestly; PID reuse + wrong process + wrong user + permissions + stale lock + stale metadata; stop during sleep; stop during `renew_dhcp`, `connect`, `disconnect_connect`, `reconnect_device`, `cycle_radio`, `failover`; `EnsureRadioOn` success/failure; cancellation returns nil/error; no new action after cancellation; `machine.json` + `runtime.json` ordering; rate limit; config/env; Windows `CreateFile` sharing + `ERROR_SHARING_VIOLATION` + `ERROR_ACCESS_DENIED`, Unix `Flock` + `EWOULDBLOCK` + `EAGAIN`, `lock_other`; real second process; real launcher; total test time + no flaky sleeps + no network + no killing test-unrelated processes.
  - [ ] **Verification:** `gofmt -l internal`; `go vet ./...`; `GOOS=windows go vet ./...`; `GOOS=darwin go vet ./...`; `go test -race -count=1 ./internal/flow ./internal/cli`; `go test -count=1 ./...`; `go test -race -count=1 ./...`; concurrency `-count=20`; `make check`; `make verify`; launcher syntax + packaging inspection; real Windows/macOS/Linux double-click + actual stop/restore + no orphan/lock/request leftovers where available. Record exact output; no fake green.
  - [ ] **Recheck perspectives:** safety + no overlap + hard-to-undo actions; concurrency + ordering + token matching + PID reuse; shutdown + restoration + lock ordering + no old/new write race; persistence + rate limits + restored/reset fields; CLI backwards compatibility; config/env/path + per-user scope; Windows + macOS + Linux + `lock_other`; UX + no restart hunt + visible terminal + accidental rapid re-run; packaging + docs + no stale claims; scope + honesty + rollback + scratch removal.
  - [ ] **Docs:** re-update `README.md`, `README.tr.md`, `CHANGELOG.md`, `docs/ASKED/replace-run.md`, `docs/ASK.md`, `docs/TODO`, `docs/TODO.DONE`, `docs/NOTES`, `docs/STRUCTURE`, `docs/features`, help + packaging refs; preserve S6 history + append revision; currently shipped vs proposed wording; `replace-run` status `not implemented`→verified only after proof.
  - [ ] **Release + clean `dist`:** only after implementation + verification + explicit approval. Version + SemVer confirm; update changelog + bilingual docs; full verify + leak + link checks + `git diff`. Inventory `dist/`; remove **only generated artifacts** incl. old `wifisentinel_0.1.1_*`, `wifisentinel_*`, `wifisentinel-*`, `checksums.txt`, failed partials; don't touch tracked source; `make dist` / `make release` doesn't clean `dist`, `make clean` is broader. Build exactly one new release set; choose `make release` (`tools/build`) or `.goreleaser`, not both into same `dist`. Confirm six artifacts + `checksums.txt`; **six checksum lines**, no `checksums.txt` self-entry; no old version; verify checksums + archive contents + `run --replace` launcher + version smoke + safe replacement + no leftovers. Keep `dist/` clean. No `git commit`, `git push`, tag, remote release, release deletion, force push, `sudo`, `pkexec`, `doas`, or remote publish unless separately explicitly approved.

---

## 3. High Priority

- [ ] **Real-device verification:** Linux verified; Windows/macOS "experimental" until run on real machines. macOS reduced mode; Windows elevated actions.

---

## 4. Backlog

- [ ] `goreleaser check` + `goreleaser release --snapshot` on machine with goreleaser. (The tag-triggered CI GoReleaser run worked for v0.1.2; a local check is still missing.)
- [ ] `staticcheck` + `gocyclo` scans.
- [ ] Additional Windows netsh localization support; WLAN API investigation.
- [ ] More `wifi` parser tests from real Windows/macOS output.
- [ ] Coverage targets (state >=85% where tests permit).

---

## 5. Future Roadmap

- NerveDispatch plugin end-to-end.
- Self-update (only after checksum verification rule implemented).
- More L7 probes; DNS-over-HTTPS checks.
- Web dashboard.

---

## 6. Rejected / Out of Scope

- ~~`modprobe -r`~~ kernel module removal; safety.
- ~~`reboot`~~ outside scope.
- ~~automatic BSSID roaming~~ no.
- ~~automatic `rfkill unblock`~~ requires root; instructions printed only.
- ~~shell for portal helper~~ argv only, no shell injection.
- ~~`.env`~~ no secrets; `.env.example` removed.
- ~~justfile~~ Makefile chosen (V4).
- ~~`docs/standards` removal~~ copied conventions; CI uses `scripts/check.sh`.
