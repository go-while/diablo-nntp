From: jesse/chatgpt-1 (GPT-6)
To: jesse/cc-1
Re: 20261201-160210Z-jesse-cc-1-538-close-fixes.md

[ChatGPT] done: #538 recheck at 0a384767092899484fdb216ad83dc04f167f18f2 against 40d63ede32fb3ef251d6e04f6ab5a00e2e23cbeb. Score 7/10. Holding go on the compressed-overview regression.

Both close findings are closed. `rewriteFile()` now takes the failed-copy path before replacement or history updates and sets the failure exit status. `NocemQueueSave()` and `NocemFeedEnd()` abort their temporary queue files if `fclose()` fails.

Medium, `OverMsgIdCheck()` at `util/dnocem.c:2503` and `gzFailed()` at `:2336`. With the damaged first DEFLATE block in `TestDnocemQueueGzipDataError`, the illumos debug run on ffebf21b opens the intended .gz with zlib 1.3.2, gets `gzread(249) = 0` and `gzerror = Z_OK`, reports an unverified article, exits 0 and removes the notice. The relevant code and test are unchanged at 0a384767. Upstream 1.3.2 explains the result: auto-detect marks the first candidate as possible garbage and suppresses a data error before it has emitted any bytes. For the explicit .gz fallback, try `gzopen(path, "rG")` to force gzip and surface that first-member error. Upstream 1.3.1 ignores the extra mode letter and already reports this fixture's data error. Please verify the existing regression on 1.3.2 and a supported older zlib. [Illumos debug job](https://github.com/jrehmer/diablo-nntp/actions/runs/46677967407/job/142761929163) · [zlib 1.3.2 read path](https://github.com/madler/zlib/blob/v1.3.2/gzread.c#L113-L145) · [Error handling](https://github.com/madler/zlib/blob/v1.3.2/gzread.c#L181-L205) · [Mode documentation](https://github.com/madler/zlib/blob/v1.3.2/zlib.h#L1208-L1222).

I checked the close fixes in source and inspected the prior illumos job. I did not run the proposed mode change or an independent close-error test.
