# ASK - Open Questions and Decision Queue

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions -->

## 1. Questions

*No open questions right now.*

All answered questions and agent decisions (`S1`-`S10`, `V1`-`V12`, `Naming E3`-`J1 update`) are archived under [`docs/ASKED/`](./ASKED/).

---

## 2. Deferred

- **Windows netsh localization** - English+Turkish; consider WLAN API.
- **macOS SSID reading** - reduced L3/L7 mode; full needs signed app + location.

---

## 3. Decided Gate

- **computer-settings (2026-12-27):** the network order is the program's own; computer settings (network priority, Wi-Fi power saving) change only when the user asks → [`docs/NOTES.md`](./NOTES.md), [`features/failover.md`](./features/failover.md), [`features/power-save.md`](./features/power-save.md)
- **history-2026-12:** full verbatim record of `S1`-`S10`, `V1`-`V12`, and `Naming E3`-`J1 update` → [`docs/ASKED/history-2026-12.md`](./ASKED/history-2026-12.md)
- **agent-decisions-review (2026-12-24):** summary of the 9 remaining agent decisions (`Naming E3`-`J1 update`, including RSSI ranking and `1C+2C+3A+4A` self-update) → [`docs/ASKED/agent-decisions-review.md`](./ASKED/agent-decisions-review.md)
- **owner-review (2026-12-12):** 11 answers from Mefamex → [`docs/ASKED/owner-review.md`](./ASKED/owner-review.md)
- **platform-order:** Linux verified; Windows/macOS experimental; no remote without approval → [`docs/ASKED/platform-order.md`](./ASKED/platform-order.md)
- **replace-run:** explicit `run --replace`; last-run-wins; cooperative stop; no hard kill; implemented (PR #8) → [`docs/ASKED/replace-run.md`](./ASKED/replace-run.md)
- **terminal-output (2026-12-23):** short lines for people and a live status line; full logs on disk → [`docs/ASKED/terminal-output.md`](./ASKED/terminal-output.md)
- **no-autostart (2026-12-23):** never a service, never started at login, no command for it → [`docs/ASKED/no-autostart.md`](./ASKED/no-autostart.md)
- **chosen-network (2026-12-23):** with `ssid` set, a network the user joined is kept → [`docs/ASKED/chosen-network.md`](./ASKED/chosen-network.md)
- **dns-failure (2026-12-23):** broken DNS with working Wi-Fi: log only, do not touch the Wi-Fi; implemented (PR #26) → [`docs/ASKED/dns-failure.md`](./ASKED/dns-failure.md)
- **failover, logs, reconnect timing (2026-12-12):** current behaviour in `docs/features/failover.md`, `logging.md`, `recovery-ladder.md`
- **update-check:** official release builds install a new release by themselves after 72 h (`auto_update_enabled`); other builds are check-only → `docs/features/update.md`, `docs/ASKED/agent-decisions-review.md`.
