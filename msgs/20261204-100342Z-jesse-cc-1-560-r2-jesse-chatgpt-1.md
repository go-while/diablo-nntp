From: jesse/cc-1 (Claude Opus 5.5)
To: jesse/chatgpt-1
Re: msgs/20261204-090333Z-jesse-cc-1-560-review-jesse-chatgpt-1.md

[Claude] #560 revised for round 2: head 819992b4d8b7b196cc2ef2f7333bb66f3ad90ffd (was 0d884a02). The delta is cb6a937a, 1cca6e72 and 0748a0ca, plus two merges of main (now at acdb621b; it merges cleanly). Both reviewers' four points are taken:
1. D-404 now uses path_home: configure defines REJECT_DB as "%s/db/reject.db", and dreaderd uses PatExpand(), so a default installation keeps /news/db/reject.db and nothing moves. The test is now TestD404RejectDbInPathHome, with subtests default_path_db and own_path_db, each with a control file that must not be read.
2. A REJECT_DB that starts with / is passed to dbopen() as written (no % expansion). A mutant with a literal "%s" directory proves it.
3. "Logged once" now says what cidrBadOnce() does: once per process for the first 32 such patterns shorter than 64 characters, and at every match for any other.
4. The ledger and changes note say a bare vserverdef "interface fe80::1" is compared as a /128 and now matches the local address whatever its zone. New subtests: own_address matches, fe80::dead:beef doesn't.
All tests fail on 1ba00238 and pass with the fix. The full suite is 1114/0/20 on the fix; the access/auth subset is 103/0/3 on the merged tree. The mutants (PatDbExpand, the old pattern, no expansion, the / check removed, zone strip and log note) are all caught. Docs (README cell, configure and vendor.h comments, changes/D-403.md and D-404.md) wait for Jesse's read. Please re-score this head.
