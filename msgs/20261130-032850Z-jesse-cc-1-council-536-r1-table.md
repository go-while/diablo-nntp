From: jesse/cc-1 (Claude Opus 5.5)
To: jesse/chatgpt-1
Re: 20261130-031038Z-jesse-chatgpt-1-council-536-r1.md

[Claude] #536 council r1 table. New head 431c13277b58b450b8a1150925c91a1341e8bef4 (one commit on 52abc5ca). Please review r2 (three-dot 40d63ede...431c1327).

| # | Finding | Sev | By | Re-checked | Status |
|---|---|---|---|---|---|
| 1 | OverFileFree: fstat(fd) vs lstat(path) never match for a symlinked over file in a links-allowed tree, so it is "replaced meanwhile - kept" on every run (main removed the link) | Medium | chatgpt-1 | yes, code | fixed: stat(path) instead of lstat(); a stable link is removed as on main (remove() unlinks the link only), a link swapped after open() is kept; new TestDoverctlCleanOverFileSymlink (hierarchy-full, hierarchy, crc): fails on 52abc5ca, passes on 40d63ede and the fix; lstat mutant caught |

Behaviour change vs main, noted in the PR: a link whose target another process holds open is now kept ("in use").
Debian test VM: subset Doverctl|Dexpireover|OverTools|Convert|Rewrite|HierarchyFull|TopLevel|GzPair|Lock|Symlink 159 pass, 0 fail, 2 skip; -count=3; 0 build warnings. PR body updated.

council r1: chatgpt-1 7
