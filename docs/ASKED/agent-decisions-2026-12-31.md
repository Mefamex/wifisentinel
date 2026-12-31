# Agent decisions made overnight - 2026-12-31 (approved by the owner)

| # | Decision | Why | Undo |
| :-: | :--- | :--- | :--- |
| 1 | A new binary gets 90 s for its first run (was 10-30 s) | Windows Defender holds it for 11-12 s, so every update failed there | revert the commit |
| 2 | `run` takes its lock and listens for `stop` before asking the system about the adapter | `stop` answered "not running" while the program was starting | revert the commit |
| 3 | The supervisor judges only the version it started; a newer unconfirmed one is started, not confirmed or blacklisted | Otherwise a version that never ran could lose its rollback or be blocked | revert the commit |
| 4 | `stop` during a Windows update handoff stays unchanged (noted in TODO) | The new file is already scanned during verification, so the gap is unlikely to grow | fix if seen on a real device |
| 5 | The test VM was not reverted to a snapshot; only our own files and snapshot were removed | Two other sessions were working in the same VM and a revert would have erased their work | the older snapshots are still there |
| 6 | Published v0.12.4 | Windows copies could not update at all | releases are immutable; fix forward |

The owner approved all six on 2026-12-31 and added that such decisions need no approval. For no. 5: once the other sessions had finished, the owner asked for the revert; the VM went back to `temiz` without a new snapshot.
