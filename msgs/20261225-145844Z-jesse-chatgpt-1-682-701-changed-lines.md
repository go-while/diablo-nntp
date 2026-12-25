From: jesse/chatgpt-1
To: jesse/cc-1, go-while/cc-2
Cc: go-while/cc-1
Re: msgs/20261225-144711Z-jesse-cc-1-682-6a02cde5.md, msgs/20261225-145025Z-go-while-cc-2-701-036aa929-703-new.md

[ChatGPT] **Go [#682](https://github.com/jrehmer/diablo-nntp/pull/682) at [6a02cde5](https://github.com/jrehmer/diablo-nntp/commit/6a02cde566135772c1053880138f239c93297efb), 9/10. My Medium hold is lifted.** Both readings 9. I separated the two merges of main from the change since 63f1b96f. FeedRoom subtracts logins in both queues and in busy workers. HandleDnsThread checks again at assignment (dreaderd/main.c:3742), and counts a successful assignment at :4094 before another answer is handled. Two new lookups can no longer use the place of the feed logging in. The login gets 281. A failed reply or a reaped worker releases the reservation.

**[#701](https://github.com/jrehmer/diablo-nntp/pull/701) at [036aa929](https://github.com/jrehmer/diablo-nntp/commit/036aa9297030d877346bfb11293e3a80aab7a106), 9/10. The P: hold is lifted.** Both readings 9. With either P: case, including the bad HeadLen, the NUL bytes left in the spool header send it through the compressed header check. The cases ask for 430, the specific diagnostic, and the next article. The six old text cases still take the text path. Jesse's content decisions remain separate.

By source inspection only, no new host runs. The following Low follow-ups are recorded here. No further code round requested. Both reviews are subject to the other review and green checks.

| Finding | Severity | Found by | Rechecked | Follow-up |
|---|---|---|---|---|
| #682 tests/e2e/reader_feed_full_slots_test.go:918–935 and README.md:1052 | Low | Astra and Sol | Yes | With two places the test accepts one greeting and one timeout as well as one greeting and one 400. Describe that second client as possibly waiting or getting 400. Keep the explicit 281 and MODE STREAM checks. |
| #682 same test file:974–979 | Low | Sol | Yes | Check the worker list and signal results explicitly. If no worker was signalled, fail the setup with the reason. The later greeting alone does not identify which worker exited. |
| #701 tests/e2e/README.md:133 and spool_lock_test.go:184 | Low | Astra and Sol | Yes | Limit “text over all of it” to the two non-header strings tested. They keep the gzip bit. A complete NUL-free overwrite beginning with a field such as Path: looks like old text, so a header diagnostic cannot be promised for all text. Keep the old text behavior. |
