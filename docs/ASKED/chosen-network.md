# Another network while ssid is set

> **Active Decision (2026-12-23):** With `ssid` set, a network the user joined is kept until it has no internet for `offline_limit` checks and `ssid` is in range; a login-page network is never left for it.  
> **Scope / Impact:** `internal/state`, [failover](../features/failover.md)

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions -->

---

## History (newest first)

### [2026-12-23] - Another network while ssid is set
- **Question:** `ssid: Home` is set and the user joins another network. What should happen?
- **Options:** A (recommended): keep it as described above; the automatic return applies only to backups failover chose. B: `ssid` always wins, after 3 failures instead of 1.
- **Decision:** A.
- **Rationale:** The user or the system joined that network on purpose; one failed check is no proof.
- **Raw Answer:** "önerin güzel" (source: chat)
- **Decided By:** Developer
- **Status:** Active
