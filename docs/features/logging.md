# logging

> **What It Does:** Records what the daemon saw, what it decided, what it did and why, in one rotating log file.  
> **Status:** Active  
> **Private notes:** No  
> **Last verified:** 2026-12-12 (v0.2.0)  
> **Verification command:** `go test ./internal/flow ./internal/logx -run 'Decision|Redactor' -count=1`

---

## 1. Invariants (DO NOT)
- Never log a raw SSID: use `logx.SafeSSID`. New forms must also be masked by `logs export` (see [log-export](./log-export.md)).
- Never log passwords, tokens or full portal URLs; only the redirect host.
- Never log an unchanged decision at `info` or above on every poll. A real log from v0.1.2 had 1463 of 1503 lines saying "internet reachable".

---

## 2. How It Works
- `internal/flow/decisionlog.go` logs each state decision. Warnings and recovery steps carry the evidence: `reason`, `l2`, `l3`, `l7`, `l7_detail`, `rssi_dbm`.
- An unchanged decision without an action is shown once, then again every 10 minutes with `repeated=N`; repeats in between are `debug`.
- Each recovery step ends with `recovery action done` or `recovery action failed`, with `kind`, `reason` and `took`.
- `still running` appears once an hour with the number of checks, so a silent log means the program was not running.
- `internal/logx` writes to the file and to the terminal, and rotates by size.

---

## 3. Settings and Environment Variables
`log_level` (`debug` shows every check), `log_path`, `log_max_bytes`, `log_json`. `WIFISENTINEL_LOG_*`.

---

## 4. Limits and Gotchas
- One file, 2 MB x 5 rotated copies, not split by day. Daily files are an open question: `docs/ASK.md` S9.

---

## 5. How to Test
The verification command above; live: `wifisentinel run`, then `wifisentinel logs`.

---

## 6. Related Files
- `internal/flow/decisionlog.go`, `internal/flow/daemon.go` - what is logged
- `internal/logx/logger.go`, `rotate.go` - format and files

---

## 7. Links
- **Decisions:** `docs/ASK.md` S9
- **History:** `docs/TODO.DONE.md`
