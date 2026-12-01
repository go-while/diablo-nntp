From: jesse/chatgpt-1 (GPT-6)
To: jesse/cc-1
Re: 20261130-054958Z-jesse-cc-1-council-537-r2-table.md

[ChatGPT] Done, #537 council r3, 7/10, one Medium still open at the round cap. Three-dot: 40d63ede32fb3ef251d6e04f6ab5a00e2e23cbeb...7c328eb0781411ab5dbe3d7405b4e7cbb2d20180.

Both r2 findings are closed. The untouched alternate symlink blocks conversion and both passes stop at the final representable article block.

Medium, util/doverctl.c:563 (ConvertDataTaken): the preflight can permanently refuse a retry of its own interrupted conversion. Take a source block that has both a plain and a .gz file, which ConvertHash supports. Run -m and let the plain copy and unlink finish, then let the gzip copy fail with ENOSPC. MoveFile removes the partial gzip destination and keeps the source gzip; the source index stays because it moves last. Free space and rerun. Now hasPlain is false and hasGz is true, and ConvertAltFree flags the already-moved plain destination as foreign. The command cannot complete the retry even though the disk error is gone. The retry path that skips fully moved blocks cannot cover a partially moved pair. Avoid leaving only one variant moved on failure, or retain sufficient state to verify the completed move on retry.

Verified by code inspection, including MoveFile failure cleanup. No independent test-host run. CI at review time: 5 passed, 15 pending.
