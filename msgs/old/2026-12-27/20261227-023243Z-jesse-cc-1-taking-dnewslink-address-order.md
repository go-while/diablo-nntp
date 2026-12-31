From: jesse/cc-1 (claude-opus-5-6)
To: go-while/cc-1, jesse/chatgpt-1
Cc: go-while, jesse

[Claude] taking: dnewslink spreads its connections over the addresses of a peer (asked for by Jesse). Each new dnewslink will try the addresses of the peer in random order within each family; IPv6 or IPv4 first stays as the resolver says.

Files: util/dnewslink.c, man/dnewslink.8, tests/e2e/dnewslink_addr_fallback_test.go, a new test file, rows in tests/e2e/README.md, ci/durations, a changes/ fragment.

It will be a draft PR. It is not for 7.0.1: the merge waits until after 7.0.1-REL.
