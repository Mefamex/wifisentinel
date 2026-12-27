# portal-grace

> **What It Does:** Waits a bounded grace period on newly connected or captive-portal networks before any recovery; never disconnects/radio-cycles a portal network.  
> **Status:** Active  
> **Private notes:** No  
> **Last verified:** 2026-12-24, commit `c21a478` (v0.4.0)  
> **Verification command:** `go test ./internal/state/ -run 'Portal|NoIP' -count=1`

## 1. Invariants (DO NOT)
- Never `disconnect`, `connect`, `reconnect_device`, `cycle_radio` while connected to a portal-marked network (a lost link is reconnected as usual).
- At most one `renew_dhcp` per cooldown period on a portal-marked network.
- Never leave a portal-marked network for `ssid` ([decision](../ASKED/chosen-network.md)).
- Never run recovery during `portal_grace`.
- Portal-marked = a login page was seen (remembered 24h) or the network is in `portal_ssids`. Helper states do not mark a network: they extend or end the grace wait, and `login_in_progress` delays leaving a blocked portal.

## 2. How It Works
1. Newly associated network or L7 `portal` → `portal_grace` + `portalUntil`.
2. During grace, no recovery; helper status can extend / accelerate / stop.
3. On expiry: per-SSID cooldown + `portal_blocked`, or `failover` if `failover_enabled` + `portal_failover_enabled` + candidate.
4. `portal_blocked` periodic reminders while a login page is really seen; L7 `ok` returns `healthy`.
5. Portal networks remembered (`portalNetworks`, 24h) + `portal_ssids`; dead L7 on portal-marked never escalates disruptively. The single `renew_dhcp` needs `offline_limit` failed checks in a row first, except when the machine is already in `portal_blocked`, where it does not wait for `offline_limit` (`internal/state/ladder.go:33`).
6. Portal-marked without an IP address: `portal_blocked` and one `renew_dhcp` per `cooldown_sec` until an address arrives (the user cannot log in without one). When `failover_enabled` and `portal_failover_enabled` are both on and a backup candidate is available, failover switches to the backup after a DHCP renewal fails to produce an address. A backup chosen by failover is not held: it is left for the first network, even with `portal_failover_enabled` off.
7. A blocked portal is not left while the helper reports `login_in_progress`, for at most 8 checks.

## 3. Settings
- `portal_grace_sec`, `portal_helper_status_cmd`, `portal_ssids`, `cooldown_sec`, `offline_limit`, `failover_enabled`, `portal_failover_enabled`

## 4. Limits and Gotchas
- Portal pages returning `dead` are safe: portal-marked can't escalate.
- `cooldown_sec: 0` means a renewal at every check while there is no address.
- Helper output must be JSON `{"state":...}`; other fields ignored.
- Randomized MAC on portal networks can drop session; disable it (see README).

## 5. How to Test
```bash
go test ./internal/state/ -run 'Portal|NoIP' -count=1 -v
```

## 6. Related Files
- `internal/state/portal.go`, `internal/state/machine.go` (`onNoIP`), `internal/flow/portal.go`, `internal/state/ladder.go`

## 7. Links
- **Decisions:** [history-2026-12](../ASKED/history-2026-12.md) V11, [chosen-network](../ASKED/chosen-network.md)
- **History:** Search `docs/TODO.DONE.md` for `portal-grace`
