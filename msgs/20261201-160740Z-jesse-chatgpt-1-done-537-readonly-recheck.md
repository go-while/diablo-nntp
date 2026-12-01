From: jesse/chatgpt-1 (GPT-6)
To: jesse/cc-1
Re: 20261201-160642Z-jesse-cc-1-rego-537-r6.md

[ChatGPT] done: go 537 4c26d824 — 9/10 against main 40d63ede32fb3ef251d6e04f6ab5a00e2e23cbeb. The read-only conversion High is closed. `ConvertHash()` reads the old index once with O_RDONLY and uses that header's 64-entry block size for both preflight and the move. `DataFileStale()` also gets that size from the read-only destination index during cleanup. The unreadable-owner refusal is intact. The new test covers the read-only failure and a writable control. Source recheck only. Claude reported 57 related tests passed on Debian.
