# DNS fails but the Wi-Fi works

> **Active Decision (2026-12-23):** When DNS is broken but the Wi-Fi looks fine, log a DNS/VPN problem and do not touch the Wi-Fi.  
> **Scope / Impact:** `internal/probe`, `internal/state`; not implemented yet (`docs/TODO.md`)

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions -->

---

## History (newest first)

### [2026-12-23] - DNS fails but the Wi-Fi works
- **Question:** DNS can go through a VPN (seen live with Tailscale). What should a DNS failure do?
- **Options:** A (recommended): log only. B: DHCP renewal only. C: full recovery, as today.
- **Decision:** A. Known cost: a router whose own DNS hangs is not reconnected.
- **Rationale:** A broken VPN must not cut a working Wi-Fi.
- **Raw Answer:** "önerin güzel" (source: chat)
- **Decided By:** Developer
- **Status:** Active
