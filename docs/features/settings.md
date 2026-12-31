# settings

> **What It Does:** One YAML file with safe defaults; show, change, create and apply presets from the command line.  
> **Status:** Active  
> **Private notes:** No  
> **Last verified:** 2026-12-31, v0.12.4  
> **Verification command:** `go test ./internal/config/ -count=1`

## 1. Invariants (DO NOT)
- Never store secrets in the config.
- Editing the file must not write environment values into it.
- A new key needs: `config.go`, `keys.go`, `describe.go`, `template.go`, `env.go`, `settings.go`, `config.example.yaml`, texts in EN and TR.

## 2. How It Works
Order: `WIFISENTINEL_*` environment > `config.yaml` (or `WIFISENTINEL_CONFIG`) > defaults. Unknown keys are refused. `settings show|set|preset|init|keys`.
Presets: `home`, `office`, `travel`, `aggressive`, `minimal`; they keep the network names and log settings.

## 3. Settings
All keys: [`config.example.yaml`](../../config.example.yaml).

## 4. Limits and Gotchas
- `settings set` rewrites the whole file from the template; own comments are not kept.
- A file readable by other users gives a warning on Linux and macOS.

## 5. How to Test
Run the verification command above.

## 6. Related Files
- `internal/config/`
- `internal/cli/settings.go`

## 7. Links
- **Related:** [run-control](./run-control.md)
