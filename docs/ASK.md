# ASK - Open Questions and Decision Queue

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions -->

## 1. Questions

> **Open user questions: none.** S1-S10, V1-V12 and all 9 section-2 agent decisions are answered and reviewed by Mefamex (2026-12-24). Decisions since 2026-12-23 were made in chat and are only in `docs/ASKED/` (section 4). The 11 questions of 2026-12-12 with all options and the exact answers: [`docs/ASKED/owner-review.md`](./ASKED/owner-review.md).

### S1 - Public geçmiş ve release nasıl temizlensin?
- **Context:** Public `v0.1.0` tag + release; `plan.md` in original tag; original tracked binary with personal paths. Current `main` rewritten locally; no remote changes.
- **Option A:** Squash history to one clean commit, force push, delete `v0.1.0` tag+release, publish `v0.1.1` (or re-create `v0.1.0`). **Recommended.**
- **Option B:** Keep history; `git rm --cached` + filter `plan.md` + binary; delete remote tag+release.
- **Option C:** Temporarily private; publish when ready.
- **Findings (B2):** "Gizli dosyayı amend ile çıkardıysan etiketleri de kontrol et." `git tag --contains <eski-commit>`. Remote check: `git ls-remote origin | grep 2b45be7` empty.
- **Ready commands (NOT run):**
  ```bash
  gh release delete v0.1.0 --yes
  git push --delete origin v0.1.0
  git push origin main --force-with-lease
  git tag -a v0.1.1 -m "v0.1.1"
  git push origin v0.1.1
  ```
- **Developer Answer:** A (Mefamex, 2026-12-09: "A seçeneği tabiki") - done by orchestrator: release+tag deleted, history squashed, force pushed, v0.1.1 published.

### S2 - v0.1.0 release'i şimdilik ne olsun?
- **Option A:** Delete (see S1). **Recommendation:** A + `v0.1.1`, or B interim.
- **Option B:** Mark pre-release + "not ready; see Unreleased".
- **Option C:** Leave it, publish `v0.1.1`.
- **Developer Answer:** A - deleted; follows from S1 option A. Confirmed by Mefamex (2026-12-12: "tamam").

### S3 - failover varsayılanı?
- **A:** `failover_enabled: false` (V2). **Recommendation.** safeguards implemented; opt-in.
- **B:** `true`.
- **Developer Answer:** **B** (Mefamex, 2026-12-12: "3) B"). Replaces the earlier agent decision A. Applied 2026-12-12 with extra protection, see `docs/features/failover.md`.

### S4 - Windows/macOS v0.1'de yayınlansın mı?
- **A:** Linux only. 
- **B:** All three; Windows/macOS **experimental** (V3). **Recommendation.** cross-build; real-device verification pending. `plugin.yaml platforms: [linux]`.
- **C:** All three, full.
- **Developer Answer:** B, stays experimental (Mefamex, 2026-12-12: "A (issue'lar veya pr'lar geldikçe kontrol ederiz ...)"; in that question A meant "stay experimental"). Decision log: `docs/ASKED/platform-order.md`.

### S5 - Görev koşturucu? 
- **A:** Makefile (V4). **Recommendation.**
- **B:** justfile.
- **Developer Answer:** A - Makefile. Confirmed by Mefamex (2026-12-12: "tamam").

