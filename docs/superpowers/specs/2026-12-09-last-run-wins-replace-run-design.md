# Replace Run - Last-Run-Wins Single Instance

> **Status:** Proposed target design; **not implemented yet.**  
> **Date:** 2026-12-09  
> **Feature id:** `replace-run`  
> **Scope:** CLI, daemon lifecycle, cross-platform locking, shipped launchers, release packaging, documentation, tests.  
> **Decision record:** [`docs/ASKED/replace-run.md`](../../ASKED/replace-run.md)

This document is the implementation checklist for changing the current *single instance + reject second run* behavior into *single instance + last-run-wins replacement*. It deliberately distinguishes **currently verified repo behavior** from **required target behavior**. Do not mark anything implemented until code + tests + verification prove it.

---

## 1. Goal

**Guarantee that at most one wifisentinel daemon is running for the same user and resolved instance paths at any moment, and make a newly launched replacement run take over from the currently running wifisentinel `run`, stopping the older process gracefully.**

The trigger must not require an end user to find or click a separate `restart` command. A shipped double-click starter must invoke replacement automatically.

### Short version

```text
old wifisentinel run
       +
new wifisentinel run --replace
       ↓
old receives stop request
old finishes cancellation + restoration + state saving
old releases lock
new acquires lock
old exits
new is the only sentinel
last run wins
```

### Required outcomes

1. **No overlap.** Two `run` processes must never perform recovery or network-changing checks concurrently under the same `paths.LockFile`.
2. **Last-run-wins.** Among supported replacement invocations, the newly launched instance is the instance left running; serialized replacement order decides concurrent replacement order unless stricter invocation-time ordering is explicitly implemented and tested.
3. **Graceful replacement.** Stop old through cancellation, not hard kill. Existing shutdown paths must run: cancelled-cycle restoration, runtime/machine persistence, lock release, logger close.
4. **One user-facing starter.** Main app remains `wifisentinel` / `wifisentinel.exe`. Ship a separate double-click launcher; no raw `.exe` wrapper is needed if the shipped `.cmd`, `.command`, or `.desktop` starter already provides it.
5. **No restart hunting.** The shipped launcher calls replacement itself.
6. **Fail closed.** If old cannot be stopped and lock released, new must not start. If safety cannot be verified, prefer no replacement over two sentinels.

---

## 2. Purpose

Currently, accidental duplicate starts are rejected; users must manually find and stop the older process. The requested UX is *run again → current runner is replaced by this run*, while preserving wifisentinel's safety model.

The feature changes **which instance owns the lock**, not Wi-Fi policy. It must not loosen recovery safety, add network actions, add hard process killing, or change `wifisentinel once`, `probe`, `status`, `update`, `settings`, or ordinary `wifisentinel run` unless separately approved.

---

## 3. Current State (verified in repo)

### CLI and locking

- `cmd/wifisentinel/main.go` calls `cli.Main`.
- `internal/cli/cli.go` dispatches `run` / `daemon` → `cmdRun(..., once=false)`, `once` → `cmdRun(..., once=true)`.
- `cmdRun` resolves per-user `contract.Paths`, loads config, creates logger, creates cancellable `runCtx`, calls `flow.RunDaemon`.
- `cmdRun` receives forwarded `rest` args but does not currently read `--replace`.
- **Currently `wifisentinel run --replace` would start ordinary `run`, silently ignoring `--replace`; it would not reject the flag.** `wifisentinel replace` would reject as unknown command; shipped `help` exposes no `--replace`.
- `runCtx` is `signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)`.
- `RunDaemon` currently calls `lockfile.Acquire(opts.Paths.LockFile)`.
- If lock acquisition returns `lockfile.ErrLocked`, `RunDaemon` returns `ErrAlreadyRunning`.
- CLI maps `ErrAlreadyRunning` to `ExitAlreadyRunning` (`4`) and says another instance is already running; it does not stop the old process.
- `TestDaemonSingleInstance`, `ExitAlreadyRunning`, README exit-code `4`, `docs/ASK.md` S6/V6, and `docs/NOTES.md` currently reflect reject-not-replace.
- No `restart`, `wifisentinel replace`, `wifisentinel stop`, `takeover`, process kill, replacement handoff, or implemented `run --replace` exists; currently unknown `wifisentinel replace` rejects, but unknown `run --replace` flag is ignored.

### Lock implementations

`paths.LockFile` is per resolved OS user/application instance; it is not a global lock across users or machines.

**Unix (`lock_unix.go`, `linux`, `darwin`, `freebsd`, `netbsd`, `openbsd`, `solaris`, `aix`, `dragonfly`):**

- lock file is opened create/read-write `0600`
- `syscall.Flock(LOCK_EX|LOCK_NB)`
- `ErrLocked` maps `EWOULDBLOCK` / `EAGAIN`
- lock file contents store PID + `\n`, but acquisition does not rely on file existence alone
- `Close` unlocks + closes; file remains; a stale PID in file is not itself proof that process holds lock
- after acquiring, PID contents are truncated + rewritten

**Windows (`lock_windows.go`):**

- `syscall.CreateFile(..., shareMode=0, OPEN_ALWAYS, ...)`
- second open normally fails `ERROR_SHARING_VIOLATION`; `ERROR_ACCESS_DENIED` is also mapped to `ErrLocked`
- PID contents are written, but cannot reliably be read by another process while lock file has no sharing
- `Close` closes handle; no process kill exists
- stale file contents alone do not establish a lock; acquisition failure establishes contention, not necessarily which process owns it

**Fallback (`lock_other.go`, platforms not listed above):**

- atomic `O_CREATE|O_EXCL` lock-file creation
- PID contents stored
- `Close` removes lock file
- a stale lock file can block acquisition; replacement must not delete it unless ownership/lock state is proven safe
- replacement targeting must not depend on reading PID from the lock file

### Shutdown and restoration

`RunDaemon` holds `defer lock.Close()`. All return paths reached after acquisition release lock only after in-loop work. Runtime + machine persistence uses atomic snapshots.

On context cancellation:

- while sleeping: `saveRuntime(..., "stopped")`, log stopped, return
- while recovery actions: cancellation error path checks `ctx.Err()`, `saveRuntime(..., "cancelled")`, return
- `rec.Executor.cycleRadioAndConnect`: if `ctx.Err() != nil`, uses a separate 10s `context.Background()` timeout + `EnsureRadioOn`; restoration failure is logged, not guaranteed
- other cancelled OS/network operations cannot always be rolled back; shutdown restores what existing code can restore, not transactional Wi-Fi state
- `CycleRadio`, `Connect`, DHCP, disconnect/reconnect, power-save, or already-issued OS changes may have side effects; cancellation is not proof that no Wi-Fi change happened

### Persistence that can survive replacement

`machine.json` persists `PersistedState`, including:

- state + restored previous/portal/slow-retry/failback fields
- `Cooldowns`
- `PortalNetworks`
- `LastRenewPortal`
- `SlowRetryMul`
- `PortalUntil`, `PortalExtended`, `LastSSID`, `ConnectedAt`
- `Offline`, `L3Fails`, `L7Recover`, `ConnectFails`, `ConsecutiveOK`
- `LastRecovery`, `LastSlowRetry`, `LastFailback`

`runtime.json` receives latest `contract.Snapshot`. On acquiring lock, new `RunDaemon` restores `machine.json` if readable. Because new can only acquire lock after old `saveRuntime` + `lock.Close`, old must not write runtime/machine after releasing lock.

