# Git & Commit Standards

> **Purpose:** Binding Git rules for developers and AI coding agents. Read and follow before touching any repository.

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions — latest version and other templates live there. -->

---

## 1. Golden Rule: Commit Freely, Push Only with Approval (Gatekeeping)

```text
[ Local Coding ] ──> [ Atomic Commit ] ──> [ Hygiene Check ] ──> [ USER APPROVAL ] ──> [ git push ]
```

- **Local Commits Are Free:** Small, atomic commits make rollback painless; commit freely locally.
- **Push Requires Explicit Approval:** **No AI agent may run `git push` without explicit user approval.**
- **Force Push Is Forbidden:** Never run `git push --force` or `-f` unless explicitly instructed (`--force-with-lease` only on a personal feature branch after rebase).

---

## 2. Commit Message Format (Conventional Commits v1.0.0)

Standard syntax:
```text
<type>(<scope>): <description>
<type>: <description>
```

### Examples:
- `feat(auth): add multi-factor authentication support`
- `fix(scanner): resolve timeout deadlock in dns thread pool`
- `chore(templates): add env example file for local setup`
- `docs(readme): update installation steps for make install`
- `refactor(makefile): extract markdown tree generation into external script`
- `perf(query): cache metadata lookups to reduce response latency`
- `build(deps): update gopkg.in/yaml.v3 to latest patch`
- `test(pipeline): add mock verification tests for failure recovery`

---

## 3. Accepted `type` Values

Fully compatible with `@commitlint/config-conventional` (Angular) — 11 standard types:

| Type | Category | Usage | SemVer |
| :--- | :--- | :--- | :--- |
| `feat` | Feature | New user-facing capability or module | MINOR |
| `fix` | Bug Fix | Bug, crash, deadlock, or unexpected behavior fix | PATCH |
| `perf` | Performance | Optimization improving speed or resource usage | PATCH* |
| `revert` | Revert | Reverting a previous commit (keep `This reverts commit <hash>.` in body) | PATCH* |
| `docs` | Documentation | README, templates, inline docstrings, or guide updates | - |
| `style` | Formatting | Whitespace, indentation, or formatting with zero logic change | - |
| `refactor` | Refactoring | Code restructuring without changing behavior | - |
| `test` | Tests | Adding or fixing unit/integration tests | - |
| `build` | Build System | Go modules (`go.mod`, `go.sum`), `Makefile`, `.goreleaser.yaml`, or dependencies | - |
| `ci` | CI/CD | GitHub Actions, CI workflows, and automation scripts | - |
| `chore` | Maintenance | Non-src/non-test maintenance (`.gitignore`, `.gitattributes`, tooling) | - |

*\* Conventional Commits v1.0.0 core defines only `feat` (MINOR), `fix` (PATCH), and `!` / `BREAKING CHANGE` (MAJOR). `perf` and `revert` trigger PATCH by default in `semantic-release` and `release-please`.*

> **Why no `add` / `update`?** Non-standard types fail `commitlint`, get dropped by `release-please`, and fall into `Other` in `git-cliff`. Use `chore` or `docs` for new templates/files, `feat` for new capabilities, and `fix` for behavior fixes.

---

## 4. Style Rules (Google & Angular Conventions)

- **Imperative Mood:** Use *"add"*, *"fix"*, *"update"* (not *"added"*, *"fixed"*).
- **Lowercase:** `<type>` and `<scope>` are always lowercase.
- **No Trailing Period:** Do not end the subject line with `.`.
- **Length Limit:** Keep header ≤ 72 characters for terminal readability.
- **Clarity:** Vague one-word messages without a type (*"wip"*, *"fixes"*, *"update"*, *"commit"*) are **strictly forbidden**.

---

## 5. Atomic Commits

- **No Monolithic Commits:** Never bundle unrelated modules (UI + database + config) into one commit.
- **Logical Sequence:**
  1. `build(deps): bump gopkg.in/yaml.v3 to latest`
  2. `feat(config): expose retry interval knobs`
  3. `feat(cli): add active status output field`
  4. `docs(readme): document new retry flags`

---

## 6. Pre-Commit / Pre-Push Hygiene

Follow both checklists before committing or pushing:
- Pre-commit checklist: [`PRE_COMMIT_CHECKLIST.md`](./PRE_COMMIT_CHECKLIST.md)
- Pre-push checklist: [`PRE_PUSH_CHECKLIST.md`](./PRE_PUSH_CHECKLIST.md)

4 mandatory filters:
1. **Secret & Key Scanning:** `.env`, API tokens, SSH keys, and private/local files (`*.local`, `*.local.*`, e.g., `docs/NOTES.local.md`) NEVER enter Git.
2. **PII Hygiene:** Strip phone numbers, raw user IDs, local IPs/SSIDs, and passwords.
3. **Zero Leftovers:** Ignore `*.exe`, `*.test`, `coverage.out`, `dist/`, `logs/`, `.swp`, and OS artifacts in `.gitignore`.
4. **Verification Gate:** Run repeatable `build`, `test`, or `lint` checks before committing; CI is the authoritative gate.

---

## 7. Breaking Changes

For backward-incompatible changes:
- Append `!` after type/scope: `feat(api)!: change response structure to wrapped data object`
- And/or include a `BREAKING CHANGE: <description>` footer with migration instructions.

---

## 8. Versioning and Releases (Semantic Versioning)

- **Tag Format:** Annotated tags `vMAJOR.MINOR.PATCH` (e.g., `git tag -a v1.2.0 -m "v1.2.0"`).
- **Version Bump:** Breaking change (`!` / `BREAKING CHANGE`) → MAJOR; `feat` → MINOR; `fix` (plus `perf` / `revert` in `semantic-release` / `release-please` defaults) → PATCH.
- **CHANGELOG Link:** When releasing, add the version to the corresponding `CHANGELOG.md` heading (`## YYYY-MM-DD | v1.2.0 | title`); GitHub release notes use those bullets.
- **Release Cadence:** Not every commit is a release; cut a release when a cohesive set of user-facing changes is verified.
- **Approval Required:** Tagging and publishing releases require explicit user approval, same as `git push`.

---

## 9. Branch and Pull Request Workflow

Approved direct pushes to `main` are allowed in solo repos; team repos and tracked changes use branches + PRs.

- **Branch Naming:** `<prefix>/<short-slug>` using `feat/`, `fix/`, `docs/`, `refactor/`, `chore/`, `test/`, `ci/`, `build/`. Lowercase ASCII, digits, and hyphens only (e.g., `fix/install-missing-template`). *(Note: Branch prefixes are for human/CI clarity; SemVer and release tools read commit types, not branch names.)*
- **One Branch = One Topic:** Keep unrelated changes in separate branches/PRs; separate `fix/` from `feat/`.
- **PR Description:** Include **What changed**, **Why**, and **Verification** (commands run and results). Never leak `*.local` notes into PR descriptions.
- **Merge Method:** Default to **merge commit** to preserve atomic commits and `Co-authored-by` metadata. Use squash only when explicitly requested (if squashing, ensure the PR title follows Conventional Commits).
- **Post-Merge Cleanup:** Delete the merged branch remotely and locally (`gh pr merge --merge --delete-branch`, `git branch -d <branch>`), then `git pull --ff-only`.
- **Approval Required:** Opening and merging PRs require explicit user approval.