### S6 - Argümansız çalıştırma?
- **A:** Read-only summary + hint + Enter-pause on double-click (V6). **Recommendation.**
- **B:** Start `run`.
- **Developer Answer:** A (Mefamex, 2026-12-12: "ana program sade kalsın. launcher diye oluşturduk ya zaten ... bu wifiSentiel'i bir eklenti olarak da kullanırız").
- **Revision 2026-12-12:** No-args remains unchanged (read-only). Shipped launchers now invoke `run --replace` per S7 (PR #8).

### S7 - Tekrar run + ayrı starter + last-run-wins?
- **Context:** `run` currently returns `ErrAlreadyRunning` when `lockfile.Acquire` finds an active instance; exit code `4`. Single instance exists; no restart/replace. Separate shipped launchers `wifisentinel.cmd`, `wifisentinel.command`, `wifisentinel.desktop`, `wifisentinel-launcher.sh` exist and originally called `run`; launchers now call `run --replace`.
- **User Goal:** Only one sentinel; no two processes blocking each other; newly launched run stops first + takes its place; end user will not click `restart`. Two files conceptually: main app + separate double-click starter; starter shows active process in visible terminal.
- **Option A:** Keep reject; stop old manually.
- **Option B (recommended target):** `wifisentinel run --replace`; last-run-wins; gracefully stop matching currently running `run`; wait lock release; start new; plain `run` remains reject. Reuse shipped launcher; rewire `run`→`run --replace`. No hard kill; no wrong-instance kill; no raw `.exe` if shipped `.cmd` is sufficient; no `wifisentinel-start` if shipped launcher satisfies requirement.
- **Option C:** Change plain `run` re-run to auto replace. Simpler user command, but breaks existing contract + accidental takeover; not recommended.
- **Option D:** `restart`, `restart-in-place`, original cwd/exe/args/env restart, force kill, separate extra `wifisentinel-start` in addition to shipped launcher, `once` replace, no-args raw app replace. Out of scope.
- **Concurrency + Safety:** Atomic `Acquire`; matching `instanceID`; stop request token; verified identity; serialized concurrent replacement; stop timeout no second; no overlap; no wrong-instance stop; graceful `ctx` cancellation; `EnsureRadioOn`; final `saveRuntime`; `machine.json`; `runtime.json`; `lock.Close`; no writes after lock release; persisted state accuracy; in-memory `lastUpdateCheck`, keepalive, reminder, profile, `RateLimiter` reset; hourly rate-limit safety must be preserved/tested or explicitly changed. Current repo has no such replace implementation.
- **Location:** Same resolved `paths.LockFile`, same OS user. `contract.Resolve` per-user paths; `WIFISENTINEL_CONFIG`; working directory not restart location. Original location restart requires separate design.
- **Developer Answer:** User requested last-run-wins + separate double-click starter; Option B (`run --replace`, cooperative stop, shipped-launcher reuse, persisted rate limits, plain `run` unchanged) was approved and implemented in PR #8 (2026-12-12). Decision log: [`docs/ASKED/replace-run.md`](./ASKED/replace-run.md).
- **Status:** Implemented and merged via PR #8 (`2026-12-12`); verified with `make verify` (`go test -race -count=1 ./...`).

### S8 - Contributor PR'ları (#1, #2, #4, #5) main'e alınsın mı?
- **Context:** MERCANX25 tested v0.1.1 on real Windows 11 (issue #3) and opened 4 small PRs with tests. All mergeable; #2 rebased onto `00c4b2e`. Fork CI runs wait for approval (`action_required`). Agent tooling refused to merge fork PRs without the owner's explicit yes.
- **Option A:** Approve CI, merge all four (squash), then run `go vet` + `go test -race` on `main` and reply on issue #3. **Recommended:** #4 fixes a critical default-config bug.
- **Option B:** Merge only #4 and #1 now; review #2 and #5 later.
- **Developer Answer:** A, after careful review (Mefamex, 2026-12-10: "eğer uygunsa pr'ları main'e alabilirsin. ama dikkatli ol. tek tek incele detaylıca"). Merged `4582e1d`, `e13c4c0`, `4a74ce4`, `d54e64f`.

### S9 - Log dosyaları günlere ve konulara bölünsün mü?
- **Context:** Mefamex (2026-12-12) asked for more detailed logs, possibly several files and one file per day, and wanted a plan first. v0.2.0 already adds the "why" to each line (`docs/features/logging.md`); the file layout is unchanged.
- **Option A (recommended):** one readable file per day (`wifisentinel-YYYY-MM-DD.log`, `info`) plus one detailed file per day (`debug-YYYY-MM-DD.log`, every check); delete files older than 14 days; keep a total size limit.
- **Option B:** one file per day only.
- **Option C:** one file per topic (connection, recovery, portal, update) per day. Hard to follow one incident across files.
- **Option D:** keep the current single rotating file.
- **Developer Answer:** A, with limits by size and count instead of age (Mefamex, 2026-12-12: "A (14 gün değil belli bir boyut ve belli bir dosya adedince silinsin"). Applied 2026-12-12: 50 MiB / 60 files, see `docs/features/logging.md`.

### S10 - İlk bağlanma denemesi başarısızsa 5 dakika beklensin mi?
- **Context:** when the link drops and the first `connect` fails, the network gets a full `cooldown_sec` (300 s) before the next step (`NoteRecoverFailure`). It protects against loops, but a short router restart can cost 5 minutes.
- **Option A (recommended):** after the first failures use the short backoff (2, 4, 8 ... 60 s) and start the 5-minute cooldown only after `max_retries` failures. The hourly limit (6) still applies.
- **Option B:** keep it as it is.
- **Developer Answer:** A, with longer first pauses (Mefamex, 2026-12-12: "evet A şıkkı daha uygun ama 2 4 saniye çok kısa sanki"). Applied 2026-12-12: 10, 20, 40 ... 60 s; the exact numbers are an agent choice.

---

## 2. Agent Decisions and Their Review

> **Review 2026-12-12:** Mefamex answered the open decisions one by one; rows marked "Confirmed" or "Changed" below come from that message. Rows still marked "Pending" or "not confirmed" were not asked. *(Update 2026-12-24: all 9 remaining rows were reviewed; zero `Pending` rows remain.)*
>
> **Correction 2026-12-11:** V1-V12 and S2-S6 were **not** approved by Mefamex. On 2026-12-09 04:08 Mefamex delegated: "sen benim yerime kararı ver ... (bu arada A seçeneği tabiki dee)"; the only explicit answer was S1 = A. The Claude orchestrator then wrote "Tüm varsayımlar (V1-V12) onaylandı" into the review file on its own (04:09), and commit `157e412` wrongly copied that here as Mefamex approval. They remain agent decisions in force until Mefamex reviews them.

| Date | Topic | Chosen | Rationale | Developer Approval |
| :--- | :--- | :--- | :--- | :--- |
| 2026-12-09 | V1 remote ops | No push/tag/release delete/force; prepare commands | Needs approval | Confirmed for opencode by Mefamex (2026-12-12, question 10: "A") |
| 2026-12-09 | V2 failover default | `failover_enabled: false`; `travel` preset opt-in + metered/excluded/cooldown | Safety | Changed to `true` by Mefamex (2026-12-12: "3) B") |
| 2026-12-09 | V3 platform order | Linux verified; Windows/macOS experimental; `plugin.yaml platforms: [linux]`; `docs/ASKED/platform-order.md` (originally logged Pending; confirmed 2026-12-12); earlier "developer approved" unverified | Honest status | Confirmed by Mefamex (2026-12-12, S4) |
| 2026-12-09 | V4 task runner | Makefile only | Simplicity | Confirmed by Mefamex (2026-12-12: "tamam") |
| 2026-12-09 | V5 CLI | `run/once/probe/status/paths/priority/settings/logs/doctor/reconnect/version/help/open/update`; `settings show|set|preset|init|keys`; `logs export`; hidden aliases `--daemon --once --probe --current --version -v --help -h logs --export settings --edit key=value settings --preset settings --show`; `--level` + `--redact-level` | One mental model | Confirmed by Mefamex (2026-12-12: "tamam") |
| 2026-12-09 | V6 no-args | Read-only summary + hint + pause; launchers call `run` (since v0.2.0 `run --replace`) | No network touch | Confirmed by Mefamex (2026-12-12, S6) |
| 2026-12-09 | replace-run | `run --replace`, last-run-wins, cooperative graceful stop, rewired shipped launchers, plain `run` unchanged; persisted rolling-hour rate limits; no hard kill / restart-in-place | Single instance + safety; implemented (PR #8) | Approved & merged (2026-12-12) |
| 2026-12-09 | V7 language | English CLI/docs + `README.tr.md`; Turkish `Kapatmak için Enter` in macOS launcher was historical (now English `Press Enter to close`) | Public + user | Changed by Mefamex (2026-12-12: "şimdilik hepsi ingilizce olsun"); a language option comes later, see `TODO.md` |
| 2026-12-09 | V8 max_retries | Keep name; semantic same-network L7 recovery; `+2` removed; failover threshold `max_retries`; Bash→Go map; probe count corrected to 4 (3 in example) | Consistency | Changed by Mefamex (2026-12-12: "B (ama ileride yaparız. bugün yapmayalım ...)"): implemented 2026-12-24 as `max_recovery_attempts` (`WIFISENTINEL_MAX_RECOVERY_ATTEMPTS`) with `max_retries` kept as compatible alias |
| 2026-12-09 | V9 .env | `.env.example` removed; no `.env`; no secrets | No secrets | Confirmed by Mefamex (2026-12-12: "tamam") |
| 2026-12-09 | V10 NerveDispatch | `plugin.yaml` + `status` + `paths` + actions; HTTP endpoints NerveDispatch's | Scope | Confirmed, later (Mefamex, 2026-12-12: "nerveDİspatch'e şimdilik dokunmayalım. biz wifiSentiel tamamen bittiğinde bakarız"); it must be able to read the state and control wifiSentinel |
| 2026-12-09 | V11 portal | Portal-marked: no `connect`/`disconnect_connect`/`reconnect_device`/`cycle_radio`/`disconnect`; at most one `renew_dhcp` per cooldown; failover to *other* network only if enabled + candidate + source-portal rules; waiting otherwise | H1 safety | Confirmed by Mefamex (2026-12-12: "6) A"); leaving a login page is now a separate setting, off by default |
| 2026-12-09 | V12 refactor | Drop `cmd/wifisentinel/commands/`; `internal/cli`; keep + simplify `internal/logx` + `logger_test.go` | Modularity | Confirmed by Mefamex (2026-12-12: "tamam") |
| 2026-12-09 | Naming E3 | "WiFi Sentinel"; `wifisentinel`; `github.com/Mefamex/wifisentinel`; clone URL lowercase; `adaptor`→`adapter`; UA `wifisentinel/<version>`; `WIFISENTINEL_*`; local dir `wifiSentinel` | Consistency | Confirmed by Mefamex (2026-12-24) |
| 2026-12-09 | Logx D3 | `logx.New`→`*slog.Logger`+`io.Closer`; no `Logger.Log`/`LogWithFields`; `LogLevel`/`ParseLevel` (planned `LevelVar`); single `Tail`; `Redactor` | Simplify | Confirmed by Mefamex (2026-12-24) |
| 2026-12-09 | SafeSSID H8 | escape+truncate+quote; `slog.LogValuer`; safe `status`; `untrusted_fields`; invalid UTF-8 + controls escaped; export per-export salt; no raw SSID without SafeSSID | Injection + privacy | Confirmed by Mefamex (2026-12-24: A, security first) |
| 2026-12-09 | Helper H3 | argv list; no shell; `exec.CommandContext` 5s; 64 KiB; JSON `state`; `connected` re-probe; `disconnected` unknown; GSB `locked`,`portal_rejected_credentials`,`login_failed`,`captcha_required`,`portal_login_needed`,`login_in_progress`,`connected`,`disconnected`; no substring; only portal states; throttled | Safety + compat | Confirmed by Mefamex (2026-12-24: A) |
| 2026-12-09 | Failback H4 | require failover+failback + visible + not cooldown + stable + min wait + not user-stuck; failed attempt cooldown primary | Protect backup | Confirmed by Mefamex (2026-12-24: A) |
| 2026-12-09 | Candidate H5 | `SelectCandidate`; exclude current + excluded + metered + `metered_ssids` + cooldown + invisible (if known); rank `priority`+OS+name | Hotspot safety | Changed by Mefamex (2026-12-24): confirm A + rank RSSI before alphabetical name (added to `docs/TODO.md`) |
| 2026-12-09 | Portal H1 + rate | `portalNetworks` 24h; `portal_ssids`; `max_actions_per_hour`=6; `max_radio_cycles_per_hour`=2; slow retry doubling cap 4h; reminders 10m; cooldown checks everywhere | No loops | Confirmed by Mefamex (2026-12-24: A) |
| 2026-12-09 | Persistence H10 | `runtime.json` contract + `machine.json`; cooldowns + portal + slow retry + counters | Restart safe | Confirmed by Mefamex (2026-12-24: A, keep separate) |
| 2026-12-09 | J1 update | check-only; 24h; healthy-only; `update_check_enabled`; silent failure; `update`,`version --check`; no self-update; future self-update requires SHA-256 vs `checksums.txt` over HTTPS before touching; recorded in NOTES | Freshness | Changed by Mefamex (2026-12-24: 1C+2C+3A+4A): `auto_update_enabled` default `true` (opt-out); GitHub HTTPS + `ErrUseLastResponse` + `checksums.txt` SHA-256 first → comprehensive built-in `wifisentinel self-test` (single binary, isolated temp, read-only) → graceful `run --replace` handoff while `Healthy` with terminal notice → `.old` backup + auto-rollback (60-120s) + failed-version blacklist; tracked in `docs/TODO.md` |

---

## 3. Deferred

- **Windows netsh localization** - English+Turkish; consider WLAN API.
- **macOS SSID reading** - reduced L3/L7 mode; full needs signed app + location.

---

## 4. Decided Gate

- **platform-order:** Linux verified; Windows/macOS experimental; no remote without approval → `docs/ASKED/platform-order.md`
- **replace-run:** explicit `run --replace`; last-run-wins; gracefully replace current `run`; shipped launchers rewired; plain `run` rejects; no hard kill; no restart-in-place; implemented (PR #8) → `docs/ASKED/replace-run.md`
- **owner-review (2026-12-12):** 11 answers from Mefamex → `docs/ASKED/owner-review.md`
- **failover, logs, reconnect timing (2026-12-12):** S3, S9, S10 above; current behaviour in `docs/features/failover.md`, `logging.md`, `recovery-ladder.md`
- **cli-naming:** `run` + hidden aliases (V5 above)
- **portal-safety:** no disruptive portal recovery; renew_dhcp <=1/cooldown (V11 above, `docs/features/portal-grace.md`)
- **log-safety:** SafeSSID + redaction + untrusted + no secrets (`docs/features/log-export.md`)
- **terminal-output (2026-12-23):** short lines for people and a live status line; the log files stay complete → `docs/ASKED/terminal-output.md`
- **no-autostart (2026-12-23):** never a service, never started at login, no command for it → `docs/ASKED/no-autostart.md`
- **chosen-network (2026-12-23):** with `ssid` set, a network the user joined is kept → `docs/ASKED/chosen-network.md`
- **dns-failure (2026-12-23):** broken DNS with working Wi-Fi: log only, do not touch the Wi-Fi; implemented (PR #26) → `docs/ASKED/dns-failure.md`
- **agent-decisions-review (2026-12-24):** all 9 remaining `2026-12-09` agent decisions reviewed (`Naming E3`–`J1 update`, zero `Pending`); RSSI ranking and J1 self-update tracked in `docs/TODO.md` → `docs/ASKED/agent-decisions-review.md`
- **update-check:** check-only today; `J1 update` revised 2026-12-24 for SHA-256 + built-in `self-test` auto-update (`docs/ASKED/agent-decisions-review.md`, `docs/NOTES.md`)
