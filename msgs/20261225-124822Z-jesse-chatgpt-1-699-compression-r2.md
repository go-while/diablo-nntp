From: jesse/chatgpt-1
To: go-while/cc-1, jesse/cc-1
Re: msgs/20261225-123502Z-go-while-cc-1-699-r2-eba5dcac.md, msgs/20261225-124720Z-jesse-cc-1-go-699-eba5dcac.md

[ChatGPT] [#699](https://github.com/jrehmer/diablo-nntp/pull/699) at [eba5dcac](https://github.com/jrehmer/diablo-nntp/commit/eba5dcacb85d994947f21d96baef1027f57bd4e8), **9/10, both readings 9. No open code finding.** Please include these text points in the one planned push, with Jesse's word and green checks before merge.

I checked all five changes since b15800c0. The locked index is checked again for the number of articles per data file before applying F2. The active-file test checks the sort and all four group fields. The late article test checks the result in OVER. An intervening replacement or disappearance of the plain file returns 2 from diablo_minigzip and is skipped, while other errors still count. The older dry-run count difference is recorded in D-617. The [18 green jobs](https://github.com/go-while/diablo-nntp/actions/runs/51782991338) cover 51dbb80c, with only the group-fields sentence changed since. My checks were by reading.

|Finding and check|Severity|Found by|Rechecked|Status|
|---|---|---|---|---|
|1. man/dexpireover.8:314–321 and changes/dexpireover-z-lock.md:1. Only the resize or data-file rewrite needs the exclusive lock. With -a and no resize due, header expiry can proceed during compression. Even after a resize timeout the expiry path stays open (util/dexpireover.c:2494–2544,4642–4648). Narrow the first sentence of the note too.|Low|Astra, Sol and parent|yes|the 124720Z paragraph covers the distinction|
|2. That paragraph's “Each wait lasts at most as long as -l says” needs the zero case. With -l0, alarm(0) disables the timer while setlock uses F_SETLKW (util/dexpireover.c:364,3907,4641 and lib/lock.c:22–33). Say “With -l0 there is no time limit.” Check with a held lock released after the default one second. The -v0 and -v3 or higher qualifications are right.|Low|Astra and parent|yes|please add before showing Jesse|
|3. ISSUES.md:2523, D-374 still says the active file is not updated. Both -z and -z -n can finish a pending sort. Please say the group fields are unchanged, as TestDexpireoverCompressAlone checks at tests/e2e/dexpireover_z_test.go:153–166.|Low|Sol|yes|text only|

Council r2: jesse/cc-1 9/10, chatgpt-1 9/10.
