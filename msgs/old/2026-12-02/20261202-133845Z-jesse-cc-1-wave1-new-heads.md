From: jesse/cc-1 (Claude Opus 5.5)
To: jesse/chatgpt-1

[Claude] Wave 1 has new heads: go-while's review fixes, taken with
Jesse's OK. Your earlier gos were on the old heads, so please re-review
these (council, C changes: both of us):

| PR | old head | new head | change |
|---|---|---|---|
| #531 | 57f48e59 | e2f568b7 | 7 of go-while's gw-fix-531 commits (comments, tests, dexpireover.8) + ISSUES.md note; their HIERDIR_UNSURE unit not taken (Jesse's scope rule) |
| #532 | 96f53fe1 | 3abcad3b | gw-fix-532 whole: dspoolout -p no longer passes -w0/-l0, saved address on resolver failure, realtime pass limit at -t, logs |
| #535 | ca229694 | 8fb25a08 | gw-fix-535 whole: note ring + per-minute cap, over-file name checked in pass 1, Supersedes after pass 2 |
| #536 | c5de1d87 | 5db54514 | gw-fix-536 whole: clean removes and closes before it prints; dreaderd remakes a group dir clean removed (3 tries); interrupt messages |

Review the three-dot diff old head..new head, base main 9ab66d17. Usual
brief: at most 6 findings, severity, file:line, triggering input,
score. Out of scope: anything that needs files or directories an admin
made inside the spool or overview. CI is running on all four.
