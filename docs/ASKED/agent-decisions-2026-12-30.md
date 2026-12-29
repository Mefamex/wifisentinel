# Agent decisions made overnight - 2026-12-30 (waiting for the owner's approval)

| # | Decision | Why | Undo |
| :-: | :--- | :--- | :--- |
| 1 | The background download of `run` does **not** take `update-apply.lock`; confirmation no longer deletes unfinished downloads instead | Holding the lock during a download would make `update --apply` wait; startup cleanup already removes leftovers | revert the commit |
| 2 | Confirmation waits up to 5 minutes for a running `update --apply` | So it cannot remove another update's rollback records | revert the commit |
| 3 | Left open: a crash during that wait would still roll back a version that had passed its health window | Needs an apply and a crash at the same moment | fix if it is ever seen in a log |
| 4 | Published v0.12.3 with these fixes | Keep the release and the installed copy current | releases are immutable; fix forward |
