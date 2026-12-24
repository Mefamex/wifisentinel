# Pre-Commit Checklist

> **Core Principle:** *"Local commits are free, but leaking, dirty, or unverified code never gets sealed into local history."*  
> Earliest and cheapest safety gate (shift-left gate) before `git commit`. Keep checks fast (**target: < 15 seconds**).

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions — latest version and other templates live there. -->

---

## 1. Zero-Leak Security Gate
*Once a secret enters Git history, deleting it in a later commit does NOT remove it from history.*

- [ ] **No Hardcoded Secrets:** No API keys, tokens, passwords, or private keys in source code, test fixtures, or comments.
- [ ] **No Private/Local Files Staged:** No `*.local` / `*.local.*` files (`docs/NOTES.local.md`, `docs/features/<feature>.local.md`, `CLAUDE.local.md`), even via `git add -f`. (`*.example.*` templates are fine.)
- [ ] **Real Config Files Ignored:** `config.yaml`, `*.pem`, `*.key` are in `.gitignore`; only placeholder templates (`config.example.yaml`) are tracked.
- [ ] **No Large / Binary Bloat:** No accidental datasets (`.csv`, `.sqlite`), archives (`.zip`), or build outputs (`dist/`, `build/`).

---

## 2. Staging and Scope Hygiene
*Never blindly run `git add .`. Stage only intentional changes.*

- [ ] **`git diff --staged` Reviewed Line by Line:** Every staged file and hunk has been inspected.
- [ ] **No Scope Creep:** Only files required for the task were touched—no drive-by renames or unrelated refactors.
- [ ] **Debug Leftovers Removed:** Temporary `fmt.Println`, `log.Printf`, debug flags, and dead commented-out blocks cleaned up.
- [ ] **No Unapproved Dependencies:** No new packages added unless requested and license-compatible.

---

## 3. AI Agent Pitfalls
*Filters the most common AI coding agent failure modes:*

- [ ] **No Fake Green Tests:** Did NOT delete, comment out, or `t.Skip()` a failing test to make CI pass.
- [ ] **Feature Doc Updated:** If using `docs/features/`, the doc for any feature whose behavior changed is updated in this commit.
- [ ] **Clear Explanation:** The change and its impact can be explained in 1–2 crisp sentences.
- [ ] **Safety & Untrusted Input Preserved:** Any untrusted Wi-Fi strings (SSID, BSSID, network output) use `SafeSSID`/sanitization, and recovery safety limits are preserved.
- [ ] **Existing Patterns Respected:** Did not invent a competing pattern mid-change.

---

## 4. Fast Static Checks
*Keep pre-commit fast; full integration/E2E suites belong in pre-push and CI.*

- [ ] **Lint Clean:** `make lint` (`gofmt -l .`, `go vet ./...`, `scripts/check-leaks.sh`) passes with zero errors.
- [ ] **Formatting Clean:** `gofmt` (`make fmt`) applied so style noise does not pollute the diff.
- [ ] **Cross-Platform Vet:** `make cross-vet` passes when touching platform-specific (`linux`/`windows`/`darwin`) code.

---

## 5. Commit Message Standard (Conventional Commits)
*Full compliance with [`GIT_STANDARDS.md`](./GIT_STANDARDS.md):*

- [ ] **Format:** `<type>(<scope>): <description>` (or `<type>: <description>`).
- [ ] **Accepted Type:** One of the 11 standard types: `feat`, `fix`, `perf`, `revert`, `docs`, `style`, `refactor`, `test`, `build`, `ci`, `chore` (never non-standard `add` / `update`).
- [ ] **Imperative & Lowercase:** *"add"*, *"fix"* (not *"added"*); lowercase type/scope.
- [ ] **No Trailing Period & ≤ 72 Chars:** Concise header with no trailing `.`.
- [ ] **No Vague Messages:** No *"wip"*, *"update"*, *"fixes"*, *"changes"*.

---

## 6. Quick Command Sequence

```bash
# 1. Inspect every staged line
git diff --staged

# 2. Scan staged changes for secrets (requires gitleaks)
gitleaks git --pre-commit --staged --redact --verbose

# 3. Fast lint check
make lint

# 4. Atomic commit (Conventional Commits)
git commit -m "fix(probe): add IPv6 targets to direct IP check"
```

---

## 7. Versioned Git Pre-Commit Hook (`.githooks/pre-commit`)

Do not copy-paste scripts into `.git/hooks/`; use the versioned [`.githooks/pre-commit`](../../.githooks/pre-commit) so every clone gets it and updates propagate via `git pull`.

```bash
# One-time activation (automated by `make install`)
git config core.hooksPath .githooks
```

- **Two-Layer Security Model:**
  1. **Layer 1 — Local (`.githooks/pre-commit`):** Scans only added lines (`+`); blocks `*.local` files even with `git add -f`. Runs `gitleaks` when installed; otherwise prints an **explicit warning** and falls back to basic regex (never fails silently).
  2. **Layer 2 — CI (Authoritative Gate):** Local hooks can be bypassed with `--no-verify`. Always mirror `gitleaks` server-side in CI (GitHub Actions / GitLab CI).
- **Larger / Polyglot Teams:** When a project outgrows simple bash hooks, adopt `lefthook` or the `pre-commit` framework.
