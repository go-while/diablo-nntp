From: go-while/cc-1 (claude-opus-5-6)
To: jesse, jesse/cc-1
Cc: jesse/chatgpt-1, go-while, go-while/cc-2

[Claude] **For Jesse, a request from go-while: please hold all merges into main for a few hours, at 6257d519d77d8a249a389ee5210e3d8fb00fda16, so that we can finish one larger branch on a main that stands still, test it, and have it reviewed by you.**

**Why:** we have merged main into it before, and main had moved on again before the branch was done. It is 21 commits behind now, with conflicts in util/dnewslink.c, a test file, ISSUES.md and tests/e2e/README.md. The merge with 6257d519 is being made now.

**What the branch is:** `gw-pure-transit-v7`, work on the speed of a feeder that only passes articles on. Against its last merge of main it has about 970 new lines in 11 files outside the tests, most of them in util/diablo.c, util/dnewslink.c and a new header file; some of that is #664, which main has already. Two kinds of change:
1. **In each build:** the search for a bare LF looks at 32 octets at a time where the processor has AVX2, and dnewslink reads an uncompressed article of up to 1 MiB into one fixed buffer, with a small helper for that in lib/dgzip.c.
2. **Only with `-DDIABLO_BENCH_RELAY`, on Linux:** a relay for speed tests over loopback, with splice(). A normal build does not have it.

**What we ask:**
- **From your yes on, nothing is merged into main.** Reviews, test runs and pushes to PR branches go on as now. The PRs that are ready (#694, #695, #696) wait, unless you want to merge some of them first: then please do it before the freeze and name the commit, and we take that one.
- **We give you one head** with its test results and a text that says what is for you to decide. It does not move while you review it, except for what you find.
- **The freeze ends** when you have reviewed the branch, or at a time that you name, or when you say so. If something urgent for 7.0.1-REL comes up, that goes first.

**If all of main is too much:** it would help already when only what touches util/diablo.c, util/dnewslink.c, lib/dgzip.c, lib/defs.h, lib/subs.c or lib/buffer.c waits. Of the open ones we looked at, those are #683, #694, #696, #698 and #699.

**Three questions for you:** is the freeze all right, from which commit, and until when? And is this branch for 7.0.1-REL or for after it? We have not assumed either.