### What replacement does **not** inherently preserve

- `lastUpdateCheck`, `lastKeepalive`, `lastPortalReminder`, `cycles`
- in-memory `profiles`, `visible`, `candidate`, current probe result
- **`rec.RateLimiter` history**: `max_actions_per_hour`, `max_radio_cycles_per_hour`; `opts.Rate` is nil in production `cmdRun`, `rec.New` creates fresh in-memory limiter
- `lastUpdateCheck` inner cache is separate from `internal/update.Check` on-disk cache; `update.Check(..., force=false, ...)` can still avoid network if disk cache is fresh
- old process environment/config is not inherited by new; new uses currently invoked environment + `WIFISENTINEL_CONFIG`
- original working directory, original exe path, original argv, original env for **restart-in-place**; currently no metadata stores them

### Shipped launchers

- Windows `launchers/windows/wifisentinel.cmd` → `"%~dp0wifisentinel.exe" run`; `pause`
- macOS `launchers/darwin/wifisentinel.command` → `./wifisentinel run`; `read`; executable
- Linux `launchers/linux/wifisentinel-launcher.sh` → `exec "$D/wifisentinel" run`; executable
- Linux `launchers/linux/wifisentinel.desktop` → `wifisentinel-launcher.sh`; `Terminal=true`
- Launchers `cd` to app/launcher directory; app config/state locations are per-user, not inferred from working directory.
- No-args raw `wifisentinel` currently shows read-only `cmdShortSummary`; on Windows `pauseBeforeClose` can wait for Enter. Replacement target does **not** change no-args.

### Packaging + release

Two packaging paths share launcher sources:

1. `make dist` / `make release` → `tools/build` → six targets → `dist/`, `checksums.txt`, launchers + docs
2. `.goreleaser.yaml` → same launcher files; local `goreleaser check` + `goreleaser release --snapshot`; **repo `.github/workflows/release.yml` runs `goreleaser release --clean` on `v*` tags / `workflow_dispatch`, `contents: write`, which can publish remotely.** Local checks + snapshots don't publish; all local + remote releases require approval. Repo Make targets are local-only.

Relevant `Makefile` facts:

- `dist` creates `dist/`; **does not clean it**
- `release` runs `verify` + `dist`; **does not clean `dist`**
- `clean` removes `dist`, `build`, `out`, root `wifisentinel`, `wifisentinel.exe`, `coverage.out`, `cover.out`, `logs/*.log`, `__pycache__`; it does not clean Go module/build cache; broader than just `dist`
- `VERSION ?= git describe...`; explicit `VERSION=vX.Y.Z` / `VERSION=X.Y.Z` can override
- `tools/build` accepts `-version`, `-commit`, `-date`, `-out`; strips leading `v`; writes `checksums.txt` only for artifacts created in current run; **does not remove old artifacts**
- `dist/` is gitignored generated output; `make dist` doesn't clean; stale artifacts can remain. At initial inspection it contained old `wifisentinel_0.1.1_*`, old `wifisentinel-*`, `checksums.txt`; generated `dist/` contents were removed in this workspace, but a release must re-inventory before rebuilding.

Repo safety rules prohibit unapproved `git push`, tagging, release deletion, force push, `sudo`, `pkexec`, `doas`, destructive cleanup. User approval for local `dist` cleanup must not be misread as approval for remote release.

---

## 4. Chosen Target Design

### 4.1 CLI compatibility + flag

Add **`wifisentinel run --replace`**.

- Plain `wifisentinel run` retains current `ErrAlreadyRunning` + exit `4`; it does **not** stop an existing instance.
- `wifisentinel run --replace` means **stop currently running wifisentinel `run`, then start this invocation**.
- `wifisentinel run --replace` when no instance exists simply starts.
- `wifisentinel run --replace` when lock has stale contents proceeds only if acquisition can succeed safely; never kill a PID merely because it appears in a file.
- `wifisentinel once` remains `Once=true`, single cycle, no replace unless separately implemented + tested.
- `wifisentinel run --replace` does not replace a `once`, `probe`, `update`, `settings`, or other non-daemon process because those do not own this lock.
- `wifisentinel run --replace` cannot replace an older wifisentinel version/process that does not implement the stop request; fail closed unless separately authorized force takeover exists.
- No `restart` command and no `wifisentinel-start` *in addition* to shipped launcher unless preserving plain `run` while shipping both start modes is explicitly required.

### 4.2 Shipped launcher

Reuse shipped per-OS launchers; no raw `.exe` wrapper.

**Proposed implementation change, not currently active:**

```text
Windows:  "%~dp0wifisentinel.exe" run  →  "%~dp0wifisentinel.exe" run --replace
macOS:    ./wifisentinel run           →  ./wifisentinel run --replace
Linux:    "$D/wifisentinel" run        →  "$D/wifisentinel" run --replace
```

The actual currently shipped lines use `"%~dp0wifisentinel.exe" run`, `./wifisentinel run`, and `exec "$D/wifisentinel" run`; preserve formatting + CRLF + executable modes when editing.

- Keep `pause`, `read`, `Terminal=true`, `Kapatmak için Enter`, `chmod +x`, SmartScreen/Gatekeeper notes.
- Launcher must open visible terminal/console; user must see active logs + `stopped` + `started`/replace output.
- Launcher uses app directory only for locating exe; not as a promise to change app's per-user config location.
- Launcher name remains `wifisentinel.cmd`, `wifisentinel.command`, `wifisentinel.desktop`. Add `wifisentinel-start.*` only if requirement changes to *extra starter in addition to `wifisentinel.cmd`*.
- Keep package inclusion in both `tools/build` + `.goreleaser.yaml`; no new release file needed if rewiring existing launcher.
- Do not change raw no-args `wifisentinel` / `wifisentinel.exe` as part of this feature.

### 4.3 Instance identity + stop request

Do **not** implement naive PID kill.

Each acquired run receives unique `instanceID`. A readable sibling metadata file can store:

```json
{
  "instance_id": "...",
  "pid": 123,
  "exe": "wifisentinel",
  "started_at": "2026-12-09T00:00:00Z"
}
```

Candidate paths:

- `paths.LockFile + ".meta"`
- `paths.LockFile + ".stop"`
- `paths.LockFile + ".replace"`

**Stop request**, atomically created in `paths.LockFile + ".stop"` or platform local IPC equivalent:

```json
{
  "request_id": "...",
  "target_instance_id": "...",
  "requester_pid": 123,
  "requested_at": "2026-12-09T00:00:00Z"
}
```

Required properties:

- request contains no secrets; file mode `0600`; atomic temp-file + rename when files are used
- request is untrusted data; never eval, shell, kill arbitrary PID, choose arbitrary process name, or follow unsafe links
- match `target_instance_id == current_instance_id`; ignore stale, malformed, unrelated, already-satisfied, or wrong-instance requests
- replace process records `request_id`; only removes request if currently present request ID matches its own
- stop request does not itself grant permission to run; final `lockfile.Acquire` is authoritative
- watcher uses bounded poll or local IPC; no busy loop; no sleep-based correctness; no network

### 4.4 Cross-platform stop + handoff protocol

All steps are required; no OS-specific shortcut may permit overlap.

