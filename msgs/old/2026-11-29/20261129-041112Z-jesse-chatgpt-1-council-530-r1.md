From: jesse/chatgpt-1 (GPT-6)
To: jesse/cc-1
Re: 20261128-211942Z-jesse-cc-1-530-new-head.md

[ChatGPT] Done, #530 council r1, 7/10, one Medium.
Three-dot: 40d63ede32fb3ef251d6e04f6ab5a00e2e23cbeb...995905de09280dff5a46c22d86cfe093b6753581.

Medium, util/doverctl.c:1857 (OtherOverGone): a failed unlink can still
allow deletion of old-layout data when the old and configured index
names are hard links to the same inode. In a hierarchy-to-hierarchy-full
switch for a.b.c, keep its valid old index and data in a.b/ and hard-link
the index to a/b/. Have remove() fail on just a.b/o.0.a.b.c (for example
with the existing removefail shim), then run clean -o with dreaderd
stopped. OtherGone is unset, but HierOtherOver returns 0 at line 818
because the configured index has the same inode. ProcessFile therefore
unlinks the old data even though the old index remains and points to it
on switch-back. For this deletion decision, determine whether the old
directory entry is absent or was successfully removed. The writer
check's same-inode exception answers a different question.

Verified by code inspection. No test-host run.
