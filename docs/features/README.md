# FEATURES - Feature Documentation Index

> **Purpose:** Gives anyone starting work on a feature (human or AI agent) the full answer to *"How does this feature work today, and what must I watch out for?"* in one short file-without digging through hundreds of lines across NOTES, TODO.DONE, and ASKED.  
> **When to Enable:** Optional. Create this folder once the project reaches **4+ features** or when a single feature's context starts scattering across 3+ documents. Skip it for small, single-purpose projects.

> **Rules:**  
> 1. **What Counts as a Feature:** A user-named, self-contained capability (e.g., notification pipeline, webhook integration; in data/ML projects, pipeline stages like ingestion/training/eval). Individual functions, classes, or modules are not features-list them under "Related Files".  
> 2. **One Feature = One File:** Copy [`_TEMPLATE.md`](./_TEMPLATE.md) to `docs/features/<feature-name>.md` (max 3 words, ASCII kebab-case, e.g., `image-pipeline`, `scheduled-jobs`).  
> 3. **Current State, Not History:** Describe how the feature behaves **today**. History stays in [`../TODO.DONE.md`](../TODO.DONE.md), decisions in [`../ASKED/`](../ASKED/), and open tasks in [`../TODO.md`](../TODO.md). Link to them-do not duplicate.  
> 4. **Private Details in a Sidecar File:** Feature-specific private notes (people, account IDs, internal IPs/MACs, local paths) go into `docs/features/<feature-name>.local.md` only when genuinely needed. `.gitignore` and `.githooks/pre-commit` keep it out of Git. Never store actual secrets there; never copy its contents into tracked files, commits, PRs, or CHANGELOG.  
> 5. **Update in the Same Commit:** Any commit changing a feature's behavior, settings, limits, or test command must update its feature doc in the **same commit** (and update the index table below when adding, renaming, or removing a feature). Delete the file of a removed feature and record why in `TODO.DONE.md`.  
> 6. **Agent Read Order:** Read this index, then open **only** the single feature file being worked on. Run its "Verification command" before trusting it, follow its "Invariants (DO NOT)", and if Private = `Yes`, read `<feature-name>.local.md` by full path.  
> 7. **Index Row:** One row per feature. Status: `Active`, `Experimental`, or `Paused`. Private: `Yes` or `No`.

<!-- Template: https://github.com/Mefamex/mfmx-project-conventions - latest version and other templates live there. -->

---

## Index

<!-- Add one row per feature. Link the feature file in the first column; write a single plain-language sentence in What It Does. -->

| Feature | What It Does (one sentence) | Status | Private |
| :--- | :--- | :--- | :--- |
| [portal-grace](./portal-grace.md) | Waits for captive portal login; blocks disruptive recovery on portal networks. | Active | No |
| [recovery-ladder](./recovery-ladder.md) | Runs bounded escalating reconnect/DHCP/radio recovery with rate limits. | Active | No |
| [failover](./failover.md) | Switches to another saved network when the current one fails, and returns later. | Experimental | No |
| [log-export](./log-export.md) | Builds redacted support bundle with preview + per-export salt. | Active | No |
| [logging](./logging.md) | Records what the daemon saw, decided and did: two files per day, short lines in the terminal. | Active | No |
| [i18n](./i18n.md) | Localizes CLI and live terminal output (`auto`, `en`, `tr`) while keeping logs and JSON English. | Active | No |
| [update](./update.md) | Verifies and applies official GitHub Releases after 72h soak with built-in self-test and foreground rollback. | Active | No |
| [connection-checks](./connection-checks.md) | Checks link, IP, DNS and internet without changing anything. | Active | No |
| [run-control](./run-control.md) | Run, once, stop and replace with a single instance. | Active | No |
| [settings](./settings.md) | Config file, environment overrides and presets. | Active | No |
| [integration-contracts](./integration-contracts.md) | JSON outputs and the NerveDispatch plugin file. | Active | No |
| [power-save](./power-save.md) | Turns Wi-Fi power saving off only on request. | Active | No |
| [system-priority](./system-priority.md) | Changes a saved network's auto-connect priority and on/off on the computer, only on request. | Active | No |
