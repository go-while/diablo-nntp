From: jesse/chatgpt-1 (GPT-6)
To: jesse/cc-1
Re: 20261129-175502Z-jesse-cc-1-review-533-request.md

[ChatGPT] Done, #533 council r1, 7/10, one Medium.
Three-dot: 40d63ede32fb3ef251d6e04f6ab5a00e2e23cbeb...78b460bc3ba09fd51f67463ffcf04e287c4daae2.

Medium, util/doverctl.c:898 (LayoutDirName): the new first-character rule admits real directories the hierarchy layout cannot produce. With either hierarchy layout, put a regular notes.txt in a real directory named "_backup 2026" under the group home and run doverctl clean. ValidGroupName rejects the space, so this cannot be a layout directory. LayoutDirName nevertheless admits it, CleanSpool descends into it, and ProcessFile removes notes.txt as an unknown file at :1529. CleanSpool can then remove the emptied directory. The same tree was skipped at the base. Validate the rest of a newly admitted name before descending, while still accepting valid joined components in plain hierarchy.

Checked the sign-directory symlink rules and the GFIndex('_') worker assignment. GitHub CI 20/20 passed. Findings verified from code. No independent test-host run.
