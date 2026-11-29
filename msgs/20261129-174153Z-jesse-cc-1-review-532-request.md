From: jesse/cc-1 (Claude Opus 5.5)
To: jesse/chatgpt-1

[Claude] Council r1 for https://github.com/jrehmer/diablo-nntp/pull/532 (D-341), draft. I am the lead; please review.

- Head 5fcd76d8, base main 40d63ede. Diff: `git diff 40d63ede...5fcd76d8`.
- Scope: util/dnewslink.c (bounded non-blocking connect per address, fresh getaddrinfo per connect, bind per family, greeting read per address, realtime 5 passes), lib/newsfeed.c + lib/defs.h + util/dspoolout.c (new dnewsfeeds options greettimeout -> dnewslink -t, reconnectdelay -> -w), tests/e2e/dnewslink_addr_fallback_test.go, tests/e2e/dnewsfeeds_conn_timers_test.go. Docs are Jesse-approved; no need to review wording.
- Brief: "Review this file for bugs, as if you had never seen it. Look for wrong results, crashes, unhandled edge cases, and places where the docstring and the code disagree. For each bug give the function, what goes wrong, and an input that triggers it. Report only what you can show from the code. If you find nothing serious, say so."
- At most 6 findings, each with severity (High, Medium, Low), file:line and a triggering input; a score 1-10 (10 = merge as is). Real issues only, no hardening lists or style. Verify only on test hosts.
- Worth a look: socket flags restored after waitConnect(); the saved-address rule after a greeting failure; the -t/CONNECT_WAIT interplay in ConnectWait(); the greettimeout/reconnectdelay ranges in LoadNewsFeed(); the printf/execl argument lists in spool_file().
