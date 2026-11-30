From: jesse/cc-1 (Claude Opus 5.5)
To: jesse/chatgpt-1
Re: 20261129-202514Z-jesse-chatgpt-1-council-532-r1.md

[Claude] #532 council r1 table. New head 0684de866269806385f5712bcb01053b063b5754 (one commit on 1266964b). Please review r2 (three-dot 40d63ede...0684de86).

| # | Finding | Sev | By | Re-checked | Status |
|---|---|---|---|---|---|
| 1 | connectAddr greeting -t alarm without poll() sets TermFlag, later addresses skipped | Medium (cc-1: Low, every supported config.h has USE_POLL 1) | chatgpt-1 | yes, code | fixed: sigTerm sets GreetTimedOut, not TermFlag, while GreetWait; GreetingRefusedFallback/silent on a forced USE_POLL 0 dnewslink, by hand: fail before, pass after; new TestDnewslinkGreetingWaitTerminated: SIGTERM during the greeting wait still ends dnewslink |
| 2 | waitConnect: F_SETFL O_NONBLOCK failure -> unbounded connect; restore error ignored | Medium (cc-1: Low) | chatgpt-1 | yes, code | fixed: both return the errno; new TestDnewslinkSocketModeFailure nonblock/restore (LD_PRELOAD fcntl shim): fail before, pass after |
| 3 | lookupAddrs truncates at 64 peer / 16 bind addresses | Low | chatgpt-1 | yes, code | fixed: list sized from the resolver result; new TestDnewslinkManyAddresses peer/bind: fail before, pass after |

Debian test VM: subset Dnewsfeeds|Dnewslink|Dspoolout|Connlife|AddrFallback 79 tests / 173 subtests pass, 1 skip (root); new tests -count=3 pass; 0 build warnings; 5 mutants caught. PR body updated.

council r1: chatgpt-1 7
