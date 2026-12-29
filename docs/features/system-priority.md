# system-priority

> **What It Does:** Changes the computer's auto-connect priority and auto-connect on/off of a saved network, when the user types the command.  
> **Status:** Active (Linux); Experimental (Windows, not run on a real machine)  
> **Private notes:** No  
> **Last verified:** 2026-12-28, v0.12.0  
> **Verification command:** `scripts/live-priority-check.sh` (Linux with NetworkManager; prints `OK`)

## 1. Invariants (DO NOT)
- Never call these from the running program: computer settings change only on request.
- Never test on a real saved network; the check script uses a temporary one.

## 2. How It Works
- `priority system <ssid> <value>` sets `connection.autoconnect-priority` of every saved profile of exactly that network (higher is preferred).
- `priority autoconnect <ssid> on|off` sets `connection.autoconnect` of every saved profile of that network (exact name).
- Windows: `priority system <ssid> <n>` uses `netsh wlan set profileorder` (n = place, 1 = first); `autoconnect` uses `set profileparameter connectionmode=auto|manual`. SSID and mode are read from `netsh wlan export profile` (keys stay protected, files removed at once).
- `priority list [--json]` shows both values (`priority`, higher is preferred, and `autoconnect`).

## 3. Settings
None.

## 4. Limits and Gotchas
- macOS: not supported.
- Windows: all-users and Group Policy profiles may refuse the change; if the export fails, auto-connect reads as on.
- Windows: a profile name with non-ASCII letters may not match between the two netsh outputs, so `priority list` can show it as auto-connecting.
- Windows: `priority list` shows the order as a number where higher is first, not the place you typed.
- Auto-connect off does not stop a running WiFi Sentinel from reconnecting the network in use or used last, the target, or one in its own order.
- NetworkManager may ask for permission (polkit).

## 5. How to Test
Run the verification command; `go test ./internal/wifi -run Autoconnect` for the logic alone.

## 6. Related Files
- `internal/cli/run.go` (`cmdPriority`)
- `internal/wifi/adapter_linux.go`
- `scripts/live-priority-check.sh`
- `internal/wifi/windows_profiles.go`

## 7. Links
- **Open tasks:** "Continuous Checks" in `docs/TODO.md`
- **History:** PR #50, #52