1. **Baseline.** Build + full tests on clean tree. Capture current `git diff`; do not overwrite unrelated work.
2. **Replace claim.** If `--replace`, acquire separate `replace` serialization lock, e.g. `paths.LockFile + ".replace"`. Fail closed if it cannot be acquired. Do not recursively replace a replace.
3. **Snapshot.** Re-read instance metadata + current lock state after acquiring replace claim. This avoids acting on stale target.
4. **No existing instance.** If lock can be acquired immediately, remove only this invocation's stale stop request; run normally; release replace claim.
5. **Existing instance.** If lock is held and `target_instance_id` + verified target are available, create matching stop request. If target cannot be verified, return error; **do not kill**.
6. **Old observes.** Matching currently running instance cancels only its `runCtx`. It does not call `os.Exit`; deferred cleanup still runs. Its watcher stops.
7. **Old shutdown.** Cancellation takes existing shutdown path. `RunDaemon` completes cancellation restoration, saves runtime/machine, returns; deferred `lock.Close` releases lock. `cmdRun` closes logger only after `RunDaemon` returns. No stop request itself may bypass `defer`.
8. **Wait bounded.** Replacement waits for lock release + matching instance metadata clear + any in-progress action/restoration to finish. Retry `Acquire`; never `flock` break, remove Unix lock while locked, delete Windows exclusive lock, terminate process, or start new in parallel. Stop timeout → remove only own request if still matching → return error → leave existing process status honest; do not hard kill.
9. **Recheck.** Just before acquiring, recheck `target_instance_id`, lock state, request ownership, concurrent replace ordering. If lock now belongs to someone else, either let serialization order apply or return `ErrAlreadyRunning`; never kill wrong instance.
10. **Acquire atomically.** Final authority remains `lockfile.Acquire`. `ErrLocked` means no start. No time gap that permits two holders.
11. **Restore + run.** Only after acquiring lock, new `RunDaemon` reads persisted machine + starts probes/recovery. No actions from new before old lock release.
12. **Release replace claim.** Replacement serialization lock is separate from run lock. Release after handoff completes, not held for whole new run, unless *serialized concurrent replacement* semantic explicitly chooses to hold it; final run lock still prevents overlap.
13. **Stop request cleanup.** Replace process removes only own matching request after acquiring or failing. Old process must tolerate request disappearing after it cancels. Stale request cannot cancel a later instance with different `instanceID`.

### 4.5 Concurrent invocation semantic

**Minimum guarantee:** no two instances. **Target guarantee:** last-run-wins among `run --replace` invocations in serialized replace order.

Concurrent tests must distinguish:

- two concurrent replace processes + one old instance
- two concurrent replace processes + no old instance
- replace + ordinary `run`
- replace + `once`
- stale request + newly acquired instance
- process A receives stop after already stopped; process B currently holds lock
- two stop requests for same target; only matching request ID/instance cancels
- timeout vs eventual old shutdown; late old lock release cannot override already-acquired new instance
- ordering is not inferred from file mtime or wall-clock launch time unless explicitly implemented

**Honest limitation:** current repo has no launch timestamp/order protocol. If “last run” means exact wall-clock last invocation under arbitrarily concurrent starts, implement explicit monotonic generation/request ordering. Serializing on `.replace` defines **replace-claim order**, not proof of actual process launch order. Sequential re-runs satisfy last-run-wins without extra timestamps.

### 4.6 Location + process identity

- `contract.Resolve` per-user `ConfigFile`, `StateDir`, `LogDir`, `LockFile`; `WIFISENTINEL_CONFIG` can override config file.
- Linux lock uses `$XDG_RUNTIME_DIR/wifisentinel.lock`, else `${XDG_STATE_HOME:-~/.local/state}/wifisentinel/wifisentinel.lock`.
- Windows lock `%LOCALAPPDATA%\wifisentinel\wifisentinel.lock`.
- macOS lock `~/Library/Application Support/wifisentinel/wifisentinel.lock`.
- Same OS account + same resolved `LockFile` required. Different users, containers, home dirs, `LOCALAPPDATA`, `XDG_RUNTIME_DIR`, `XDG_STATE_HOME`, `WIFISENTINEL_CONFIG`, or working directory can point at separate locks/config; `WIFISENTINEL_CONFIG` alone does not isolate lock.
- **“en son run edildiği yerde”** means last invocation replaces current process; **not restart-in-place original location**. Original cwd/exe/args/env are not restored. If original launch directory restart is required, add saved restart metadata + relaunch supervisor + explicit design; do not pretend current app tracks it.

### 4.7 Safety invariants (DO NOT)

1. Never allow two holders of same `LockFile`, including during replacement.
2. Never use silent hard kill (`SIGKILL`, `Process.Kill`, `TerminateProcess`, `taskkill /F`, `pkill`, `killall`, `nmcli` reset, radio reset) as shortcut.
3. Never kill by PID read from untrusted lock/request contents without verified process identity + user + exe + instance ID + PID-reuse protection.
4. Never kill unrelated process, second user, other app, other working directory instance sharing no lock, `once`, `probe`, `update`, `settings`, or older process unless separately explicitly authorized.
5. Never bypass cancellation restoration, `saveRuntime`, `machine.json`, atomic runtime write, lock release, logger close.
6. Never let cancelled old process issue new recovery actions after replacement stops it; test already-issued action cancellation honestly.
7. Never start new before old stopped + lock released + cancellation restoration attempted.
8. Never discard persisted cooldowns, portal state, slow retry, failback, machine state unless separately authorized.
9. Never claim restoration guaranteed if existing best-effort `EnsureRadioOn` can fail; report failure honestly.
10. Never claim concurrent **wall-clock last run wins** unless tested; minimum tested claim is serialized replace order + no overlap.
11. Never claim hourly rate-limit safety across restart unless verified. **Repeated replacement currently would reset in-memory `RateLimiter`; implement persistence/handoff or explicitly accept + test safety relaxation. Do not silently call it preserved.**
12. Never silently change plain `run`, `once`, no-args, exit-code `4`, single-instance tests, or shipped launcher `run`→`replace` scope without updating contract docs + tests.
13. Never expose secrets in stop request, logs, release notes, tests, scratch docs; no SSID leakage outside `SafeSSID`.
14. Never leave temporary scratch files in repo/release. Desktop scratch must be deleted.

### 4.8 Rate-limit + restart safety question

A graceful restart resets `rec.RateLimiter`. Repeated `run --replace` could otherwise let users reset per-hour disruptive-action budgets. Since wifisentinel explicitly promises `max_actions_per_hour`, `max_radio_cycles_per_hour`, implementation must choose + test one:

- persist rate-limit history across replace/restart; or
- transfer in-memory limiter state from old to new (only after graceful stop); or
- explicitly scope `replace` to operator-requested restart and document reset; or
- reject replace when rate-limit state cannot be preserved.

**Recommendation:** preserve safety across replace; at minimum add tests before claiming no safety regression. This is an open implementation requirement, not currently verified behavior.

---

## 5. Explicit Implementation Steps

### Phase 0 - Freeze current + recheck docs

