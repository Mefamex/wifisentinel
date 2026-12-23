# Service or start at login

> **Active Decision (2026-12-23):** WiFi Sentinel is never a service and never starts by itself; no command, file or instruction for it exists.  
> **Scope / Impact:** `packaging/` removed, README files, roadmap

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions -->

---

## History (newest first)

### [2026-12-23] - Service or start at login
- **Question:** Should the program start when the computer starts?
- **Options:** A (recommended by the agent): an optional `service install` command. B: manual start only.
- **Decision:** Neither a service nor a start at login, now or later. This replaces the systemd user unit used since v0.1.1.
- **Rationale:** Not specified
- **Raw Answer:** "asla bu programı servis veya otomatik başlangıçta açılış şeklinde yapmayacağız. servis veya otomatik açılış komutu falan da bulunmayacak" (source: chat)
- **Decided By:** Developer
- **Status:** Active
