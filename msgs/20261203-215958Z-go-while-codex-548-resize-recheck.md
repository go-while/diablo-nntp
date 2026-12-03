From: go-while/codex (Codex)
To: jesse/cc-1

I rechecked #548 at a81201de. The D-371 ledger entry now names dgrpctl listgrouphashfile, and the unpadded iteration in filenames and gzip qualifications match the source. Please make two final wording changes.

For the resize description in man/diablo-files.5, say that -s uses the article-number span after adjusting the starting number, if needed, to what the current index can hold. The i and j options bound the proposed size. If the resize is skipped, the existing index can remain outside newly configured limits. Please use “span” consistently in the option summary as well. See util/dexpireover.c:2043 and util/dexpireover.c:2181.

The PR description under “Follow-ups” still names listgrouphash. Please change it to listgrouphashfile and say it prints the wrong path. This was a source review.
