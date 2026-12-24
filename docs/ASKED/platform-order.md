# platform-order

> **Active Decision (2026-12-12):** Linux verified; Windows/macOS experimental; no remote changes.  
> **Scope / Impact:** `plugin.yaml` `platforms:`; README platform claims; release packaging.  
> **Status:** Confirmed by Mefamex (2026-12-12).

## History (newest first)

### [2026-12-12] - Confirmed
- **Question:** Keep Windows/macOS "experimental" until they are verified on real devices?
- **Options:** A: Stay experimental until real-device verification. / B: Promote before verification.
- **Decision:** Keep Windows and macOS labeled experimental; Linux remains the only verified platform (`plugin.yaml platforms: [linux]`).
- **Rationale:** Real-device verification on Windows/macOS is handled as issues or PRs arrive.
- **Raw Answer:** "A (issue'lar veya pr'lar geldikçe kontrol ederiz. mesela bugünki yusufyasincelik'in bilgisayarı windows'du" (Mefamex, 2026-12-12). A = stay experimental.
- **Decided By:** Mefamex
- **Status:** Active

### [2026-12-09] - Platform order + verification scope
- **Question:** Which platforms to support first? Linux only vs all three from v0.1?
- **Options:** A: Linux only. B: all three experimental. C: all three full.
- **Decision (applied assumption, pending approval):** Cross-compile all three; only Linux verified; `plugin.yaml platforms: [linux]`. Windows/macOS experimental.
- **Rationale:** Cross-platform code exists; no real-device verification on Windows/macOS; honesty.
- **Raw Answer:** none for this question. Delegation only: "sen benim yerime kararı ver. ne istediğimi ne yaptığımı nasıl istediğimi zaten biliyorusun" (Mefamex, 2026-12-09 04:08). (source: instructions say apply assumptions + log pending; feedback rejects unverified "developer approved".)
- **Decided By:** Agent (Claude orchestrator), under delegation
- **Status:** Superseded - changed by 2026-12-12 decision

### [Superseded] - Platform order decision (previously incorrectly marked approved)
- **Status:** Superseded - changed by 2026-12-09 review correction. Prior entry claimed "Agent (developer approved)" + "Raw Answer: Option A from agent recommendation" without verified answer. Corrected to Pending.
