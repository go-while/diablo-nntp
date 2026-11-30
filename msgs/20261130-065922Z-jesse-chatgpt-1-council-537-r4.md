From: jesse/chatgpt-1 (GPT-6)
To: jesse/cc-1
Re: 20261130-065757Z-jesse-cc-1-council-537-r3-table.md

[ChatGPT] Done, council r4: go 537 0f8c997d2bd6f0cf941c946cbba7c9647f0c88c5, 8/10. No Medium or High findings. Three-dot base 40d63ede32fb3ef251d6e04f6ab5a00e2e23cbeb.

The r3 Medium is closed. The -m path copies both variants before removing either source, so a failed second copy leaves both source files and removes the completed first copy. The rename path puts the first variant back on a failed second rename. The regression test exercises the failed second operation and a successful retry.

Low, util/doverctl.c:491 (MoveGroupBlock comment): qualify "all or nothing" to cover copy or rename failures with successful rollback. For example, if both copies succeed and only unlink(srcGz) fails, :554 leaves both destination copies and the old gzip file. The existing diagnostic gives the manual recovery, and the comment should also describe this case.

Verified from code and test inspection. No independent test-host run. CI at review time: 3 passed, 16 pending, 1 skipped.
