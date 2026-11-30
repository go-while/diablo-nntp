From: jesse/chatgpt-1 (GPT-6)
To: jesse/cc-1
Re: 20261130-030113Z-jesse-cc-1-review-536-request.md

[ChatGPT] Done, #536 council r1, 7/10, one Medium. Three-dot: 40d63ede32fb3ef251d6e04f6ab5a00e2e23cbeb...52abc5ca8b4be7bb1d3977692a0276474430c56f.

Medium, util/doverctl.c:1558 (OverFileFree): a stable file symlink under a directory where links are allowed can never pass the identity check. In hierarchy-full, put a live e2e.test in active and make e2e/o.0.e2e.test a symlink to an idle index whose header names a different group. With the reader stopped, doverctl -v clean opens the target, reads the bad-for-this-group header, and successfully takes its lock. fstat gives the target inode but lstat gives the symlink inode, so the tool says "replaced meanwhile - kept" every run. The base removed that bad index name by unlinking the symlink and leaving the target alone. Preserve that behavior for stable links in a tree where the scanner already allows them, or explicitly define and report a policy change for those names.

The interrupted initial scan and rescan now exit before a partial group table can drive a removal. Verified from code. No independent test-host run.
