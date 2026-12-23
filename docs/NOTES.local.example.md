# NOTES.local — Private / Local Notes

> **What this file is:** Machine-specific or confidential notes that must never enter the repository. This `.example.md` file is the tracked **template**; real notes live in `docs/NOTES.local.md`. Copy it manually (`cp docs/NOTES.local.example.md docs/NOTES.local.md`); `.gitignore` and `.githooks/pre-commit` keep it out of Git.  
> **Belongs here:** Local paths, internal network addresses and hostnames, people/client/stakeholder names, confidential business context, and **where** a secret is stored ("API token is in password manager under `project-x`"). Feature-specific private items belong in `docs/features/<feature>.local.md` if the project uses `docs/features/`.  
> **Never put here:** Actual secrets (passwords, tokens, private keys, cards/IBANs). This file is plaintext on disk and backups; store secrets in a password manager or pass them via environment variables. Also omit anything that must stay hidden from AI agents, as agents read this file.

> **Rules for Developers and AI Agents:**  
> 1. **Read, Never Leak Out:** Read for context only. Never copy, quote, or summarize its contents into tracked files, commit messages, PR/issue bodies, or `CHANGELOG.md`. If a general engineering lesson emerges, strip private details and write it to `docs/NOTES.md`.  
> 2. **Read by Full Path:** Because it is gitignored, search tools (ripgrep, etc.) hide it. Open `docs/NOTES.local.md` directly by full path.  
> 3. **Absent in Fresh Clones / Worktrees:** A new `git worktree` or fresh clone does not contain this file. From a worktree, read the main working copy's `docs/NOTES.local.md` by full path.  
> 4. **Clean Hazard:** `git clean -x` / `git clean -X` permanently deletes this file. Always dry-run with `-n` and ask for approval first.  
> 5. **Backups Are Your Responsibility:** Not in Git history; back up important local notes separately.

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions — latest version and other templates live there. -->

---

## 1. Local Environment and Paths
*Machine-specific directories, local service addresses/ports, hostnames/usernames:*

- **[Environment / service name]:** [Path, address, or port and what it is used for]

---

## 2. Access Notes
*How to access a system and WHERE credentials live (never the secret itself):*

- **[System / account name]:** [Access path (VPN, jump host, dashboard) and credential store location]

---

## 3. People and Stakeholders
*Names and roles of team members, clients, or external contacts:*

- **[Person / organization]:** [Role and area of responsibility]

---

## 4. Confidential Context and Decisions
*Business context, commercial/personal reasons, or private decisions:*

- **[YYYY-MM-DD] — [Topic]:** [Context or decision and rationale]

---

## 5. Personal Reminders
*Short project reminders just for you:*

- **[Reminder]:** [Details]
