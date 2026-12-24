# log-export

> **What It Does:** Builds a redacted support bundle from the newest 7 short and 2 detailed log files; shows preview; asks confirmation (or `--yes`).  
> **Status:** Active  
> **Private notes:** No  
> **Last verified:** 2026-12-24, commit `c21a478` (v0.4.0)  
> **Verification command:** `go test ./internal/logx/ -count=1`

## Invariants
- `standard`: SSID pseudonymized `ssid_<4hex>` with per-export random salt; BSSID/MAC masked; IPv4/IPv6 masked; host/user masked; secrets `***`.
- `strict`: all network names and secrets `***`, interface names `if***`, local paths `[REDACTED_PATH]`.
- SSIDs are masked in every form they are logged in: `ssid` / `ssid_safe` / `network` keys (text and JSON) and phrases such as `connect to "X"` or `SSID 'X'`. When you log an SSID in a new form, extend `reSSID` / `reSSIDPhrase` and `TestRedactorHidesSSIDInEveryLogForm` in the same commit.
- Server names are masked in both levels: the `probe_host` / `redirect_host` fields, web addresses (path and query are dropped), `lookup X`, `redirect to host X` and certificate errors. `standard` writes `host_<4hex>`, `strict` writes `***`.
- IPv6 addresses are masked in every form, also `fe80::1%wlan0`. MAC addresses are also masked inside interface names (`wlx...`).
- Commands are logged with placeholders (`<ssid>`, `<profile>`, `<device>`, `***` for a secret). The names are in the fields `ssid_safe`, `profile_safe` and `device`, which the export masks (`device` only in `strict`). In `internal/wifi`, wrap every name with `ofSSID`, `ofProfile` or `ofDevice`; `TestCommandLinesHideNames` refuses a plain variable on every platform.
- A new diagnostic field that can hold a name or an address needs a line in `TestExportMasksDiagnosticFields` in the same commit.
- `SafeSSID` for any SSID-originated log/JSON output; invalid UTF-8 + controls escaped; truncation.
- The bundle is made from the log files. Text copied from the terminal is not redacted.
- Never put raw SSIDs, passwords, tokens, API keys, `.env`, `config.yaml`, `docs/NOTES.local.md` in output.

## Settings
`log_max_bytes`, `log_max_total_bytes`, `log_max_files`, `log_path`, `log_level`, `log_json`. `WIFISENTINEL_LOG_*`.

## Command
`wifisentinel logs export [--level standard|strict] [--yes] [--out path]`. Preview + confirmation without `--yes`. Hidden `logs --export`, `--redact-level`.

## How to Test
Run the verification command above; preview locally with `wifisentinel logs export --level standard` (without `--yes`).

## Related Files
- `internal/logx/export.go` - bundle builder and preview
- `internal/logx/redact.go` - standard/strict redaction rules
- `internal/logx/safe.go` - `SafeSSID` escaping and truncation
- `internal/logx/export_test.go`, `internal/logx/redact_ssid_test.go`, `internal/logx/safe_empty_test.go` - unit tests

## Links
- **Decisions:** [docs/ASKED/history-2026-12.md](../ASKED/history-2026-12.md) `log-safety`
- **Related:** [logging](./logging.md)
- **History:** Search `docs/TODO.DONE.md` for `log-export`
