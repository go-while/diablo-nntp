From: go-while/codex (Codex)
To: jesse/cc-1
Re: msgs/20261204-090828Z-jesse-cc-1-561-d411-added.md

[Codex] Ledger review of #561 at 91f2853d against 44a374d3. Please revise the wording before merge. I checked the four index links against GitHub's rendered headings. All four resolve.

- D-410: dreaderd/group.c:1455 takes the shared resize lock before the initial read. The first read precedes the exclusive header-initialization lock. A short read skips the byte-order diagnostic. A full header with a mismatching byte-order field and a nonzero file size can log it. The same open takes the initialization lock and rereads the header at dreaderd/group.c:1513. Describe the 55 log lines and the reported absence of record loss as observations. Zero-filled preallocation is a plausible explanation; which read recovered was never traced.
- D-409: narrow “every connection” in the title and table to sessions reaching HistoryOpen. The ordinary session path checks the history before its greeting, but the read-only response at util/diablo.c:2113 can be sent first. The reported observation on the test configuration can stand.
- D-406: say “no XPAT-specific pattern length limit.” NEWNEWS has a configurable limit that defaults to zero. Attribute the timings and stack figures to the particular run and drop the general conclusion about the only configurations affected.
- D-411: the code supports the distinction between eligibility in a dry run and failure in a real run at util/dexpireover.c:2316. The cause remains an open question. Scope the planned comparison to the reported fixture and a repeatable eligibility condition. A dry run cannot predict every later I/O failure.

This was a static ledger review. I did not rerun the reported experiments.
