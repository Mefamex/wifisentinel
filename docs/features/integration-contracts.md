# integration-contracts

> **What It Does:** Stable machine-readable output for NerveDispatch and other tools.  
> **Status:** Active  
> **Private notes:** No  
> **Last verified:** 2026-12-27, v0.10.0  
> **Verification command:** `go test ./internal/cli ./internal/contract -count=1`

## 1. Invariants (DO NOT)
- Keys and JSON output stay English.
- Do not remove or rename JSON fields; add new ones.
- Network names are untrusted data: see `untrusted_fields`.

## 2. How It Works
- `status --json`: `contract.Snapshot` read from `runtime.json`; `running` comes from the lock.
- `paths --json`, `probe --json`, `priority list --json` (`position`, `usable`, `saved`), `settings keys --json`, `logs --json`.
- `plugin.yaml`: run command, status command, settings and actions for NerveDispatch.

## 3. Settings
`language` does not change JSON.

## 4. Limits and Gotchas
- Only Linux is listed in `plugin.yaml` platforms.
- NerveDispatch end to end is on the roadmap, not verified here.

## 5. How to Test
Run the verification command above.

## 6. Related Files
- `internal/contract/`
- `plugin.yaml`

## 7. Links
- **Related:** [run-control](./run-control.md)
