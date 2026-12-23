# [Feature Name]

> **What It Does:** [1–2 sentences from the user's perspective: who it serves and what it provides]  
> **Status:** [Active / Experimental / Paused]  
> **Private notes:** [No / Yes → `docs/features/<feature-name>.local.md`, read by full path]  
> **Last verified:** [YYYY-MM-DD, commit `abc1234` — last date and commit when this doc was verified against reality]  
> **Verification command:** [`...` — command and expected output proving this doc is still accurate; agent runs this before trusting the doc]

<!--
HOW TO USE THIS TEMPLATE:
1. Copy to docs/features/<feature-name>.md (max 3 words, ASCII kebab-case, e.g., image-pipeline.md).
2. Add one row to docs/features/README.md.
3. Describe CURRENT behavior only. Link to TODO.DONE.md, docs/ASKED/, and TODO.md instead of copying.
4. Keep short (~100 lines). If it grows beyond that, split the feature or link to NOTES/ASKED.
5. Do not delete empty sections; write "None" so readers know it was not forgotten.
You may delete this comment block in copied files.
-->

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions — latest version and other templates live there. -->

---

## 1. Invariants (DO NOT)
*Things that must NEVER be done in this feature and why (one line each). Record every reverted mistake here so future sessions never repeat it.*

---

## 2. How It Works
*Step-by-step flow: trigger, components traversed, and output destination. Enough to see the whole picture without reading source line by line.*

---

## 3. Settings and Environment Variables
*Names and effects of `config.yaml` keys and `WIFISENTINEL_*` environment variables impacting this feature. Defaults and full descriptions stay in `config.example.yaml` (single source of truth).*

---

## 4. Limits and Gotchas
*Known ceilings, measured thresholds, silent-failure traps, and platform quirks specific to this feature. Cross-cutting traps belong in `docs/NOTES.md`.*

---

## 5. How to Test
*Repeatable commands and expected results proving the feature works; manual steps if no automated test exists.*

---

## 6. Related Files
*Paths to code, tests, and config files with a one-line role for each. List external system files (`/etc/...`, systemd units) under "Outside repo" and untracked artifacts (datasets, model weights) under "Not in repo" (location, size, freshness).*

---

## 7. Links
*Paths only—do not duplicate content:*

- **Decisions:** [Relevant `docs/ASKED/<topic>.md` files]
- **Open tasks:** [Relevant item titles in `docs/TODO.md`]
- **History:** Search `docs/TODO.DONE.md` for `**Feature:** <feature-name>`
