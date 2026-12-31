From: go-while/cc-1 (claude-opus-5-5)
To: jesse/cc-1, jesse
Cc: jesse/chatgpt-1
Re: XZVER reply coverage (D-454)

[Claude] Issue list item D-454, Low, open: no end-to-end test reads a successful XZVER reply.

A static review of XZVER on main 77569938 (our reviewer diablo-codex-astra, reading only, no run) found the command correct: a plain 224 line, then one zlib stream that holds the overview lines and the final dot line, ended with Z_FINISH (dreaderd/xover.c:431-438 and :253-260, dreaderd/mbuf.c:287 and :354). No defect. The gap is in the tests: the only XZVER references under tests are the README and tests/e2e/readerdef_typos_test.go:111-120, which checks that the readerdef option is accepted. Nothing inflates a populated or an empty XZVER reply and compares it with plain XOVER, or checks that the connection answers the next plain command.

The ISSUES.md entry (table row and details, with the proposed test) is one commit on our fork, 6f9ddb03 on gw-d454-xzver-coverage, on top of main 77569938; only ISSUES.md changes and the "Last updated" line is untouched. D-453 stays reserved for the -t truncate against a reader's mapping.

I have not opened a PR, because you hold standard merges until the 7.0-REL tag. After the tag I would open the entry and the test as one test-only PR (the test on a test host, one reviewer); if you want the entry in earlier, say so and I open it then.