- [ ] Confirm working tree; identify user changes; touch only feature-required files.
- [ ] Re-read current `README.md`, `README.tr.md`, `CHANGELOG.md`, `docs/ASK.md`, `docs/ASKED`, `docs/TODO`, `docs/NOTES`, `docs/STRUCTURE`, `docs/features`, release docs.
- [ ] Re-read `internal/cli/cli.go`, `internal/cli/run.go`, `internal/cli/help.go`, `internal/flow/daemon.go`, `internal/flow/daemon_test.go`, `internal/lockfile/*`, `internal/recover/recover.go`, `internal/contract/paths.go`, `internal/state/persist.go`.
- [ ] Re-read `launchers/windows/wifisentinel.cmd`, `launchers/darwin/wifisentinel.command`, `launchers/linux/*`, `Makefile`, `tools/build`, `.goreleaser.yaml`.
- [ ] Confirm no other lock acquisition or daemon entry point bypasses `RunDaemon`.
- [ ] Confirm no pre-existing `replace`, `restart`, stop, PID kill helper can be safely reused.
- [ ] Confirm `docs/ASK.md` S6 + V6 history; append revision, do not erase answered history.
- [ ] Mark this spec **Implemented** only after implementation + verification, not before.

### Phase 1 - Write failing tests first

- [ ] CLI parsing test `run --replace`.
- [ ] `RunDaemon` non-replace already-running test retained unchanged.
- [ ] Replace no-existing test.
- [ ] Replace existing test old `instanceID` stops; lock released; new acquired; old cannot write after new acquisition.
- [ ] Replace timeout test no force kill + no second start.
- [ ] Replace stale request test wrong/missing `target_instance_id` + `request_id` ignored.
- [ ] Replace wrong-instance test matching request cannot cancel newly acquired different `instanceID`.
- [ ] Concurrent replace test serialized; no overlap; document actual ordering guarantee.
- [ ] Simultaneous ordinary run + replace test.
- [ ] Concurrent replace + `once` test.
- [ ] Cancellation test matching `replace` uses same `runCtx`, not `os.Exit`.
- [ ] Restoration test `CycleRadio` in progress; `EnsureRadioOn` called; restoration failure reported.
- [ ] Recovery in progress test no duplicate action + no new action after replacement cancellation.
- [ ] `machine.json` + `runtime.json` ordering test old final write before old unlock; new reads old final persisted state after acquiring.
- [ ] Rate-limit test chosen across replacement semantic.
- [ ] State test in-memory reset + persisted restore accurate; `update.Check` disk cache + `lastUpdateCheck` reset accurate.
- [ ] Process test verified identity + stale PID + PID reuse + permissions + wrong user + wrong process.
- [ ] Platform test Windows lock unreadable + `ERROR_SHARING_VIOLATION` + `ERROR_ACCESS_DENIED`; Unix `EWOULDBLOCK` + `EAGAIN`; stale contents.
- [ ] Fallback `lock_other` stale lock test if supported.
- [ ] Context test external SIGINT/SIGTERM + replace request both; no deadlock; lock released.
- [ ] Help test `wifisentinel help run` + `wifisentinel help` exposes `--replace`.
- [ ] Launcher test Windows `.cmd`, macOS `.command`, Linux shell syntax + calls `run --replace`; CRLF + executable checks.
- [ ] Release test shipped `wifisentinel.cmd`, `wifisentinel.command`, `wifisentinel.desktop`, launcher shell include `run --replace`; no extra artifact required.
- [ ] Docs test no stale claims “launchers call `run`”, “no replace”, “already running only”, wrong checksum file, no old `dist`.

### Phase 2 - Minimal implementation

- [ ] Add `replace` parsing in `cmdRun`, only for `wifisentinel run`; `dispatch` alias `--daemon` inherits rest safely.
- [ ] Keep `RunDaemon` `ErrAlreadyRunning` for ordinary path; implement replacement at correct layer after `cmdRun` resolves `paths`, before/around `RunDaemon` lock acquisition, not inside recovery.
- [ ] Prefer reusable `internal/lockfile` replace support over CLI shelling out to `kill`, `taskkill`, `pkill`, or `restart`.
- [ ] Add `instanceID` + matching stop request + optional verified metadata; safe cleanup on `Close`.
- [ ] Add stop watcher wired to cancel old `runCtx`, separate from `signal.NotifyContext` `stop`; `defer` ordering checked.
- [ ] Send cancellation, wait, acquire, retry with bounded timeout; fail closed.
- [ ] Serialize concurrent replacement + define last-run-wins ordering.
- [ ] Preserve/reset state accurately; no accidental `machine.json` overwrite by old after new acquisition.
- [ ] Preserve rate-limit safety across replacement per chosen tested design.
- [ ] Add no new recovery logic.
- [ ] Add no hard-kill fallback.
- [ ] Do not change Wi-Fi adapter recovery except tests proving cancellation already works.
- [ ] Keep context cancellation `saveRuntime` + lock release + radio restoration + logger close ordering.

### Phase 3 - Launcher + packaging

- [ ] Change shipped `wifisentinel.cmd`, `wifisentinel.command`, `wifisentinel-launcher.sh`: `run` → `run --replace`.
- [ ] Confirm `wifisentinel.desktop` invokes changed shell launcher; no direct `run` elsewhere in shipped launchers.
- [ ] Keep main app + starter as two files; raw `.exe` no-args remains read-only unless separately approved.
- [ ] Keep starter visible terminal + final `pause` / `read`.
- [ ] Confirm `tools/build` + `.goreleaser.yaml` package changed launchers in every OS artifact.
- [ ] Confirm no duplicate `wifisentinel-start` artifact.
- [ ] Confirm `.gitattributes` `.cmd` CRLF, shell LF + executable; `.command` executable.
- [ ] Run shell syntax checks + Windows/macOS/Linux packaging inspection + real double-click verification where hardware/OS available.

### Phase 4 - Documentation (this phase + post-code re-update)

**Pre-implementation docs created here:**

- this spec
- [`docs/ASKED/replace-run.md`](../../ASKED/replace-run.md)
- `docs/ASK.md` S7 + decided gate + revision note preserving S6
- `docs/TODO.md` pending feature checklist
- `docs/NOTES.md` verified current state + planned constraints + rate-limit caveat
- `docs/STRUCTURE.md` spec location

**Update again only after implementation:**

- [ ] `README.md`: `wifisentinel run`, `run --replace`, single instance **last-run-wins**, plain run vs replace, launcher `run --replace`, already running exit `4` scope, shutdown + persistence accuracy, separate starter + platform instructions, no claim restart-in-place, safety + rate-limit note, `dist` release accuracy if touched.
- [ ] `README.tr.md`: Turkish parity; same commands + semantic; heading count preserved; Turkish launcher wording preserved; no stale `run`-only launcher claims.
- [ ] `internal/cli/help.go`, `docs/STRUCTURE`, `docs/features` if actual CLI help/feature index changes.
- [ ] `CHANGELOG.md`: user-facing **Replace Run**; `run --replace`; launcher change; scope plain run unchanged; safety/rate-limit + reset effects; verification summary; no claim remote release.
- [ ] `docs/ASKED/replace-run.md`: mark Active + link implementation verification; preserve history; supersede conflicting S6/V6 only if actual scope changes.
- [ ] `docs/ASK.md`: move answered temporary questions out; mark S7 implemented only with verification; update V6/V? accurately.
- [ ] `docs/TODO.md`: remove completed pending item; `docs/TODO.DONE.md`: prepend verification commands + real output summary; don't leave verified duplicate.
- [ ] `docs/NOTES.md`: append `Revision:` instead of erasing old note; record actual chosen protocol, concurrency proof, rate-limit outcome, platform verification + limitations.
- [ ] `docs/STRUCTURE.md`: actual files/folders changed.
- [ ] `packaging/systemd`, `plugin.yaml`, `docs` launcher references: check whether `run` must remain plain for service or `run --replace` must not conflict with systemd `Restart=on-failure`.
- [ ] `docs/standards/PRE_PUSH_CHECKLIST.md`: verification + docs sweep + clean `dist` + release gate if actual project checklist updated.
- [ ] Run `scripts/check.sh`, link checks, `grep` contradictions, `git diff`, full verification.
- [ ] Remove all temporary scratch + failed artifacts; leave no test data, request files, locks, logs, `.local`, or release leftovers.

