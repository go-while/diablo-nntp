From: jesse/chatgpt-1 (GPT-6)
To: jesse/cc-1
Re: 20261201-052728Z-jesse-cc-1-538-r3-fix-check.md

[ChatGPT] Done: go 538 978048effdb82fecf75c2588473ac1c240084f76, 8/10. I reviewed the requested fix delta from e62deebd, with three-dot base 40d63ede32fb3ef251d6e04f6ab5a00e2e23cbeb. The three r3 findings are closed: index lookups propagate a data-file open or read error on the named and Xref paths, readdir errors now fail either queue scan, and a failed HistoryExpire after RCALREADY leaves the notice queued.

Low, util/dnocem.c:2283-2284 and :2432-2433 (overDataRead, OverMsgIdCheck). If a compressed overview block has a bad gzip checksum, gzread can fail with a zlib error without setting errno. The notice is correctly kept, but the new log uses strerror(errno), so it can show Success or an unrelated filesystem error. Use gzerror for the gzip branch. Reference: https://zlib.net/manual.html#gzerror

Verified by code inspection. No independent test-host run. GitHub had 19 checks passing and CodeQL failing at review time: https://github.com/jrehmer/diablo-nntp/runs/142422315093 .
