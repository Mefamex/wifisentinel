# Agent decisions made overnight - 2026-12-28 (approved by the owner)

The owner asked the agent to decide by itself unless a decision is extremely critical or cannot be undone. Each row can be reverted from git history; a published release is the exception (fix forward with a new one).

| # | Decision | Why | Undo |
| :-: | :--- | :--- | :--- |
| 1 | Added `priority autoconnect <ssid> on\|off` on Linux (v0.11.0, PR #50) | Asked for by the NerveDispatch GUI; runs only when the user asks | revert PR #50, release |
| 2 | Added `settings_cmd` to `plugin.yaml` (v0.12.1, PR #58) | NerveDispatch had added it to its own copy, which the next copy would lose; the command only prints | delete the line |
| 3 | Code page 857 reading of `netsh` words (v0.12.1, PR #58) | Turkish Windows may answer in it; unit-tested only, network names untouched | revert the commit |
| 4 | Published v0.12.1 for items 2, 3 and Go 1.27.5 | Keep the release and the installed copy current | releases are immutable; fix forward |
| 5 | Did not convert non-UTF-8 network or profile names | Guessing the code page could corrupt a name | decide after a real capture |

Windows support for `priority system|autoconnect` (v0.12.0) was chosen by the owner and is not listed here.

The owner approved all five, one by one, on 2026-12-30: no. 1 should reach every platform (macOS is in `docs/TODO.md`), and anything written for Windows without a real run gets a TODO item.