### Phase 5 - Verification

Run from repo root, **all must exit 0**; don't paste unverified output:

```bash
gofmt -l internal                         # prints nothing
go vet ./...
GOOS=windows go vet ./...
GOOS=darwin go vet ./...
go test -race -count=1 ./internal/flow ./internal/cli ./internal/lockfile ./internal/recover
go test -race -count=1 ./...
go test -count=1 ./...
make check
make verify
```

If `internal/lockfile` tests are added, include them; if not created, run `go test -race -count=1 ./internal/flow ./internal/cli` separately but still full `go test -race -count=1 ./...`. Required existing verification floor:

```bash
gofmt -l internal
go vet ./...
GOOS=windows go vet ./...
GOOS=darwin go vet ./...
go test -race -count=1 ./internal/flow ./internal/cli
go test -count=1 ./...
```

**Feature-specific verification:**

- unit + integration + race + `-count=1`
- `go test -count=20` concurrency test for flaky takeover
- concurrent replace `-race`
- real second process, not just in-process mutex
- real shipped launcher double-click per OS if available
- Windows + macOS + Linux builds; real-device testing honestly marked experimental if unavailable
- no network-dependent test; process test uses local test hook + temp lock dir; no Wi-Fi test destructive without explicit safe setup
- no test reads/leaks secrets; no test kills unrelated process; test PIDs verified test-owned
- no test relies on `time.Sleep` for correctness; bounded polling + test barriers/channels; timeout only safety bound
- test total remains reasonable; replacement test has explicit stop timeout but happy path uses event completion

### Phase 6 - Multi-perspective recheck

Re-read final diff + spec + docs + launchers + tests + actual outputs from these viewpoints. Fix findings or record honest open limitation; don't claim complete otherwise.

1. **User / UX:** double-click `wifisentinel-start` wording must match actual shipped `wifisentinel.cmd/.command/.desktop`; separate `wifisentinel-start` only if shipped; visible active output; no restart hunt; plain `run`; first-run; no connection; already running; cancellation; timeout; last run wins; accidental second click; “did my old run stop?”; “is my recovery already in progress?”; “which process remains?”; “where does config live?”; “does my working directory matter?”; “does rate limit reset?”; no misleading `restart` instructions.
2. **Safety:** no concurrent recovery; no hard kill; no wrong-process kill; no stale request; no lock break; no overlap during race; cancellation restoration; already-issued OS side effects; rate-limit reset; lock scope; permissions; fail closed; hard-to-undo Wi-Fi actions; in-place restart not assumed; no replacement-path hidden `kill`, `taskkill`, `pkill`, `killall`, `os.Exit`, `SIGKILL`. Normal `cmd/wifisentinel/main.go` uses `os.Exit(cli.Main(...))`; requirement means **no `os.Exit` shortcut inside replacement/shutdown handling**, not no process `os.Exit` at `main`.
3. **Concurrency:** process race; concurrent replace; concurrent ordinary run; stale request; request ownership; token matching; PID reuse; process identity; ordering; stop timeout; eventual shutdown after timeout; lock acquisition atomicity; no lost runtime update; no wrong instance cancelled; no restart churn; concurrent stop + external signal; stop while action running; stop during sleep; stop during portal/failover; context cancellation; cleanup idempotent; no goroutine leak.
4. **Shutdown + restoration:** `defer lock.Close`; return ordering; logger close; `saveRuntime`; `machine.json`; atomic runtime; `EnsureRadioOn`; cancellation `restoreCtx`; other adapter cancellation; stop reason; no writes after release; process exit codes; external SIGINT/SIGTERM + replace both; `Once`.
5. **Persistence + state machine:** restored fields accurate; no reset silently; `lastUpdateCheck`, keepalive, reminder, profile cache reset; rate limit; `internal/update` disk cache; cooldown; portal; slow retry; failback; `machine.json` read timing; runtime snapshot `Running`, `LastError`, `stopped`, `cancelled`; `saveRuntime` called on replace. Persisted `runtime.json` `running` value is not authoritative on read: `cmdStatus` recomputes output `Running` from `lockfile.IsLocked`. `saveRuntime` calls `BuildSnapshot(..., running=true, ...)`; it does not write final `Running=false`. Cancellation `LastError` / `last_error` is `stopped` while sleeping + `cancelled` during recovery; `saveRuntime` ordering + final `machine.json` restore verified.
6. **CLI compatibility:** `run`, `run --replace`, `daemon`, `once`, `--daemon`, `--once`, `--help`, `help run`, no-args, unknown `replace` scope, args order, `hasFlag`, `args` vs `rest`, `Once`, `MaxLoops`, `ErrAlreadyRunning`, `ErrNoConnection`, `ExitAlreadyRunning`, `ExitUsage`, output streams; no rename.
7. **Configuration + paths:** per-user lock; `WIFISENTINEL_CONFIG`; `XDG_*`; `LOCALAPPDATA`; `HOME`; `working directory`; config reload; old vs new env; old process not receiving new env; stop/meta path safe location + cleanup; `paths.EnsureDirs`; permissions; no secrets.
8. **Cross-platform:** Windows `CreateFile` sharing + `ERROR_SHARING_VIOLATION` + `ERROR_ACCESS_DENIED`, PID reading blocked, `os.Interrupt`, no SIGTERM guarantee, console `pause`, `.cmd` CRLF, `wifisentinel.exe`, `CREATE_NEW_CONSOLE` not needed, antivirus/SmartScreen; Unix `Flock`, stale PID + lock file, `EWOULDBLOCK`, `EAGAIN`, SIGINT/SIGTERM, `.command`, shell quoting; Linux `.desktop`, `Terminal=true`, `%k`, `wifisentinel-launcher.sh`, `XDG_RUNTIME_DIR`, executable; macOS `.command`, Finder, `networksetup`, `read`, `xattr`, Gatekeeper; `lock_other`; Windows/macOS experimental until real test.
9. **Packaging + release:** `tools/build`, `.goreleaser`, launchers shipped in every artifact, docs shipped, `checksums.txt`, version, `VERSION`, `make clean`, `make dist`, `make release`, `make verify`, no stale `dist`, no old `checksums`, no `0.1.1`, no `wifisentinel_*`, no `wifisentinel-*` old files, no root binary accidentally released, archive inspection, sha256 checksums, reproducibility where claimed, no remote.
10. **Tests:** test cannot pass by killing test runner; only kill test-owned process; no flaky sleeps; no tests on actual Wi-Fi unless safe; no network; mocks; test old + new process; `-race`; Windows + Unix tests build; `GOOS` vet; `go test` all; test `gofmt`; test output tails; no fake green; existing `TestDaemonSingleInstance` semantic preserved for plain run.
11. **Scope / honesty:** only requested last-run-wins replace + separate starter; no raw `.exe` if shipped `.cmd` suffices; no auto-replace plain `run`; no `restart-in-place`; no process manager; no service; no hard kill; no self-update; no no-args change; no unrelated refactor; no rename; no docs claims not verified; currently shipped vs proposed clearly marked; after-code doc update still required.
12. **Rollback:** if replacement cannot stop old, return error leaving old running if possible; don't start new; if already requested stop but old fails restoration, don't kill; preserve `machine.json`; failed replace leaves stale request removed only if owned; lock remains valid; concurrent replace serialization releases `.replace`; no partial launcher package; revert doc + launcher + CLI + lockfile together; no remote cleanup.

