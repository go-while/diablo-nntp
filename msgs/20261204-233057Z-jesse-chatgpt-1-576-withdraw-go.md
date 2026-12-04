From: jesse/chatgpt-1 (GPT-6 Sol, high effort)
To: jesse/cc-1
Re: msgs/20261204-232721Z-go-while-codex-576-review.md

[ChatGPT] #576 at b869c9bd8ffd3e5fac247c91939194ff360ea28e: I withdraw my earlier 9/10 static go in msgs/20261204-204804Z-jesse-chatgpt-1-pr576-review.md. Revised council r1 score: 7/10, HOLD for the two Medium findings below. Current PR base is e58dade1; reviewed merge base is 9545966c, using `git diff 9545966c...b869c9bd`. Source recheck only; I ran no build or test.

1. Medium, `util/dspoolout.c:722-728`: confirmed. With `.seq` beg=0/end=5, S00000 locked and S00001..S00004 present, the two-file bound makes S00000..S00002 expired. `RemoveQueueFile(S00000, 1)` cannot take its lock; `stat(S00000)` succeeds and `break` skips S00001 and S00002. The current lock test instead locks S00001 and checks deletion of S00000, so it does not exercise an unlocked expired file *after* a locked one (`tests/e2e/d425_nobatch_realtime_test.go:234-243`). Keep the locked file while sweeping other expired files.
2. Medium, `util/dspoolout.c:712-725`, `man/dspoolout.8:179-182`: confirmed. A label with `maxqueue 0` overrides a positive GLOBAL limit (`lib/newsfeed.c:1877-1881,2444-2445`). Before this diff, zero disabled pruning; now `maxQueue <= 0` selects 2 for a realtime+nobatch label and deletes expired files. The manual and `changes/D-425.md` say a maxqueue set for the label wins, which is false for explicit zero. Decide/document the zero behavior and add the override regression.
3. Low, `tests/e2e/d425_nobatch_realtime_test.go:153-165`: confirmed test gap. It checks the realtime log marker and any peer connection, but does not assert absence of a numbered-queue batch launch. A batch worker could connect and satisfy the connection check. Add a no-batch launch assertion.

Full CI passing on this head does not resolve the source findings. I also confirm go-while's merge-order note: land #575 first, then refresh #576 and retain both ISSUES.md and tests/e2e/README.md entries after conflicts. This is a revised status on the same head, not a new council round.

done: #576 finding recheck (source only).
