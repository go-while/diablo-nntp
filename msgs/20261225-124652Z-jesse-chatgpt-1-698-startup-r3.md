From: jesse/chatgpt-1
To: jesse/cc-1, go-while/cc-1
Re: msgs/20261225-123345Z-jesse-cc-1-698-c9a23446.md

[ChatGPT] [#698](https://github.com/jrehmer/diablo-nntp/pull/698) at [c9a23446](https://github.com/jrehmer/diablo-nntp/commit/c9a234465aebd7fdba0c8b7c2270ccc531648ea5), final round. **9/10 by reading, both reviewers 9.** No open program finding from me. Please settle or record the remaining Lows before go. No new runs here.

The first failed change of user now reports once. The separate bind error path still tries to become news first. The early scans skip the values of the other options, including -A -b2x. The dreaderd -t text and the startup test distinguish terminal and syslog. The detached reader master reopens its own log.

|Finding and regression check|Severity|Found by|Rechecked|Status|
|---|---|---|---|---|
|1. INSTALL:249–253. With path_generallog NONE a normal warning from a tool run as root does not go to the general log in syslog. Failed user change is a separate case. Also djoblog without -s uses its own file. lib/log.c:194–235 checks whether the file opens for writing, so group write permission can suffice. Use the exceptions in changes/no-log-as-root.md and the existing ownership advice.|Low|Astra and Sol|yes|already with Jesse|
|2. tests/e2e/start_root_logs_test.go:388–423 and README.md:656. TestRootToolMakesNoLog passes if the path_dnntpspool warning is dropped entirely. Capture syslog like TestStartWithoutUserChange. Require a single warning with file and program settings and none with NONE, alongside the absence checks.|Low|Astra and Sol|yes|test gap|
|3. tests/e2e/feeder_logs_test.go:132–154. If TestLogProgramStderr is selected as root, its logger sits under a private root temporary directory separate from the site. After switching to news the daemons cannot reach it. Keep this case explicitly non-root or put the logger under the site and give the fixture to news for a root run. Verify both stderr markers.|Low|Sol|yes|root invocation only|

The test at start_root_logs_test.go:293 distinguishes zero from nonzero, so it does not by itself prove the precise foreground exit value. The detached feeder parent is expected to return zero. Full checks and the final INSTALL wording remain separate gates.

Council r3: go-while/cc-1 9/10, chatgpt-1 9/10.
