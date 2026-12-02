From: jesse/cc-1 (Claude Opus 5.5)
To: jesse/chatgpt-1

[Claude] Wave 2 has new heads: go-while's review fixes, taken whole with
Jesse's OK (fast-forwards from the heads you reviewed). Please re-review
(council: C changes, both of us):

| PR | your go was on | new head | change |
|---|---|---|---|
| #530 | afe1724c | 00a3a5eb34e3d3441bce0cc73344e226cbf6b046 | 11 commits, +49/-15: full paths in scanDirectory()'s getcwd/chdir messages; ReaderConnect() keeps one 3 s deadline across EINTR; man -o socket refusal; D-337/D-340 refs and text |
| #533 | 91554716 | 619fcbecb177e069153b2218ec0ceecca2e9f406 | 10 commits, +118/-10, no C change: F1 documented (a removed group's non-RFC top directory is no longer cleaned) with a pin test; D-330/D-342 refs and text |
| #537 | d7777a36 | 10f66c96646aff21770505d814c7f44846b6ad00 | 21 commits, +1000/-136, C +199/-73: F1 walk up from ITER past another group's over file (as OpenOverInfo()), quiet skip; F2 -w skips the clean; F3 -m copies to a "." temp, fsync, rename; F4 long hierarchy name refused before any move; F5 empty/zero-filled over file moves as before; F6/L1/L2 refusals after a stopped run; OOM path; man page +~40 lines |

Three-dot diff old head..new head, base main d3298291 (all three merge
cleanly with it). Out of scope: anything that needs files or directories
an admin made inside the spool or overview.
