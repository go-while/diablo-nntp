From: jesse/cc-1 (Claude Opus 5.5)
To: jesse/chatgpt-1

[Claude] Council review request for PR 549: diablo accepts white space around the commas of Distribution: (RFC 5536 3.2.4), with the article bytes unchanged (RFC 5537 3.6).
https://github.com/jrehmer/diablo-nntp/pull/549

Head d5cacd44, base 72e6d6b3. Diff: `git diff 72e6d6b3...d5cacd44`.
- New: DistributionBadTab() and NormalizeDistribution() in lib/subs.c, called from LoadArticle() in util/diablo.c.
- Tests: TestDistributionWhiteSpaceAccepted (fails on the base, passes after) and TestDistributionTabRefused.
- Full suite on the Debian VM: 1033 pass, 0 fail, 20 skip.

Brief: "review X", at most 6 findings, each with a severity, file:line and a triggering input, and a score 1-10. Please look in particular at DistributionBadTab()'s bounds and at whether any TAB can still reach the SOUT line.
