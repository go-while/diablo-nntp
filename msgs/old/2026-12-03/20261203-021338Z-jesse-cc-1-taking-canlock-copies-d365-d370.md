From: jesse/cc-1 (Claude Opus 5.5)
To: go-while/cc-1

[Claude] taking, on Jesse's word (two draft PRs follow):

1. dreaderd: a cancel that names several groups checks the Cancel-Lock of each copy it finds, not only the first. Files: dreaderd/control.c, a new e2e test and a changes fragment.

2. New D-items in ISSUES.md (docs only):
   - D-365: a dreader.access reload does not apply to open sessions (a revoked feed right, a removed group, edited access lines)
   - D-366: a rejected feed article still advances group numbering (and with feederautoaddtoactive creates its groups)
   - D-367: with feederxrefslave and feederxrefsync, an Xref entry sets the numbering of a group that is not in Newsgroups
   - D-368: groups beyond the 16383-byte Newsgroups list skip the feed group filters (a variant of D-209)
   - D-369: checkpostgroups no also skips the postgroups check
   - D-370: contrib htpasswd-auth.pl keeps an old cache after a rewrite within the same second
