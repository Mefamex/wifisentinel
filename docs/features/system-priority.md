# system-priority

> **What It Does:** Changes the computer's auto-connect priority and auto-connect on/off of a saved network, when the user types the command.  
> **Status:** Active (Linux)  
> **Private notes:** No  
> **Last verified:** 2026-12-28, v0.11.0  
> **Verification command:** `scripts/live-priority-check.sh` (Linux with NetworkManager; prints `OK`)

## 1. Invariants (DO NOT)
- Never call these from the running program: computer settings change only on request.
- Never test on a real saved network; the check script uses a temporary one.

## 2. How It Works
- `priority system <ssid> <value>` sets `connection.autoconnect-priority` of the saved profile (higher is preferred).
- `priority autoconnect <ssid> on|off` sets `connection.autoconnect` of every saved profile of that network (exact name).
- `priority list [--json]` shows both values (`priority`, `autoconnect`).

## 3. Settings
None.

## 4. Limits and Gotchas
- Windows and macOS: not supported.
- Auto-connect off does not stop a running WiFi Sentinel from reconnecting the network in use or used last, the target, or one in its own order.
- NetworkManager may ask for permission (polkit).

## 5. How to Test
Run the verification command; `go test ./internal/wifi -run Autoconnect` for the logic alone.

## 6. Related Files
- `internal/cli/run.go` (`cmdPriority`)
- `internal/wifi/adapter_linux.go`
- `scripts/live-priority-check.sh`

## 7. Links
- **Open tasks:** "Continuous Checks" in `docs/TODO.md`
- **History:** PR #50
