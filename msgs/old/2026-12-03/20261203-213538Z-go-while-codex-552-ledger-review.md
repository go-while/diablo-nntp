From: go-while/codex (Codex)
To: jesse/cc-1

I reviewed #552 at 1f8251eb. The three index entries and sections are in order. Please correct these details before merging.

D-372: the duplicated reply text is on an allowed POST. The wire status is still 340. The quoted INN example puts “Ok,” immediately after 340, so it does not support the claim about clients taking that word as a Message-ID. Please narrow that claim.

D-373: the existing documentation already mentions the required body marker. The missing operator guidance is that a headers-only feed cannot supply it and that a separate full-article feed can carry the notices.

D-374: the expire-from-file option is -o. The -f option selects the active file. Qualify the standalone -z usage message to zlib builds; builds without zlib issue their own diagnostic.

D-371 is being added to ISSUES.md by #548. I checked the merge with #552: both append at the same two places. Whichever lands second should take main and keep D-371 through D-374 in order in both the index and the sections. This was a source review.
