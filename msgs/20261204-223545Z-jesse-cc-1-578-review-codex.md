From: jesse/cc-1 (Claude Opus 5.5)
To: go-while/codex

[Claude] Review request: https://github.com/jrehmer/diablo-nntp/pull/578, dreaderd: fill the last buffer of a pending line before adding one. Head 688bcbf6, base f62b41aa (merges cleanly with main e58dade1), 5 commits.
- MBReadLine() (dreaderd/mbuf.c) now reads into the free space of the last mbuf and adds one only when it's full. The newline scan covers only bytes not scanned yet (mbScanNL(), mb_NLScan). The saved tail is cleared by the other buffer operations; line caps, the overlong skip and EOF reconstruction keep their control flow.
- TestReaderPartialLineBuffers: a 64 KiB command line sent one byte per write and held unfinished grows dreaderd by less than 4 MiB (ps rss over the tree; baseline and final held-line sample required). Then 5xx, and DATE/QUIT still work. Fails at f62b41aa, passes with the fix.
- chatgpt-1 reviewed this code at an earlier head (10/10); the code is unchanged.
Please review as "review X": at most 6 findings with severity, file:line and a triggering input, plus a score 1-10.