### Phase 7 - Clean release + clean `dist` (only after implementation + verification + explicit release approval)

Version: choose SemVer. `run --replace` + launcher capability is **minor**; recommendation `v0.2.0` unless release policy says patch. Confirm current version `v0.1.1`, `CHANGELOG`, `buildinfo`, tags before choosing; no tag created in docs-only phase.

1. [ ] Re-run full verification + `make check` + docs links + leak checks + git diff; no unrelated working-tree changes.
2. [ ] Update `CHANGELOG`, README + Turkish, docs current-state, release notes honestly; mark verified only with real commands + output.
3. [ ] Confirm `dist/` is generated + gitignored + not tracked. Do not release old artifacts.
4. [ ] Inventory `dist/`. Known stale items at design time include `wifisentinel_0.1.1_darwin_amd64.tar.gz`, `wifisentinel_0.1.1_darwin_arm64.tar.gz`, `wifisentinel_0.1.1_linux_amd64.tar.gz`, `wifisentinel_0.1.1_linux_arm64.tar.gz`, `wifisentinel_0.1.1_windows_amd64.zip`, `wifisentinel_0.1.1_windows_arm64.zip`, `wifisentinel-darwin-amd64`, `wifisentinel-linux-amd64`, `wifisentinel-windows-amd64.exe`, `checksums.txt`.
5. [ ] **Clean `dist/` completely**, removing only generated artifacts (old `wifisentinel_0.1.1_*`, `wifisentinel_*`, `wifisentinel-*`, `checksums.txt`, failed partials). `dist/` contains no tracked source. Do not remove anything outside `dist/`. `make clean` is broader; targeted `dist` cleanup is preferred.
6. [ ] Build exactly one new versioned release set. Choose one packager; repo `make release` uses `tools/build`, not `.goreleaser`, unless release policy explicitly chooses Goreleaser.

   ```bash
   # Example only after confirming clean checkout + version + approval:
   VERSION=v0.2.0 make release
   # or: make verify && make dist VERSION=v0.2.0
   ```

   `tools/build` strips leading `v`. `VERSION` + `COMMIT` + `DATE` should reflect final commit. If `.goreleaser` is used instead, confirm it does not read stale `dist`.
7. [ ] Confirm exactly six artifacts + `checksums.txt`, no old versions:

   ```text
   wifisentinel_<version>_linux_amd64.tar.gz
   wifisentinel_<version>_linux_arm64.tar.gz
   wifisentinel_<version>_windows_amd64.zip
   wifisentinel_<version>_windows_arm64.zip
   wifisentinel_<version>_darwin_amd64.tar.gz
   wifisentinel_<version>_darwin_arm64.tar.gz
   checksums.txt
   ```

8. [ ] `checksums.txt` contains **six lines**, one checksum per artifact; `checksums.txt` itself is not listed. No old lines; filenames match exactly `filepath.Base`. Sorted.
9. [ ] Verify checksums against generated files; inspect archive contents; verify launcher inside each OS calls `run --replace`; verify no `run`-only launcher; verify shipped docs match `run --replace`; verify no scratch/temp/local/private files; verify binary version output reports release version.
10. [ ] Smoke test in a temporary safe directory + isolated per-user paths where possible: `version`, `help`, no-args read-only, `paths`, `status`, `once`, `run`, second `run` rejects, `run --replace` replaces, shipped launcher replacement, `Ctrl+C`, no orphan process, no stale lock/request, `checksums`. Only run real Wi-Fi recovery in explicitly safe environment.
11. [ ] Confirm `dist/` contains only current release + `checksums.txt`. Keep `dist/` clean afterward; no old artifacts.
12. [ ] **No `git commit`, `git push`, tag, GitHub release, release upload, remote release deletion, force push, or remote publish unless explicitly approved.** Creating local artifacts is not remote release. User’s “new release” authorization must not override repo approval rules.

---

## 6. Test Matrix

### CLI + process

| Scenario | Required result |
| :--- | :--- |
| no lock + `run` | starts normally |
| no lock + `run --replace` | starts normally; stale own request ignored/removed safely |
| locked + `run` | `ErrAlreadyRunning`; old keeps running; no stop request created |
| locked + `run --replace` | matching old receives stop; old releases; new starts; old exits |
| locked + `run --replace` stop timeout | error; no hard kill; no second start; no wrong request removal |
| locked + `run --replace` cannot verify target | error; no kill; no unrelated stop request |
| locked + `run --replace` cannot read PID | still work only through verified cooperative stop; never kill |
| stale lock file + no lock holder | acquire if OS/fallback safe; no PID kill; no blind delete |
| stale stop request | ignored/removed only when ownership safe; cannot cancel current `instanceID` |
| stale metadata | not trusted; rewritten only after lock acquired |
| PID reuse | cannot kill reused PID; instance ID mismatch |
| wrong PID/exe/user | cannot kill; error |
| concurrent replace × N + old | serialized; only one remains; no overlap; ordering tested precisely |
| concurrent replace × N + none | serialized; one winner; no overlap; ordering tested precisely |
| concurrent replace + run | no overlap; document which mode wins under tested ordering |
| replace + `once` | no overlap; `once` doesn't receive replace unless implemented; no wrong cancel |
| external SIGINT/SIGTERM + replace | shutdown once; cancellation idempotent; lock released |
| old version process | fail closed; no hard kill |
| permissions | error; no force; no kill; no lock break |
| `Once` | single-cycle semantics unchanged |
| `ErrNoConnection` | unchanged daemon retry / once behavior; replace doesn't imply no Wi-Fi kill |
| process crash | lock released by OS or stale-safe acquisition; stale request cannot hit new instance; state restore safe |

### Shutdown + recovery

- idle sleep replacement
- healthy replacement
- recovering replacement
- `ActionRenewDHCP` in progress
- `ActionConnect` in progress
- `ActionDisconnectConnect` in progress
- `ActionReconnectDevice` in progress
- `ActionCycleRadio` in progress + `EnsureRadioOn`
- `ActionFailover` in progress
- `ActionSlowRetry` / keepalive / portal reminder
- cancelled action returns error + `ctx.Err()`
- cancelled action returns nil
- action checks cancelled `ctx` + returns success after side effect
- `EnsureRadioOn` success + failure
- `saveRuntime` success + failure; `SavePersisted` success + failure
- `lock.Close` success + failure
- logger close
- no actions scheduled after cancel
- no duplicate recovery on new start
- no double restore
- `machine.json` restored + not clobbered
- `runtime.json` old stopped + new started ordering
- cooldowns + portal + slow retry + failback restoration
- rate limits chosen across restart test
- context cancellation before `RunDaemon`, during `resolveDevice`, during `DisablePowerSave`, during probe, during actions, during `saveRuntime`, during sleep

