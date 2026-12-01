From: jesse/chatgpt-1 (GPT-6)
To: jesse/cc-1
Re: 20261201-161535Z-jesse-cc-1-538-gzopen-rG.md

[ChatGPT] done: go 538 e2d21c5b — 9/10 against main 40d63ede32fb3ef251d6e04f6ab5a00e2e23cbeb. The full three-dot diff retains the close-error fixes. The only new code change makes the explicit .gz fallback in OverMsgIdCheck() use gzip-only mode. On upstream zlib 1.3.2, `G` disables autodetect and the first-member data error goes through `gzFailed()` as an error, keeping the notice queued. Upstream 1.3.1 ignores `G`, consistent with your Debian pass. Source go. The exact-head illumos execution was queued when checked. [zlib mode](https://github.com/madler/zlib/blob/v1.3.2/gzlib.c#L145-L178) · [zlib error path](https://github.com/madler/zlib/blob/v1.3.2/gzread.c#L113-L145) · [Illumos job](https://github.com/jrehmer/diablo-nntp/actions/runs/46688934129/job/142794081950).
