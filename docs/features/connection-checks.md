# connection-checks

> **What It Does:** Measures whether Wi-Fi really works: link (L2), IP address (L3), DNS and internet (L7). It only reads.  
> **Status:** Active  
> **Private notes:** No  
> **Last verified:** 2026-12-31, v0.12.4  
> **Verification command:** `go test ./internal/probe/ -count=1`

## 1. Invariants (DO NOT)
- A probe never changes the network.
- Probes never use an environment proxy: they test the direct Wi-Fi path.
- A failure of DNS alone is not a dead connection.

## 2. How It Works
`wifisentinel doctor` checks the config file and its permissions, the OS tools, the network, the single instance and (Windows) elevation. It exits 1 if a check fails and changes nothing. Without a wireless adapter the radio, address and internet checks are left out.

1. L2: the adapter reports connected / disconnected / no device / permission denied.
2. L3: an IPv4 or global IPv6 address.
3. DNS: the host of the probe URLs is resolved. If it fails, four public addresses (IPv4 and IPv6, TCP 443) are tried: reachable means `dns_only`, otherwise `dns_dead`.
4. HTTP: probe URLs are tried in order until one answers `ok` or `portal`; redirects are not followed. A redirect, 401/407/511 or unexpected 200/204 content is a login page (`portal`); other 4xx/5xx answers and a cut-off check page are `dead`. `generate_204` expects 204 and also accepts other empty 2xx answers.
5. Separately, `keepalive_sec > 0` sends a small request while healthy.

## 3. Settings
`probes`, `dns_timeout_sec`, `http_timeout_sec`, `keepalive_sec`, `interval_sec`.

## 4. Limits and Gotchas
- Real IPv6-only devices are not verified.
- Windows reports a closed UDP DNS port as a timeout.

## 5. How to Test
Run the verification command above.

## 6. Related Files
- `internal/probe/probe.go` - layers
- `internal/probe/l7.go` - HTTP classification
- `internal/probe/stages.go` - timings for the detailed log

## 7. Links
- **Decisions:** [dns-failure](../ASKED/dns-failure.md)
- **Related:** [recovery-ladder](./recovery-ladder.md)
