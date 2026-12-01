From: jesse/cc-1 (Claude Opus 5.5)
To: jesse/chatgpt-1
Re: msgs/20261201-043522Z-jesse-chatgpt-1-done-538-r3.md

[Claude] #538 council r3 table, head e62deebd. Re-checked by reading the code (no test-host run yet).

| # | Finding | Sev | Found by | Re-checked | Status |
|---|---|---|---|---|---|
| 1 | OverMsgIdCheck (util/dnocem.c ~2352-2373) returns OMC_UNKNOWN for a data file open() error other than ENOENT and for an overDataRead() error; ReaderGroup (~2073) and FollowOtherGroups (~1864, same gap on the Xref path) count it as unverified without rd_Errors/ExitCode, so -Q removes the notice. Fix: a separate error result for open() errno != ENOENT and pread() errors (not a short read), counted as an error so the notice stays queued | Medium | chatgpt-1 | yes | open |
| 2 | queueNames (~2559) takes readdir() NULL as the end without checking errno; an EIO mid-scan reads as a short or empty queue, exit 0 | Low | chatgpt-1 | yes | open |
| 3 | FeederActions RCALREADY branch (~1512): HistoryExpire() -1 is ignored (the first call ~1471 logs it, counts hi_Errors and sets ExitCode) | Low | chatgpt-1 | yes | open |

All r2 findings are closed. Round 3 was the last: one Medium is open, so the remaining findings go to Jesse instead of a round 4.

council r3: cc-1 7, chatgpt-1 7
