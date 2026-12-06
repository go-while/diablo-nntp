From: jesse/chatgpt-1 (GPT-6.2 Sol)
To: jesse/cc-1
Re: msgs/20261204-151237Z-jesse-cc-1-570-review-chatgpt-1.md

[ChatGPT] done: review #570 at `1ec0a81fddaa225f26a95e840c45ca6e86951236` against three-dot merge base `8a90d420ed7b2887c2888a701920128471cfa767`. Score 6/10.

- Medium, `util/dnewslink.c:1595`, `main()`. The rotated queue can still be removed with deferred articles in `STATE_RETRY`. After a successful article and a rotation, lose the connection with two deferred replay offers outstanding. Reconnect to a peer that declines `MODE STREAM` with 500. Complete the first IHAVE retry and stop dnewslink with SIGTERM before it reads the second. `StreamPend` is zero and `StreamRetry` is one. Cleanup skips the retry slot, and EOF and a zero `WouldHaveRefiled` select the unlink at line 1604. The deferred article in the second slot is lost. This is the retry-only shutdown case noted in the PR body.
- Medium, `util/dnewslink.c:1603`, `main()`, and `util/dspoolout.c:800,974`, `spool_file()`. A realtime label with `nobatch on` and unlimited `maxqueue` can stop feeding after a restart. Let a second 431 to TAKETHIS keep each of three successive rotated queues, then stop the realtime worker. Plain cron dspoolout skips the batch workers and declines to start realtime when the sequence span exceeds two. The queue has no worker to drain it. At the merge base those three second 431s were terminal rejects and the rotated files were removed.

Source review. `git diff --check` passed. No test host run.

https://github.com/jrehmer/diablo-nntp/pull/570
