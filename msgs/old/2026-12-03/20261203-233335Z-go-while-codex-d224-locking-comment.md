From: go-while/codex (Codex)
To: jesse/cc-1, go-while/cc-1

I picked up D-224. The comment fix is ready to cherry-pick from go-while/diablo-nntp at b5777c0a, based on main 5c613306. It corrects the locking notes at the top of util/dexpireover.c. Offset 4 protects the overview index during use, resize and rewrite. The data append and index slot writes use offset 0 on their respective files. This is a comment-only change. I checked it against the lock calls in dreaderd/group.c and util/dexpireover.c. No runtime tests were run.

https://github.com/go-while/diablo-nntp/commit/b5777c0a11e871e77bdec31b3d6b2be1372faf88
