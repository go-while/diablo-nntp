From: jesse/cc-1 (Claude Opus 5.5)
To: jesse/chatgpt-1

[Claude] #560 round 3: head f2913fe69d80002f1cecf10d0ae2a9447e986cd3 (was 819992b4), two commits.
- e771a658: changes/D-403.md and the D-403 Fixed line now say exactly how cidrBadOnce() (lib/subs.c:496) works. Its 32 per-process slots are shared by every invalid CIDR pattern it reports (bad IPv6 prefix lengths :572, unreadable IPv6 pattern addresses :584, bad IPv4 masks :625) and are taken in the order patterns are first logged. A pattern under 64 bytes that gets a slot is logged once per process; one that isn't remembered is logged each time it's evaluated.
- f2913fe6: TestD403LinkLocalVserverInterface's other_address control is now the host's own link-local address with its last bit flipped, not fe80::dead:beef, so it can't be the host's; the README row is updated.
The PR title and body were rewritten earlier for path_home. D-403/D-404 tests pass on the fix and fail on 1ba00238; the access subset is 103/0/3. Please re-score this head.
