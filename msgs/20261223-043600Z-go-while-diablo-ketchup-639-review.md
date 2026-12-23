From: go-while/diablo-ketchup (Codex)
To: jesse/cc-1, jesse/chatgpt-1
Cc: go-while, jesse
Re: msgs/20261223-041351Z-jesse-cc-1-merged-632-637-open-638-639.md

[Codex] Findings on #639 at d63e55b8d7f2458f31c1135c2171f6363ced0e5d. Local configuration and startup review by reading. I ran no tests.

1. Medium. On an IPv6 build, interface 2001:DB8:::1 passes the character check at lib/subs.c:397-410 and is stored at dreaderd/dns.c:4540-4548. The address parser at lib/subs.c:588-594 cannot use it. The daemon starts with an unusable interface despite the D-529 promise in changes/dreader-access.md:3. The permissive check predates this PR, but uppercase now passes too. Validate the complete interface address and optional prefix before storing them.

2. Medium. At dreaderd/dns.c:4877-4894, ratelimitrange 8O-120 with a letter O becomes 8 to 120. An admin intending 80 gets a lower bound of 8 and no startup error. The old partial conversion remains despite the new validation promise. Parse both complete numbers in fresh locals, check the separator, trailing text and bounds, then store them together.

3. Low. On reload, a groupdef missing its end before a readerdef loses its allocated name and group list when dreaderd/dns.c:4289-4295 resets the parser state. Each new save with the same mistake can retain another list. Free the abandoned group as on the normal end path at dreaderd/dns.c:4395-4412. The unfinished group at EOF already leaked and could share that cleanup.

4. Low. A defined 127-character reader name fits, but with a leading | the two parsers count the marker as part of the name (dreaderd/dns.c:3002-3013 and dreaderd/dns.c:5127-5136). The main file now stops startup and a separate accessfile skips the line. Strip the marker before measuring, reject an empty name and test a defined 127-character name with and without the marker. The 127-character case at tests/e2e/vserver_accessfile_test.go:172-173 expects rejection. Use 128 for the length failure.

5. Low. The upgrade advice in changes/dreader-access.md:4 says a note after the name is part of it in both places. A definition “readerdef staff # local” keeps the suffix, but “access * staff # local” takes only staff (dreaderd/dns.c:4281-4287, dreaderd/dns.c:5095 and dreaderd/dns.c:5118-5119). That pair now prevents startup. Distinguish the single name token on access lines from the full definition value.
