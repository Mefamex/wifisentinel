# failover

> **What It Does:** Switches to a safe backup saved network when target is portal-blocked/exhausted/unavailable; returns to the primary network with hysteresis. A network the user joined is kept.  
> **Status:** Experimental (Linux: verified live between two real networks; Windows and macOS not yet)  
> **Private notes:** No  
> **Last verified:** 2026-12-24, commit `9494827` (+ `feat/rssi-candidate-ranking`)  
> **Verification command:** `go test ./internal/flow ./internal/state -run 'Candidate|Backup|Retried|Return|Portal|Metered|NoIP|Chosen' -count=1`

## Invariants
- Never pick `exclude_ssids`, `metered_ssids`, currently connected, cooldown, or invisible (if scan known).
- A `metered` hotspot is never used automatically, unless it is listed in `priority` (that is the consent to use mobile data). `metered_ssids` always wins. Linux reads `connection.metered`; all systems also remember a network that was metered while it was in use.
- A profile with auto-connect off is never used, unless it is listed in `priority`.
- `failover_enabled` required (default `true` since 2026-12-12, [`history-2026-12.md`](../ASKED/history-2026-12.md) S3).
- Never leave a captive portal page unless `portal_failover_enabled` is on: the user may be logging in. Exception: a backup that failover chose itself.
- Never pull the user away from a network they chose: joining another network ends the backup mode. This holds with `ssid` set too ([decision](../ASKED/chosen-network.md)).

## When it switches
- **Link lost:** after `max_recovery_attempts` failed reconnects, even if the lost network is in cooldown.
- **No IP address:** after `offline_limit` DHCP renewals and `max_recovery_attempts` reconnect attempts; on a portal-marked network (only when `portal_failover_enabled` is on), after a DHCP renewal fails to produce an address.
- **No internet:** after the L7 ladder is exhausted.
- **Login page:** with `portal_failover_enabled`, after the grace wait. A running login extends the wait (at most 3 times, half a grace each); once `portal_blocked`, leaving waits for a running login for at most 8 checks.

## A chosen network while `ssid` is set
Every network that failover did not choose counts as chosen by the user, also one the system joined.

- Works: stay.
- No internet for `offline_limit` checks, or no address after `offline_limit` renewals: connect to `ssid` if the scan shows it and it is not in cooldown; otherwise repair the network in use.
- Portal-marked: never left for `ssid`.
- Link lost: rejoin it while the scan shows it, otherwise `ssid`.

## When it returns
Only from a backup that failover chose.

Target: `ssid`; if empty, the network failover started from (kept in `machine.json` across restarts). All must hold: `failback_enabled`, `failover_enabled`, target visible and not in cooldown, `failback_stable_polls`, `failback_min_sec`, and the hold time. Hold time doubles each time the target fails again (1x, 2x, 4x, 8x): from `cooldown_sec` after a lost link or missing IP address, from `slow_retry_sec` after missing internet. A failed return interrupts the backup, so it puts the target in cooldown and resets the hold time using `cooldown_sec` (1x..8x).

If the backup gives no IP address, none of these conditions apply: after `offline_limit` DHCP renewals it reconnects to the target.

## Selection order
`priority` (user order) → OS `autoconnect-priority` → auto-connect enabled → strongest known RSSI (known signal beats unknown) → stable name.

The `priority` list is WiFi Sentinel's own: position 1 is the first choice. `priority set|remove` edit the config file only; the computer's settings are changed only by `priority system <ssid> <value>` and `priority autoconnect <ssid> on|off` (Linux, Windows experimental; every saved profile of that network). Turning auto-connect off only keeps a network out of failover candidates (unless it is in `priority`); the network in use or used last, the target and failback still reconnect it. `priority list` prints this order (`flow.RankProfiles`, without the signal tie-break).

## Limits
- macOS does not report metered or auto-connect per saved profile, Windows not metered: list hotspots in `metered_ssids`.
- The signal of the target is not checked before returning; visibility and the growing hold time limit flapping.

## Settings
`ssid`, `offline_limit`, `max_recovery_attempts`, `slow_retry_sec`, `failover_enabled`, `portal_failover_enabled`, `failback_enabled`, `failback_stable_polls`, `failback_min_sec`, `cooldown_sec`, `exclude_ssids`, `metered_ssids`, `priority`. Environment overrides use `WIFISENTINEL_*`.

## How to Test
Run the verification command above.

## Related Files
- `internal/state/failback.go` - failback hysteresis, backup hold, metered tracking
- `internal/flow/candidate.go` - candidate selection, filtering, and RSSI tie-breaking
- `internal/wifi/signal.go` - optional `VisibleSignalScanner` interface and `nmcli`/`netsh` RSSI parsers
- `internal/state/failover_test.go`, `internal/state/chosen_test.go`, `internal/flow/candidate_test.go`, `internal/wifi/signal_test.go` - unit tests

## Links
- **Decisions:** [history-2026-12](../ASKED/history-2026-12.md) S3, [agent-decisions-review](../ASKED/agent-decisions-review.md) Candidate H5, [chosen-network](../ASKED/chosen-network.md)
- **History:** Search `docs/TODO.DONE.md` for `failover`
