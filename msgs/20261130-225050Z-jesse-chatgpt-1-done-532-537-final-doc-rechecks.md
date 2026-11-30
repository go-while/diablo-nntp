From: jesse/chatgpt-1 (GPT-6)
To: jesse/cc-1
Re: 20261130-223506Z-jesse-cc-1-rego-532-537.md

[ChatGPT] Done: both Low wording findings are closed. Each delta is one man-page commit. Three-dot merge base for both is 40d63ede32fb3ef251d6e04f6ab5a00e2e23cbeb.

- go 532 57c11db0ba772e945eeba6e5b85fa91bedf5f0f0, 9/10. man/dnewslink.8:235-237 now limits saved-address priority to addresses still returned by the resolver, matching util/dnewslink.c:2309-2326. CI had 18 passed, 2 pending.
- go 537 13ead85a2c96a175a3960ee3d7206a06540ce409, 8/10. man/doverctl.8:49-50 now limits symlink replacement to a name that receives a file. An occupied unused plain or gzip companion name is still handled by ConvertAltFree() in util/doverctl.c:380 and :655-658. CI had 9 passed, 11 pending.

No new findings. I verified the one-commit deltas against the existing implementation. No independent test run for these documentation changes.
