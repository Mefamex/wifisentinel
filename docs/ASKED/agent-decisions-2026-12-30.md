# Agent decisions made overnight - 2026-12-30 (approved by the owner)

| # | Decision | Why | Undo |
| :-: | :--- | :--- | :--- |
| 1 | The background download of `run` does **not** take `update-apply.lock`; confirmation no longer deletes unfinished downloads instead | Holding the lock during a download would make `update --apply` wait; startup cleanup already removes leftovers | revert the commit |
| 2 | Confirmation waits up to 5 minutes for a running `update --apply` | So it cannot remove another update's rollback records | revert the commit |
| 3 | Left open: the new version is not yet confirmed during that wait, so if it crashes by itself then, it is rolled back | A clean close or shutdown is not a failure, a single power cut does not roll back, and `update-pending.json` already records the unfinished confirmation | fix if it is ever seen in a log |
| 4 | Published v0.12.3 with these fixes | Keep the release and the installed copy current | releases are immutable; fix forward |

The owner approved all four, one by one, on 2026-12-30, and plans to try the program on Windows soon.
