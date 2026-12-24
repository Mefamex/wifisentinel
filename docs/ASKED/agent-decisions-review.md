# Agent Decisions Review - 2026-12-24

All 9 remaining `Pending` agent decisions from `2026-12-09` in [`docs/ASK.md`](../ASK.md) were reviewed one by one with Mefamex on `2026-12-24`.

| # | Decision | Choice | Summary / Follow-up |
| :-: | :--- | :--- | :--- |
| 1 | **Naming E3** | Confirmed | `WiFi Sentinel`, `wifisentinel`, `github.com/Mefamex/wifisentinel`, `adapter`, `WIFISENTINEL_*`. |
| 2 | **Logx D3** | Confirmed | `*slog.Logger` + `io.Closer`, no wrapper methods, single `Tail`, `Redactor`. |
| 3 | **SafeSSID H8** | Confirmed (`A`) | Security first: escape + truncate + quote, `untrusted_fields`, per-export salt. |
| 4 | **Helper H3** | Confirmed (`A`) | Argv-only (no shell), 5s timeout, 64 KiB cap, strict JSON `state` matching. |
| 5 | **Failback H4** | Confirmed (`A`) | Conservative return with growing cooldown hold; protects working backup. |
| 6 | **Candidate H5** | Changed (`A` + RSSI) | Keep exclusions and priority order, and prefer stronger known RSSI before alphabetical name when `priority`, OS rank, and auto-connect status tie. Implemented (`internal/flow/candidate.go`, `internal/wifi/signal.go`). |
| 7 | **Portal H1 + rate** | Confirmed (`A`) | `portalNetworks` 24h, `max_actions_per_hour`=6, `max_radio_cycles_per_hour`=2, `slow_retry` cap 4h, reminders 10m. |
| 8 | **Persistence H10** | Confirmed (`A`) | Keep `runtime.json` (external contract) separate from `machine.json` (internal state). |
| 9 | **J1 update** | Changed (`1C+2C+3A+4A`) | Target `auto_update_enabled` default `true` (opt-out): GitHub HTTPS + `ErrUseLastResponse` + `checksums.txt` SHA-256 first → comprehensive built-in `wifisentinel self-test` (single binary, isolated temp, read-only) → graceful `run --replace` handoff while `Healthy` with terminal notice → `.old` backup + auto-rollback (60-120s) + failed-version blacklist. Tracked in [`docs/TODO.md`](../TODO.md) and [`docs/NOTES.md`](../NOTES.md). |
