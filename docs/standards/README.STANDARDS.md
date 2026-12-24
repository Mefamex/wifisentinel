# README Standards (Definitive Specification)

> **Purpose:** Defines the structural standards, heading hierarchy, metadata block format, and writing rules for `README.md` across repositories.

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions — latest version and other templates live there. -->

---

## 1. Header & Metadata Block

Every `README.md` opens with a crisp identity card:

### 1.1. Project Title
- `# [project-name]` as a clear, concise H1.

### 1.2. Standard Metadata Table

```markdown
|              |                                                                                 |
| ------------ | ------------------------------------------------------------------------------- |
| **Author**   | [Developer / Organization](https://github.com/...)                              |
| **Website**  | [https://example.com](https://example.com)                                      |
| **License**  | MIT                                                                             |
| **Created**  | YYYY-MM-DD                                                                      |
| **Updated**  | YYYY-MM-DD                                                                      |
| **Stack**    | [Core languages & frameworks, e.g. Python 3.12, Go 1.22]                        |
| **Platform** | [Target environment, e.g. Linux, macOS, Windows, Web]                           |
| **Status**   | Production Ready / Active Development                                           |
| **Template** | [mfmx-project-conventions](https://github.com/Mefamex/mfmx-project-conventions) |
```

- The **Template** row is optional (include when bootstrapped from this template set).

### 1.3. The Hook (1–3 Sentences)
- Immediately below the table: what the project does, which problem it solves, and how it works—no filler.

### 1.4. Session Startup Block (Required)
Right below the hook, include a single blockquote pointing developers and AI agents to `docs/` in read order:

```markdown
> **Starting a session (developer or AI agent):** All working documents live under `docs/`. Read [`docs/TODO.md`](./docs/TODO.md), [`docs/ASK.md`](./docs/ASK.md) (if used), and [`docs/NOTES.md`](./docs/NOTES.md) in order. For single-feature work, open only that feature's file from [`docs/features/README.md`](./docs/features/README.md). If present, read private notes (`docs/NOTES.local.md` and feature `.local.md`) by full path. Rules live under [`docs/standards/`](./docs/standards/).
```

---

## 2. Standard Heading Hierarchy

```text
# [Project Name]
├── [Metadata Table]
├── [The Hook]
├── [Session Startup Block]
├── 1. Architecture and Preview
├── 2. Key Capabilities
├── 3. Tech Stack and Requirements
├── 4. Installation and Quick Start
├── 5. Configuration
├── 6. Usage and Commands
├── 7. Safety and Red Lines
├── 8. Project Structure (Root)
└── 9. License
```

Ordering rationale: information every reader needs (purpose, install, usage, safety) stays near the top; contributor layout details sit at the bottom.

---

## 3. Section Rules

### 3.1. Architecture and Preview
- **ASCII Flow Diagram:** Show inputs, triggers, core engine, and outputs with clean boxes and arrows.
- **UI Preview:** For web/UI projects, include a centered screenshot (`assets/preview.png`).
- **Measured Metrics:** Include concrete measured metrics (memory, latency, cold start) where relevant.

### 3.2. Key Capabilities
- Bulleted list formatted as: `* **Bold Capability Title:** Concrete behavior and technical benefit.`

### 3.3. Tech Stack and Requirements
- Languages, runtimes, package managers, OS/hardware requirements.

### 3.4. Installation and Quick Start
- Numbered, copy-pasteable commands in code blocks: clone, install (`make install`), run (`make run`).

### 3.5. Configuration
- State that `config.example.yaml` is tracked while local `config.yaml` is gitignored.
- Remind precedence: `Environment Variable (ENV) > config.yaml > In-Code Default`.
- State that `config.yaml` and `WIFISENTINEL_*` hold no secrets (`.env` is not used/forbidden in this repo).

### 3.6. Usage and Commands
- CLI commands/flags (e.g., `doctor`, `status`, `probe`, `priority list`) and task runner targets (`make`).

### 3.7. Safety and Red Lines
- Non-negotiable project guardrails (permissions, zero secret leaks, cleanup).

### 3.8. Project Structure (Root)
Covers **only** root-level files and folders; full layout belongs in `docs/STRUCTURE.md`.
- Start with one sentence linking to [`docs/STRUCTURE.md`](../STRUCTURE.md).
- Link every item: ``- [`file`](./file) — one-sentence role.``
- Use indented linked sub-bullets for key files inside a folder. Do not use ASCII trees here.

### 3.9. License
- License type (e.g., MIT) and author/organization attribution.

---

## 4. Writing and Formatting Principles

1. **Zero Filler:** Skip verbose preambles; get straight to facts.
2. **Visual Alignment:** Keep Markdown tables and diagrams cleanly aligned.
3. **Commented Commands:** Add a `# description` comment above or inside command blocks.
4. **Clean Markdown:** Avoid emoji clutter; keep prose crisp and professional.
