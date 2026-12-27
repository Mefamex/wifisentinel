# logging

> **What It Does:** Records what the daemon saw, what it decided, what it did and why, in two log files per day and as short lines in the terminal.  
> **Status:** Active  
> **Private notes:** No  
> **Last verified:** 2026-12-24, commit `75cd9ec`  
> **Verification command:** `go test ./internal/flow ./internal/logx -run 'Decision|Log|Detail|Outage|Healthy|Diagnos|Heartbeat|Signal|Unclean|Redactor|Daily|Prune|Console' -count=1`

---

## 1. Invariants (DO NOT)
- Never log a raw SSID: use `logx.SafeSSID`. New forms must also be masked by `logs export` (see [log-export](./log-export.md)).
- Every value on the screen goes through `clean` (`console.go`): a network name can contain terminal control codes.
- `OK` on the screen means a check saw it working. A finished recovery step is `INFO`.
- Never log passwords, tokens or full portal URLs; only the redirect host.
- Never log an unchanged decision at `info` or above on every poll. A real log from v0.1.2 had 1463 of 1503 lines saying "internet reachable".

---

## 2. How It Works
`wifisentinel open [config|logs|state|export]` opens that location with the system handler.

- `wifisentinel logs` shows the newest lines; `--tail N` sets how many; `--json` returns a JSON array with network names and addresses always masked.
- `internal/flow/decisionlog.go` logs each state decision. Warnings and recovery steps carry the evidence: `reason`, `l2`, `l3`, `l7`, `l7_detail`, `rssi_dbm`.
- An unchanged decision without an action is shown once, then again every 10 minutes with `repeated=N`; repeats in between are `debug`.
- Each recovery step ends with `recovery action done` or `recovery action failed`, with `kind`, `reason` and `took`.
- `network in use` appears when the network changes, with `previous_network`.
- `recovered: internet reachable` carries `offline_for`, counted from the first failed check.
- `still running` appears once an hour with `checks`, `failed_checks`, `outages` and `rssi_min_dbm`, so a silent log means the program was not running.
- `the computer was asleep` explains a gap in the log. Sleep is a pause that lasted more than 10 seconds longer than planned; a clock change looks the same.
- `previous run did not stop cleanly` appears at start when the last snapshot still says `running: true` (crash, kill, power loss).
- `weak Wi-Fi signal` appears once when the signal falls to `rssi_warn_dbm`, at most every 10 minutes; `Wi-Fi signal is good again` follows when it is 5 dB better.
- The detailed file shows `network`, `rssi_dbm`, `check_ms` and the stages of the check (`lookup_ms`, `dns_ms`, `tcp_ms`, `tls_ms`, `first_byte_ms`) for every check, with the number and duration of the commands. See "Diagnostic records" below.
- `internal/logx/daily.go` writes two files per local day: `wifisentinel-YYYY-MM-DD.log` (`log_level`) and `wifisentinel-debug-YYYY-MM-DD.log` (every check). With `log_level: debug` there is only the first one.
- `internal/logx/console.go` shows the same events (`log_level`) in the terminal as short sentences. It leaves out version, layers and other `key=value` data; those stay in the files. On a real terminal the last line shows the live state and is rewritten on every check, fed by the debug records of the quiet checks. `NO_COLOR` turns colors off; piped output has no colors and no live line. With `log_json` a piped output stays JSON.
- A file above `log_max_bytes` continues as `...YYYY-MM-DD.2.log`.
- When all log files together exceed `log_max_total_bytes` or `log_max_files`, the oldest are deleted. Only exact name matches are deleted, never other files in the folder, and never the newest file of each kind.
- `logs` reads back across days; `logs --detail` shows the detailed file.

### Diagnostic records (detailed file only)
Written at `logx.LevelDetail`, shown as `DEBUG`. The main log and the terminal never get them; with `log_level: debug` the main file is the detailed one.

| Message | Shows |
| :--- | :--- |
| `internet check` | one failed probe URL: `failed_stage`, `error`, duration of each stage, `status`, `rule` (why it counts as a login page), `redirect_host` |
| `name lookup` | the lookup before the probe URLs |
| `probable cause` | `cause`, `meaning` and the evidence: `gateway`, `network_dns` (server from DHCP), `system_dns`, `direct_ip` |
| `decision` | state before and after, counters (`offline=2->3`), action, reason, wait |
| `command` | external command, duration, exit code, bounded error text |
| `incident opened` / `incident closed` | first failed check, and the first good one with `duration`, `failed_checks`, `causes` |

- All records between the two incident lines carry `incident=YYYYMMDD-HHMMSS`, also the ones that the main log shows without it.
- The extra tests (`internal/diag`) run only after a failed check on a connection with an address, in parallel, for at most 2.5 seconds, before the decision. The state machine never sees their result.
- `cause` is `network_dns`, `system_dns`, `dns` (whose DNS is not known), `no_internet`, `no_route`, `gateway_unreachable`, `nothing_answers`, `login_page`, `check_only` (the extra tests worked), `no_link`, `no_ip`, `no_device` or `unknown`. A silent gateway alone is never taken as a dead one.
- A command that only reads is written when its result is new in this incident or it took 2 seconds or more; other runs are counted in `commands`. A command that changes the network is always written.
- `source` is `folder/file.go:line(function)`; for a command it is the adapter function.

---

## 3. Settings and Environment Variables
`rssi_warn_dbm`, `log_level` (`debug` shows every check), `log_path`, `log_max_bytes`, `log_max_total_bytes` (50 MiB), `log_max_files` (60), `log_json`. `WIFISENTINEL_RSSI_WARN_DBM`, `WIFISENTINEL_LOG_*`.

---

## 4. Limits and Gotchas
- `log_path` gives the base name; the date is added to it.
- Files from v0.2.0 and older (`wifisentinel.log`, `.1` ...) are still read and are the first to be deleted.

---

## 5. How to Test
The verification command above; live: `wifisentinel run`, then `wifisentinel logs`.

---

## 6. Related Files
- `internal/flow/decisionlog.go`, `internal/flow/daemon.go` - what is logged
- `internal/flow/detail.go`, `internal/diag/`, `internal/probe/stages.go`, `internal/wifi/cmdlog.go` - diagnostic records
- `internal/logx/logger.go`, `detail.go`, `daily.go` - format and files
- `internal/logx/console.go`, `ansi_*.go` - terminal output

---

## 7. Links
- **Decisions:** [history-2026-12](../ASKED/history-2026-12.md) S9, [terminal-output](../ASKED/terminal-output.md)
- **History:** `docs/TODO.DONE.md`
