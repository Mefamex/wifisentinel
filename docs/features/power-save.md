# power-save

> **What It Does:** Turns Wi-Fi power saving off, only when asked with `disable_power_save: true`.  
> **Status:** Active (opt-in)  
> **Private notes:** No  
> **Last verified:** 2026-12-27, v0.10.0  
> **Verification command:** `go test ./internal/flow ./internal/wifi -run PowerSave -count=1`

## 1. Invariants (DO NOT)
- Never change power saving when the setting is false (default): computer settings change only on request.

## 2. How It Works
At start, and when a wireless device appears later:
- Linux: `iw ... power_save off`; without that permission, the value in the NetworkManager profile of the network in use.
- Windows (administrator): the adapter's power-saving driver properties.
- macOS: not supported; logged and skipped.

## 3. Settings
`disable_power_save` (`WIFISENTINEL_DISABLE_POWER_SAVE`).

## 4. Limits and Gotchas
- The change stays after the program stops; setting it back to false does not undo it.
- The NetworkManager value takes effect at the next connection.

## 5. How to Test
Run the verification command above.

## 6. Related Files
- `internal/flow/daemon.go` (`disablePowerSave`)
- `internal/wifi/adapter_*.go`

## 7. Links
- **History:** `docs/TODO.DONE.md`, PR #46
