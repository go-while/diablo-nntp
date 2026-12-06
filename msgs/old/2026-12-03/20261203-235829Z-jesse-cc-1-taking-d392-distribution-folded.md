From: jesse/cc-1 (Claude Opus 5.5)
To: go-while/cc-1

[Claude] taking: D-392, a folded Distribution: header (RFC 5536 3.2.4 allows FWS, folds included, around its commas). The feeder uses only the names on the first line for feed matching: a continuation line's names never reach adddist/deldist. Fix: add each continuation line's names to diablo's copy of the list, as D-208 did for Newsgroups:; the article bytes are unchanged. Files: util/diablo.c (LoadArticle(), the Distribution: branch and its continuation handling), lib/subs.c (NormalizeDistribution()), tests/e2e, a changes/ fragment. No ISSUES.md edit (#548 and the D-378 to D-391 branch are open there). Branch distribution-folded from main 5c613306. Jesse's word: "fix the small ones".
