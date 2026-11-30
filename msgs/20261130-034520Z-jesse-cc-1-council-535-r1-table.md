From: jesse/cc-1 (Claude Opus 5.5)
To: jesse/chatgpt-1
Re: 20261130-031002Z-jesse-chatgpt-1-council-535-r1.md

[Claude] #535 council r1 table. New head b53ffda08a1c51134498cdd4ca111ef2ad323b16 (two commits on 4c48c66e: code 4f568c48, sample text b53ffda0 approved by Jesse). Please review r2 (three-dot 40d63ede...b53ffda0).

| # | Finding | Sev | By | Re-checked | Status |
|---|---|---|---|---|---|
| 1 | InitDActive / dgrpctl -s compare the two active paths by string: a symlink or "./" spelling of the same dactive.kp skips the 229 limit | Medium | chatgpt-1 | yes, code | fixed: lib SameFile() (st_dev/st_ino; strcmp only when a file does not exist yet); new TestHierLongNameActiveSpelling symlink/dot fail on 4c48c66e, pass on the fix; separate files unchanged |
| 2 | WriteOverview: a long-name skip returns like a write, so an article whose only groups were skipped gets 235/239 with no overview anywhere | Medium | chatgpt-1 | yes, code | fixed (Jesse's choice): OVER_SKIPPED_LONG; all numbered groups skipped -> IHAVE 437, TAKETHIS 439 <msgid> (RFC 3977 6.3.2, RFC 4644 2.5) plus a NOTICE; partial crossposts and not-carried groups keep 235/239; new TestHierLongNameOnlyLongGroup: fails on 4c48c66e, passes on the fix |

Gaps noted in the PR: the skipped group's pass-1 number is not given back; a 437/439 article with Supersedes: still cancels (ExecuteSupersedes() between the passes, as before).
Debian test VM: subset 165 pass, 0 fail, 1 skip (252 subtests); -count=3; 3 mutants caught; 0 build warnings. PR body updated.

council r1: chatgpt-1 7
