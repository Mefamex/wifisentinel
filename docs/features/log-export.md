# log-export

> **What It Does:** Builds a redacted support bundle from the newest 7 short and 2 detailed log files; shows preview; requires `--yes`.  
> **Status:** Active  
> **Last verified:** 2026-12-23  
> **Verification command:** `go test ./internal/logx/ -count=1`

## Invariants
- `standard`: SSID pseudonymized `ssid_<4hex>` with per-export random salt; BSSID/MAC masked; IPv4/IPv6 masked; host/user masked; secrets `***`.
- `strict`: all network names, interface names, local paths `***`.
- SSIDs are masked in every form they are logged in: `ssid` / `ssid_safe` / `network` keys (text and JSON) and phrases such as `connect to "X"` or `SSID 'X'`. When you log an SSID in a new form, extend `reSSID` / `reSSIDPhrase` and `TestRedactorHidesSSIDInEveryLogForm` in the same commit.
- `SafeSSID` for any SSID-originated log/JSON output; invalid UTF-8 + controls escaped; truncation.
- The bundle is made from the log files. Text copied from the terminal is not redacted.
- Never put raw SSIDs, passwords, tokens, API keys, `.env`, `config.yaml`, `docs/NOTES.local.md` in output.

## Settings
`log_max_bytes`, `log_max_total_bytes`, `log_max_files`, `log_path`, `log_level`, `log_json`. `WIFISENTINEL_LOG_*`.

## Command
`wifisentinel logs export [--level standard|strict] [--yes] [--out path]`. Preview + confirmation without `--yes`. Hidden `logs --export`, `--redact-level`.