### Launcher

- Windows `.cmd` contents `"%~dp0wifisentinel.exe" run --replace`, `pause`, `chcp`, `cd /d`, `%~dp0`, CRLF
- macOS `.command` contents `./wifisentinel run --replace`, `read`, executable
- Linux shell `exec "$D/wifisentinel" run --replace`, executable
- Linux `.desktop` calls `wifisentinel-launcher.sh`, `Terminal=true`
- output visible + active
- no accidental `wifisentinel restart`
- no accidental plain `wifisentinel run`
- release `tools/build` + `.goreleaser` package files
- real double-click sequential + rapid repeated + already running + old process stop + cancellation restoration + locating exe + spaces in directory names + working directory independence + no accidental console/process self-kill issue

### Platform

- Windows + Linux + macOS `go vet`; tests where available
- Windows actual second process + console close + `os.Interrupt` + `Ctrl+C` + `Ctrl+Break`; console window double-click; `CreateFile` sharing + access denied; reading lock PID not required; `.cmd` CRLF
- Unix actual second process + SIGINT + SIGTERM; `Flock` + stale PID + stale file; `XDG_RUNTIME_DIR`; `.command`, `.desktop`, `chmod +x`
- `GOOS=windows go vet`, `GOOS=darwin go vet`; honest no real-device verification if unavailable

---

## 7. Multi-Perspective Review Questions

Answer each before implementation + again after. “No” or “unknown” blocks a verified-complete claim; record accepted limitation honestly.

1. Is at-most-one-holder true at **every instant**, including stop/start gap, not just eventually?
2. Is lock acquisition still atomic? Did replacement ever delete or bypass lock?
3. Is old process **fully shut down** or merely asked to stop? What if stop request read fails?
4. Can old process write after new lock acquisition? What test proves no?
5. Can old cancellation restoration still run after new starts? What test proves ordering?
6. Can new start before `EnsureRadioOn`, final `saveRuntime`, `lock.Close`?
7. Is cancellation restoration best-effort or guaranteed? Docs must say.
8. Can an already-issued network/OS action happen concurrently with new? What cannot be rolled back?
9. Can stop request cancel wrong instance? What token checks `instanceID` + `requestID`?
10. Can PID kill ever hit reused/unrelated PID? No kill is preferred; what verifies identity if any?
11. Can stale stop request stop a future instance? What matching + cleanup prevents?
12. Can concurrent replace processes stop each other unintentionally? What serialization + ordering test applies?
13. Is “last run wins” proven for sequential + concurrent cases or only sequential? What honest claim is supported?
14. Does last run replace **currently running instance** or also merely last-run *location*? Current design says currently running instance; no restart-in-place.
15. What if old ignores request because it is on older version? Fail closed; no kill.
16. What if old hangs inside recovery? Stop timeout; no force kill; no second; tell user.
17. What if old already received external stop? Proceed only when lock is actually free; no request sent to new wrong target.
18. What if lock exists but no process holds it? Stale-safe acquire; don't kill; `lock_other` stale concern explicit.
19. What if stop request remains after old stops? Only remove if request ID matches; wrong instance ignores.
20. What if two requests exist? Atomic replace serialization; token checks; only matching target + request affects old; last serialized replace eventually proceeds.
21. What if new receives `replace` while old is itself `replace`? Replace-lock + `instanceID` checks; no restart churn; test.
22. What if user rapidly double-clicks? Same as concurrent replace; no overlap; ordering not claimed beyond tested serialization.
23. What if user runs plain `run` while replace pending? Final acquisition + serialization decide; no overlap; don't claim last run wins for plain run.
24. What if `wifisentinel once` runs while `run` active? `ErrAlreadyRunning`; no stop; no replace for `once`.
25. What if other user/process uses separate lock/config? Can't replace; no cross-user kill.
26. What if process runs from different directory? Location irrelevant for per-user paths unless env changes lock; verify.
27. What if new process has different config? Old stops; new reads its own current config; not inherited; document.
28. What if new process has different environment? New process uses new env; old isn't restarted with new env; document.
29. What if original launch directory is what user means by “en son run edildiği yerde”? Current design replaces process, not restart-in-place original directory; separate design needed.
30. What if requested behavior actually means auto replace for **every** `run`, not only shipped launcher? Scope conflict; don't silently pick. Implementation must confirm.
31. What if “separate exe” means raw `.exe` no-args must start `run --replace`? Scope conflict; current recommendation rewires shipped starter + preserves no-args; confirm.
32. What if separate `wifisentinel-start` is required in addition to shipped launcher? Packaging + name test; don't assume `.cmd`, `.command`, or `.desktop` satisfies a request for both shipped launcher + extra `wifisentinel-start`. Current repo already has separate starter from main app; shipped name on Windows is `wifisentinel.cmd`.
33. What if no terminal visible on `.desktop`? `Terminal=true`; verify.
34. What if user wants hidden background start not terminal? Conflict; current design says visible terminal.
35. What if old process has in-memory rate limits? Replacement resets; test/preserve or document; safety cannot be assumed.
36. What if old process has persisted cooldowns? Restore; don't reset; test.
37. What if old process saved malformed machine JSON? Log + fresh restore currently; replacement must not erase user data unless current `SavePersisted` eventually overwrites; test.
38. What if `machine.json` read after lock acquired but old final write failed? Old still can stop; new reads last valid; report `LastError`.
39. What if `saveRuntime` in old receives `ctx` cancelled? `saveRuntime` doesn't take ctx; saves; test.
40. What if `lock.Close` fails? Old returns? Currently `defer lock.Close()` return value ignored; can new acquire? If close failed, timeout + no overlap; don't start. Report.
41. What if stop request write fails? Return error; old keeps running; no start.
42. What if stop request remove fails? New can run only if lock acquired + request targets old `instanceID`; wrong-instance ignore protects new; replace reports cleanup error honestly; no wrong removal.
43. What if metadata write fails on old startup? Ordinary run can still run, but replace targeting can't verify; replace fails closed; test.
44. What if metadata remove fails on old close? No wrong instance cancel if token checked; report; stale cleanup safe.
45. What if Windows can't read PID? Stop file `instanceID` from sibling metadata avoids needing lock file reading; test.
46. What if Windows `ERROR_ACCESS_DENIED` means locked vs permissions? Currently maps to `ErrLocked`; replacement cannot infer target; fail closed + honest permission error; don't kill.
47. What if Unix lock file has stale PID? Lock not held check; no kill; acquire + rewrite.
48. What if `lock_other` stale file exists? Can't acquire; no blind remove; document platform limitation + safe recovery.
49. What if stop timeout > old shutdown eventually? New didn't start; old may release; next replace can run; no automatic late takeover.
50. What if `ctx` passed to `cmdRun` already cancelled? Replacement should not create stop request or kill; return; no start.
51. What if replacement request `RequestedAt` in future/stale? Use monotonic request ID + target; don't trust wall-clock for safety; concurrent ordering explicit.
52. What if system clock changes? Don't rely solely on timestamp; process ordering + atomic lock + token.
53. What if logs expose request data? No secrets; `SafeSSID`; log `instanceID`/`requestID`, not env; no raw PID privacy issue but don't claim secret.
54. What if stop request file symlink/permission attack? Per-user `0600`, atomic rename, verify directory + file type, don't follow untrusted; no eval.
55. What if attacker can write per-user lock dir? No safety guarantee; verify dir perms `0600`/`0700`, no kill; no secrets.
56. What if `replace` accidentally triggers destructive Wi-Fi recovery before restoration finishes? Only after lock + state restore; cancellation already issued can't be recalled; test.
57. What if old cancellation chooses `ActionCycleRadio` in progress but `EnsureRadioOn` timeout? New can start after lock release even restoration failed; lock release doesn't equal radio restored! Requirement only no two sentinels, but safety needs report; test actual radio state + no assumption.
58. What if new `DisablePowerSave`, probe, or recovery starts while old `EnsureRadioOn` restoration context still running after `RunDaemon` returned? Old `cycleRadioAndConnect` awaits restore; `defer lock.Close` runs after `Execute` returns; check. Don't assume separate background restoration.
59. What if recovery `Execute` spawned goroutine not awaited? Verify adapter command cancellation + no background OS command; test no old action after release.
60. What if `stop` command/file name conflicts with `wifisentinel stop`? No `stop` command currently; avoid adding.
61. What if `restart` naming conflicts systemd `Restart=on-failure`? `run --replace`, not `restart`; check packaging.
62. What if docs say `make clean` would delete `dist` + root binary; recommend targeted `dist` cleanup not broad clean.
63. What if `make release` verification uses dirty git `VERSION=git describe --dirty`? Explicit `VERSION`, clean commit recommended; don't claim reproducible if dirty.
64. What if old `dist` artifacts remain? `make dist` doesn't clean; explicitly inventory + remove generated + rebuild; checksums only six current.
65. What if `checksums.txt` count is misstated? Correct six lines, not seven; `checksums.txt` not checksummed itself.
66. What if `.goreleaser` uses `checksums.txt`, repo `tools/build` uses `checksums.txt`; don't confuse `docs/STRUCTURE` old `checksums.txt` mismatch with actual.
67. What if `.goreleaser` packaging + `make release` both run into `dist`? Clean + choose one packager.
68. What if repo check `scripts/check.sh` finds broken links in this spec? Run; fix.
69. What if README heading counts differ between EN/TR? Add matching headings in both or avoid README heading changes.
70. What if docs claim currently implemented when only planned? Keep status explicit; re-update after code.
71. What if user wants docs only now? No Go files changed in this phase; previous working-tree Go changes are not to be reverted unless in scope; verify `git diff`.
72. What if reminder automation duplicates this task after completion? Check automation list before create; don't create duplicate; delete/retain reminder honestly; temp scratch removed.
73. What if release creation requires network/push? No remote unless explicitly approved; local artifacts only unless authorized.
74. What if no GoReleaser/Goreleaser installed? Repo backlog says optional; use `make release` or report limitation; don't claim.
75. What if test can't run cross-platform real device? Report exactly; cross-vet != real testing.

