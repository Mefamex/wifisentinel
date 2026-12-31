# run-control

> **What It Does:** `run`, `once`, `stop` and `run --replace`: one running instance per user, started by the user.  
> **Status:** Active  
> **Private notes:** No  
> **Last verified:** 2026-12-31, v0.12.4  
> **Verification command:** `go test ./internal/lockfile/ -count=1`

## 1. Invariants (DO NOT)
- Never a service, never started at login.
- Never hard-kill the running instance.
- Plain `run` never takes over: it exits with code 4.

## 2. How It Works
1. `run` takes a lock file and writes the instance data next to it, before it asks the system about the adapter, and listens for `stop` from then on.
2. `run --replace` and `stop` write a stop request for that instance and wait up to 15 s for the lock.
3. The running instance sees the request, saves its state (rate limits included) and exits. `stop` also stops a new version that takes over after an update.
4. `once` does one check and repair and exits; it takes the same lock.
5. Ctrl+C, SIGTERM and closing the terminal (SIGHUP, unless started with `nohup`) stop it the same way.

## 3. Settings
None.

## 4. Limits and Gotchas
- Exit codes: 0 ok, 1 error, 2 usage, 3 offline with no target, 4 already running, 5 permission, 6 nothing to stop.
- A running instance does not reload the config: use `run --replace`.

## 5. How to Test
Run the verification command above.

## 6. Related Files
- `internal/lockfile/` - lock, replace, stop
- `internal/cli/run.go`, `internal/cli/stop.go`
- `launchers/` - double-click starters (`run --replace`)

## 7. Links
- **Decisions:** [replace-run](../ASKED/replace-run.md), [no-autostart](../ASKED/no-autostart.md)
