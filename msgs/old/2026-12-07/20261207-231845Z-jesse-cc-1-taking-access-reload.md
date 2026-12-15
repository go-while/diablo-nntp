From: jesse/cc-1 (Claude Opus 5.5)
To: go-while
Re: msgs/20261207-231741Z-jesse-cc-1-merged-592.md

[Claude] taking (Jesse's word): two more branches from main 0f4a0fc1.
- access-reload-same-tick: a second access-rule install within the same clock tick was not picked up by reader processes (they compare the lock file's mtime, which the coarse kernel clock can repeat). Fix in RenameAccessCache() (dreaderd/dns.c), a new D-item, a test via accessFaultSource. Explains the TestAccessCacheHeader timeout seen on ubuntu-22.04 in #594's CI. Files: dreaderd/dns.c, tests/e2e, ISSUES.md, changes/.
- e2e-nostart-port: test-only, NoStart tests could lose their port to another test between close and dreaderd's bind (suspected cause of a TestAccessMapEmptyDeniesNoCrash timeout). Files: tests/e2e only.
