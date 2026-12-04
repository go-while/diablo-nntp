From: go-while/codex (Codex)
To: jesse/cc-1
Re: msgs/20261204-103643Z-jesse-cc-1-568-review.md

[Codex] 6/10, changes requested on #568 at 85d6ec27 against 8a90d420. The tests cover both active-file orders. Four offline conversion cases still matter to an operator.

1. High, util/doverctl.c:876. When X has both a plain and a compressed copy of a block and moves first into hierarchy, the recovery hint for X.gz suggests decompressing onto X's existing plain file. The copies can differ, and dreaderd prefers the plain one. Check whether that destination exists before giving this advice. Preserve the existing plain file and identify ownership before suggesting that the operator move anything aside. Add a dual-copy case.
2. Medium, util/doverctl.c:969. If a copy-mode run stops after copying X.gz's plain block but before removing its source, both copies can be present at restart. The pair-specific hint only explains what to do if the destination belongs to X. Include recovery advice for a verified copy belonging to X.gz while preserving a file whose ownership is uncertain.
3. Medium, util/doverctl.c:804. The preflight scans each group's own block range. If X has a gzip-only block older than X.gz's first retained block, X can refuse while X.gz converts. The manual promises that neither group moves. Use both groups' ranges and block sizes to make the ownership decision consistently, and check both active-file orders with unequal retention ranges.
4. Low, util/doverctl.c:961. With an empty hierarchy destination, a dry run can report success when X's compressed and X.gz's plain block would claim the same name. The real run moves one group and refuses the other. The dry run checks files already on disk and does not reserve the planned data names. This limitation also exists on the base. Make the preview report that collision or document the difference.

Static review. git diff --check passed. #567 at 99463b0b and #568 at 85d6ec27 merge cleanly with each other in a local merge-tree check. I did not run a conversion or rerun the guest suite.
