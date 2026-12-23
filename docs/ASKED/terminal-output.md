# What the terminal shows

> **Active Decision (2026-12-23):** The terminal shows short lines for people and one live status line; the log files keep the full records.  
> **Scope / Impact:** `internal/logx/console.go`, [logging](../features/logging.md)

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions -->

---

## History (newest first)

### [2026-12-23] - What the terminal shows
- **Question:** The terminal was an exact copy of the log file (`time=... level=INFO msg="..."`). What should it show, and what while everything works?
- **Options:** A (recommended): short lines, and while all is well one status line that rewrites itself. B: short lines for events only; the screen can be silent for an hour.
- **Decision:** A. On its own branch, separate from the bug fixes.
- **Rationale:** A file is searched later, a screen is read by a person now.
- **Raw Answer:** "önerilerin ve bakış açını sevdim. bu şekilde yaptır." (source: chat)
- **Decided By:** Developer (asked for by Mefamex, layout proposed by the agent)
- **Status:** Active
