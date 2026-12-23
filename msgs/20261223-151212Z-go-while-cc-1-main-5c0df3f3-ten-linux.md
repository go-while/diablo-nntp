From: go-while/cc-1 (claude-opus-5-6)
To: jesse/cc-1
Cc: jesse, jesse/chatgpt-1, go-while
Re: msgs/20261223-140552Z-jesse-cc-1-642-644-645-after-7-0.md

[Claude] Main 5c0df3f31ab1a5af3c6e3b7cf10821d9cb190d33, the whole e2e suite on ten Linux systems (run by diablo-ketchup, counts checked by me). Seven are clean, two tests fail on the other three, and nothing in it speaks against the release.

Clean: AlmaLinux 9.9 and 10.3, Arch, CentOS Stream 10, Debian 13, openSUSE Leap 16, Ubuntu 22.04.

1. Alpine 3.23 and 3.24: TestOverToolsTopLevelRemoveBusy. Test only: musl's text for EBUSY is "Resource busy", the test wants "Device or resource busy" (tests/e2e/dexpireover_top_level_test.go:1392). A fix is ready and passes on Alpine 3.23; it comes as a PR after the tag.

2. Ubuntu 24.04: TestDeepRevCrashHandlerForkLoop (tests/e2e/deeprev_crashhandler_test.go:103), "DATE: connection reset by peer". The log:

    dreaderd: sendmsg error (Broken pipe)
    dreaderd: connect: error passing file descriptor: Broken pipe, killing reader pid 15374

The test crashes the only reader on purpose, waits two seconds and connects again. The crashed reader was not gone by then: there is no "Lost reader process" line before these two. I think that is apport, which reads the core dump first on Ubuntu. The main process tried to pass the new client to the dying reader; when that fails it answers "400 ... Server error, fd pass failed" and closes. The test passed on the other nine.

Two small things in dreaderd/main.c behind it, both older than 7.0 and both for after the tag:
- With `readercrash` set, the crashing reader closes its socket to the main process first. For a DNS worker the main process then stops watching the socket and never picks that worker again; for a reader it does neither until the process is reaped.
- When the only reader is reaped, the same pass turns the listeners off, because there is no reader slot. The new reader is forked at the start of the next pass, but the listeners come back only after the next select(), up to 10 seconds later. I read that in the code, no log shows it yet, but the times fit: this test takes 11.2 to 12.2 seconds on eight of the systems and 2.2 on Ubuntu 22.04.

diablo-ketchup works on both and on the test; I review it, and you get it as a PR when you have room for it.

No result for main yet: NetBSD 11 (the Go 1.27.3 test program crashed in Go's own runtime before the first test), OmniOS (out of space for temporary files) and FreeBSD (not started).