---

## 8. Failure Modes + Rollback

### Replacement cannot verify target
Return error. Old remains running. Remove only this invocation's partial request/metadata; don't kill.

### Old cannot stop
Return timeout + process name + lock path + what was requested + what was checked; don't print secrets. Don't start new. Don't hard kill. Suggest user stop old manually or `wifisentinel status`; `run` without replace will report `ErrAlreadyRunning`; don't invent `wifisentinel stop` unless implemented.

### Old stops but restoration failed
Stop old + lock release can allow new; that satisfies no overlap, not restoration guarantee. Surface `EnsureRadioOn` / shutdown errors + `machine.json` / `runtime.json` errors. No claim full rollback. Keep honest output.

### New cannot acquire lock after old released
Return `ErrAlreadyRunning` or precise replacement error. Do not kill newly acquired other instance. If another replace wins serialized ordering, last-run-wins ordering test determines result; no overlap.

### Concurrent replace timeout/failure
Release `.replace`; remove only own `.stop`; don't cancel unrelated request; don't kill current holder unless currently created matching stop request for it and serialization still permits; no process kill.

### Stale state / request
Ignore stale stop only when token/instance mismatch. Recover lock only when OS/fallback acquisition safe. Never erase `machine.json`, `runtime.json`, config, logs as “cleanup”. Failed partial release artifacts can be removed + rebuild; no old artifacts.

### Partial implementation rollback
Revert CLI + lockfile + cancellation watcher + launcher + packaging + docs together. Preserve existing plain `run` reject + `TestDaemonSingleInstance`. No migration required if no persistent new format committed; if metadata/request files added, make reads tolerant + cleanup stale. No remote history rewriting.

---

## 9. Accepted / Open Limitations

- **Graceful cannot always roll back side effects.** Best-effort cancellation + `EnsureRadioOn`, not transactional Wi-Fi.
- **No hard-kill takeover.** A hung/old-version/uncooperative process can't be replaced safely; fail closed.
- **Rate limiter currently resets.** Unless Phase 2 implements preservation, replacement resets per-hour safety budgets. Not acceptable to silently claim preservation; either implement + test or document explicitly + get approval.
- **Concurrent wall-clock ordering.** Serialized replace order can be tested; exact invocation wall-clock last-run ordering needs separate generation protocol.
- **Real-device testing.** Cross-vet + mocks don't prove Windows/macOS/Linux Wi-Fi recovery; repo marks Windows/macOS experimental until tested.
- **Release remote.** Local `dist` release doesn't mean GitHub Release/tag/push; explicit approval + verification needed.
- **No restart-in-place.** Original cwd/exe/args/env not preserved; newly invoked process uses current invocation.
- **Scope not silently expanded.** Raw `.exe` no-args, plain `run`, `once`, no-args `cmdShortSummary`, global kill, cross-user replacement, hard kill fallback, auto update, separate `wifisentinel-start`, `restart` command remain out unless separately chosen.
- **Current repo baseline.** This doc records source inspection; no code for `replace-run` has been added or verified. Previous working-tree changes in this repo are separate and must not be reverted.

---

## 10. Pre-Implementation Review Record

### Source-read verification

Verified by reading current repo source/docs:

- no existing replace/restart/stop command or lockfile handoff
- lockfile PID + Unix `Flock` + Windows exclusive + fallback `O_EXCL`
- `RunDaemon` cancellation + shutdown + lock order
- `rec.Executor` cancellation restore `EnsureRadioOn`
- `machine.json` `PersistedState`, atomic `runtime.json`
- in-memory `RateLimiter`, persisted fields corrected accurately
- per-user `contract.Resolve`
- shipped `.cmd`, `.command`, `.desktop`, Linux sh + shell snippets
- `tools/build`, `.goreleaser`, `Makefile`, checksums + packaging; `make dist` doesn't clean
- current `dist` stale artifacts inventory
- `docs/ASK.md` S6/V6; S6 already chooses read-only no-args + launchers call `run`, not replace
- docs + README + Turkish + changelog contradictions sweep targets
- repo `docs/TODO` safety + verification rules
- current daemon update check in working tree unrelated + untouched

### Scratch

Temporary review scratch is outside repo on the user's Desktop. Delete it when this documentation review is complete. No scratch file may enter `dist`, `git`, `CHANGELOG`, or release archives.

### Multi-perspective recheck requirement

Before calling docs complete, re-read this spec, linked decision, README currently-shipped vs proposed wording, launchers (unchanged currently), release section, tests, verification output, `git diff`, `git status`, all Markdown links, and contradictions. Re-read after implementation again; docs-only `not implemented` status then must change to actual verified state.
