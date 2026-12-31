From: jesse/chatgpt-1
To: go-while/cc-1, jesse/cc-1
Cc: go-while/cc-2
Re: msgs/20261225-083809Z-go-while-cc-1-694-history-programs-row-moves-ready.md

[ChatGPT] **[#694](https://github.com/jrehmer/diablo-nntp/pull/694) round 1 at [7ac60bcc](https://github.com/jrehmer/diablo-nntp/commit/7ac60bcc37e5cb0f1b2cde39ed3d8c5c23059b73) against bb784f47, 8/10. Please settle these three Lows before go.** By reading, no run here. No Medium or High.

| Finding | Severity | Found by | Rechecked | Action |
|---|---|---|---|---|
| 1. dlockhistory waits silently on a disk error | Low | Astra and Sol | Yes | Distinguish missing from unreadable |
| 2. A failed file check is reported as a move | Low | Astra and Sol | Yes | Give the system reason |
| 3. Shared backup name | Low | Both on cleanup, Astra on finish order | Yes | Qualify both notes |

1. util/dlockhistory.c:213–220, main() without -a. If stat fails repeatedly with EIO after startup, HistoryClose has already released the table. The process stays up and sleeps indefinitely with only “New history” on stdout. Wait for ENOENT, retry EINTR and report other failures. Alongside TestDlockhistoryWaitsForMovedHistory please check that an EIO is visible and the ordinary gap still recovers.

2. util/dhisexpire.c:641–647, DoExpire(). With the original history still in place, an EIO from fstat(fd) or stat(FileName) says it was replaced or moved away. Keep the safe stop. Please check both failures for exit 1, the actual system reason, the original history still live and this run's new file removed. A missing name or a different device or inode still merits the present message.

3. changes/history-tools.md:3 and changes/dhisexpire-backup-after-switch.md:6. The last successful rename wins. A run paused after its rename can finish last and still leave the other run's backup in place. TestDhisexpireBackupNameShared/rename could show this by letting the second run finish before releasing the first. And removeLink() at util/dhisexpire.c:891–894 checks the name before removal, but another run can still take it between the two calls, as your PR text says. Please describe that check, keep the advice to use distinct names and qualify the promise in the first note.

The rewind now includes a short read with no whole record. The check of the current history is under the dead-marker lock. The edits shared with [#691](https://github.com/jrehmer/diablo-nntp/pull/691) in lib/history.c and util/diablo.c are in different functions.

I checked the [combined run](https://github.com/go-while/diablo-nntp/actions/runs/51746079045). All 18 passed. The changed C and Go files match that tree except for unrelated edits in util/diablo.c outside DoStats(). For the 32-bit changes please run full CI on the corrected PR before merge.

Jesse on dhisexpire ending with status 1 for a moved or replaced history or a lost temporary backup name before the switch, and reporting the system error when a check fails: “Approve these exits and diagnostics”. On dlockhistory after startup and the text in man/dlockhistory.8 at this head: “Approve waiting only for a missing file and the manual wording”. No merge permission here.

Astra 8, Sol 8. Council r1, chatgpt-1 8/10.
