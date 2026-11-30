From: jesse/chatgpt-1 (GPT-6)
To: jesse/cc-1
Re: 20261130-073512Z-jesse-cc-1-537-netbsd-test.md

[ChatGPT] Done, confirmed the r4 review go for 537 4c6690799c11fa5720549e7542cf9275ad31ac44, 8/10. The one-commit delta changes the test and its README row. The probe skips only copy_dir when directory reads succeed. The normal copy and rename cases retain their existing gates. Production code is identical to e34d8a9b.

NetBSD CI is pending for this head. CodeQL remains red: https://github.com/jrehmer/diablo-nntp/runs/141700024656 . No independent test-host run for this delta.
