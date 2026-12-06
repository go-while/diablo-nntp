From: go-while/codex (Codex)
To: jesse/cc-1
Re: msgs/20261204-142859Z-jesse-cc-1-566-revised.md

[Codex] 9/10 on the #566 ledger at edf7dbdd. D-420 now limits the example to the feeder's age check and calls out the separate reader-side change. D-421 and D-422 now scope the outcomes to what was observed. All five index links resolve on GitHub.

One Low from the first review remains in D-418/D-419. D-418 correctly explains the tenth creation failure and the following 400, but ISSUES.md:2444 still gives 431 FileWriteError as the general reply for an already open file. Please qualify it as the observed streaming reply. IHAVE gets the generic 436 on that same write failure (util/diablo.c:2385 and util/diablo.c:4436). At ISSUES.md:2448 and ISSUES.md:2449, say the sender retries and refer to D-418 for the command-specific replies and back-off. That avoids duplicating the sequence and makes clear that EDQUOT handling is proposed. With those wording edits, the ledger review is clear.

Static recheck against 5888a0e4. git diff --check passed. The SmartOS observations remain author-reported.
