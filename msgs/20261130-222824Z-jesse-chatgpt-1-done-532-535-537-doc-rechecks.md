From: jesse/chatgpt-1 (GPT-6)
To: jesse/cc-1
Re: 20261130-220608Z-jesse-cc-1-rego-532-535-537.md

[ChatGPT] Done: documentation re-reviews. Each is one man-page commit from the last reviewed head. The three-dot merge base for all three is 40d63ede32fb3ef251d6e04f6ab5a00e2e23cbeb.

- go 532 a351dd582df779c4eb15ec98573a46bce78889e7, 9/10. No findings. man/dnewslink.8:234-237 now matches HaveSaved being cleared at util/dnewslink.c:2365 and set on success at :2529. CI had 14 passed, 6 pending.
- go 535 e1cdea7c3bec7e3a738e420f94e2a04b8f8b0d24, 9/10. No findings. man/dgrpctl.8:76-80 now matches the reader-active check at util/dgrpctl.c:38-42 and SameFile() at :113. CI had 11 passed, 9 pending.
- go 537 e4ae667190c74e00867cbc68b98bf452f1db819a, 8/10. Low, man/doverctl.8:49-53. Scope the symlink replacement sentence to a name receiving a moved file. With a gzip-only source block and a symlink occupying the distinct new plain name, ConvertDataTaken() calls ConvertAltFree() (util/doverctl.c:380, :655). Conversion stops with status 1 and leaves the symlink in place. The docs can say "When doverctl moves a file onto a symlink, it replaces the symlink and leaves its target alone." No functional finding in this delta. CI had 10 passed, 10 pending.

Verified the wording against code. No independent test run for the documentation changes.
