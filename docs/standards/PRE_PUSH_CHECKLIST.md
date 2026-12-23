# Pre-Push Checklist

> **Core Principle:** *"Local commits are free, but `git push` requires explicit user approval and full verification."*  
> Final safety gate before publishing local commits to a remote repository. Broken pushes waste CI minutes and disrupt shared branches.

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions — latest version and other templates live there. -->

---

## 1. Golden Rule: User Approval and Gatekeeping
*Non-negotiable rule for AI agents and autonomous workflows:*

- [ ] **Explicit User Approval Obtained:** **No AI agent may run `git push` without explicit user approval.** State the target branch and scope clearly and wait for approval.
- [ ] **Target Branch Confirmed:** In team repos, push to a feature branch and open a PR instead of pushing directly to `main`, `production`, or `release/*`. In solo repos, approved pushes to `main` are allowed.

---

## 2. Branch and Working Tree Sync
*Prevents "worked on my machine, broke CI" failures:*

- [ ] **Correct Branch:** `git branch --show-current` matches the intended branch.
- [ ] **Clean Working Tree:** `git status` shows no forgotten, unstaged, or untracked required files.
- [ ] **Synced with Remote:** `git fetch origin` run; local branch is not behind remote and any conflicts are resolved locally.

---

## 3. Deep Verification and CI Parity
*Mirror CI locally before pushing:*

- [ ] **Tests Pass:** `make test` (`go test -race -count=1 ./...`) passes with exit code 0.
- [ ] **Cross-Platform Vet Clean:** `make cross-vet` passes across `linux`/`windows`/`darwin` (`amd64`/`arm64`).
- [ ] **Production Build Succeeds:** `make build` completes cleanly.
- [ ] **Smoke Test:** Built binary responds as expected (`--help`, `paths`, `status`, `doctor`).

---

## 4. Git History Hygiene
*Published history must stay clean and auditable:*

- [ ] **Outgoing Commits Inspected:** `git log @{upstream}..HEAD --stat` (or `git log --oneline -n 10`) lists only intended commits.
- [ ] **Draft Commits Cleaned:** Any messy *"wip"*, *"temp"*, *"fix typo"* commits squashed via `git rebase -i`.
- [ ] **No Private/Local Files in History:** `git log --all --name-only --format= | grep -E '\.local(\.|$)' | grep -v '\.example\.'` returns empty.
- [ ] **No Historical Secret Leaks:** No secret was added in one commit and deleted in the next (if so, rewrite history and rotate credentials before pushing).

---

## 5. Destructive Action Safeguards

- [ ] **No `--force`:** Never run `git push --force` or `-f` without explicit emergency instruction.
- [ ] **Personal Rebase Exception:** Only on a personal feature branch after rebase, use `--force-with-lease` (never bare `--force`).

---

## 6. MFMX Project Conventions Compliance
*Verify compliance with [MFMX Project Conventions](https://github.com/Mefamex/mfmx-project-conventions) for every active module in this project:*

- [ ] **`TODO.md` & `TODO.DONE.md`:** Context Anchor is current; finished items moved to [`docs/TODO.DONE.md`](../TODO.DONE.md) with repeatable command + short result (archived to `docs/archive/todo.done/YYYY-MM.md` once > 15 items).
- [ ] **`NOTES.md`:** New constraints, measured limits, and rejected paths pinned to [`docs/NOTES.md`](../NOTES.md) (obsolete entries archived once > ~250–300 lines).
- [ ] **`ASK.md` & `ASKED/` (if used):** Open dilemmas logged; answered questions moved to `docs/ASKED/<topic>.md` and Decided Gate updated.
- [ ] **Private Notes (`docs/NOTES.local.md`):** Not committed; zero content leaked into tracked files, commits, PRs, or CHANGELOG.
- [ ] **Config (`config.example.yaml`, if used):** Only template tracked; new settings reflected in template; zero secrets; explicit units (`timeout_sec`, etc.).
- [ ] **Task Runner (`Makefile`):** 6 mandatory lifecycle targets defined and `make help` output works.
- [ ] **Git & README Standards:** [`GIT_STANDARDS.md`](./GIT_STANDARDS.md) and [`README.STANDARDS.md`](./README.STANDARDS.md) followed.
- [ ] **Structure Map (`docs/STRUCTURE.md`):** Updated in the same commit if folders or key entry points changed.
- [ ] **Feature Docs (`docs/features/`, if used):** Updated in the same commit for any changed feature; index table current; `*.local.md` untouched by Git.
- [ ] **Docs & CHANGELOG:** User-facing changes summarized at the top of [`CHANGELOG.md`](../../CHANGELOG.md) and reflected in [`README.md`](../../README.md).

---

## 7. Standard Pre-Push Command Sequence

```bash
# 1. Confirm clean working tree
git status

# 2. Review outgoing commits and changed files
git log @{upstream}..HEAD --stat    # if no upstream: git log --oneline -n 10

# 3. Run full local verification
make verify

# 4. AFTER EXPLICIT USER APPROVAL, push safely
git push origin $(git branch --show-current)
```

---

## 8. Versioned Git Pre-Push Hook (`.githooks/pre-push`)

Use the versioned [`.githooks/pre-push`](../../.githooks/pre-push) activated via `git config core.hooksPath .githooks` (automated by `make install`).

- Reads target refs from Git stdin (catches indirect pushes like `git push origin HEAD:main`).
- Protected branches default to **empty** (solo-friendly); enable in team repos via:
  ```bash
  export PROTECTED_BRANCHES="main master production"
  ```
- Runs `verify` (or `test`) before allowing the push. Larger teams can manage hooks with `lefthook` or `pre-commit`.
