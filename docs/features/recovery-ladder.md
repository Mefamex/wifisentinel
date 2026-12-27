# recovery-ladder

> **What It Does:** Runs bounded, escalating recovery for disconnected or L7-dead networks, protecting portal networks + rate limits.  
> **Status:** Active  
> **Private notes:** No  
> **Last verified:** 2026-12-24, commit `c21a478` (v0.4.0)  
> **Verification command:** `go test ./internal/state/ -run 'Ladder|Recovery|Reconnect|NoIP|Grace|Cooldown|NoDevice|DNS' -count=1`

## Invariants (DO NOT)
- Never exceed `max_recovery_attempts` (legacy alias `max_retries`), `max_actions_per_hour`, `max_radio_cycles_per_hour`.
- Never run disruptive recovery on portal-marked networks.
- Never run Wi-Fi recovery or failover on a DNS-only failure (`probe.KindDNSOnly`, where DNS fails but direct IP reachability succeeds): log a DNS/VPN warning and wait (`docs/ASKED/dns-failure.md`). If direct IP reachability also fails (`probe.KindDNSDead`), run the normal L7 ladder.
- `l7_recover` resets only after L7 OK, not on DHCP/IP alone.
- Cooldown is checked in all action-producing branches except `renew_dhcp` in `onNoIP` (`l3Fails <= offline_limit`), `onBackup` recovery in `onNoIP`, and failover from `onLinkLost`/`onNoIP` (non-backup `connectionLadder` steps still check cooldown; the hourly limit always applies).
- Never act without a wireless device: each failed step would use up the hourly limit (`Observation.NoDevice`).
- Never act on the first reading without a link: the user or the OS may be switching networks (`linkGrace`).

## Lost link
The first 10 seconds belong to the user and the operating system (state `disconnected`, no action). The wait starts again after the computer sleeps. `wifisentinel once` does not wait. After that the connection ladder starts. A network that works again loses its cooldown at once.

## Manual reconnect
`wifisentinel reconnect` disconnects and reconnects `ssid`, or the current network; it exits 3 if there is no target.

## Connection ladder
Evaluated in order (`internal/state/ladder.go`):
1. `connect` (`fails == 1`)
2. `disconnect_connect` (`fails == 2`)
3. `cycle_radio` when `fails >= radio_after && fails%radio_after == 0`
4. `reconnect_device` (`fails == 3`)
5. `connect` (default retry for any other `fails` value)

With the default `radio_after: 3`, `cycle_radio` fires at `fails == 3` and shadows `reconnect_device` because it is checked before `case fails == 3` (`internal/state/ladder.go:118-121`).

## What `renew_dhcp` does
- Linux: restarts DHCP through a runtime-only `nmcli device modify` (a plain `reapply` renews nothing); does nothing while NetworkManager is still connecting; falls back to `nmcli connection up`.
- Windows: `ipconfig /renew`. macOS: `ipconfig set <device> DHCP`.

## No IP address
`renew_dhcp` up to `offline_limit` times, then the connection ladder. On a backup network the ladder targets the network failover came from. Portal-marked networks only get `renew_dhcp`, see [portal-grace](./portal-grace.md). When no IP is assigned after exhausting these steps (or after a failed DHCP renewal on a portal network with `portal_failover_enabled`), failover tries another saved network; see [failover](./failover.md) and [portal-grace](./portal-grace.md).

## L7 ladder
Starts after `offline_limit` failed checks in a row, on every kind of network. Portal-marked networks then get one `renew_dhcp` only.

1. `renew_dhcp`
2. `connect`
3. `disconnect_connect` (or `cycle_radio` when `attempt >= radio_after`; with default `radio_after: 3`, step 3 runs `cycle_radio` directly and skips `disconnect_connect`)

## Backoff
`10s → 20s → 40s → ... → max_backoff_sec`. A lost network gets `cooldown_sec` only after `max_recovery_attempts` failed reconnects, or at once when the hourly limit refuses the action ([`history-2026-12.md`](../ASKED/history-2026-12.md) S10). `l7_exhausted` slow retry doubling per network `slow_retry_sec → 2x → 4x → 8x`, cap 4h.

## Settings
`offline_limit`, `max_recovery_attempts` (legacy alias `max_retries`), `radio_after`, `max_backoff_sec`, `slow_retry_sec`, `cooldown_sec`, `max_actions_per_hour`, `max_radio_cycles_per_hour`.

## How to Test
Run the verification command above.

## Related Files
- `internal/state/ladder.go` - connection, L7, and DNS-only ladder logic, backoff, slow retry
- `internal/state/machine.go` - state transitions and `onNoIP`
- `internal/state/cooldown.go` - per-network cooldowns
- `internal/state/machine_test.go`, `internal/state/dns_only_test.go`, `internal/state/timing_test.go` - unit tests

## Links
- **Decisions:** [history-2026-12](../ASKED/history-2026-12.md) S10, [dns-failure](../ASKED/dns-failure.md)
- **History:** Search `docs/TODO.DONE.md` for `recovery-ladder`
