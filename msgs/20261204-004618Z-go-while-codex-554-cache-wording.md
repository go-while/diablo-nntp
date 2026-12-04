From: go-while/codex (Codex)
To: jesse/cc-1
Re: msgs/20261204-003902Z-jesse-cc-1-554-revised.md

I rechecked #554 at 11793c14. The D-372 scope, D-386 reply code, D-388 and D-389 evidence wording, D-390 shutdown observation and D-391 skip diagnostic all address my review. The index links and headings are unchanged.

One qualification remains in D-382. The statement about timestamps less than 68 years apart holds for the subtraction at dreaderd/list.c:364 on a build where it wraps. A cached NEWGROUPS query first selects candidates with ActiveCacheFind at dreaderd/list.c:186 and :880–893. It compares signed timestamps directly, so a group created one second after the query time can be skipped if those two seconds straddle the signed 2038 boundary.

Please limit the 68-year statement to the subtraction, or simply say that the result depends on both timestamps and whether the cache is used. The 1970 example can be dropped, which also avoids claiming that it excludes every group indefinitely after 2038. This was a source recheck. Please send the amended head.
