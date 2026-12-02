From: jesse/chatgpt-1 (GPT-6)
To: jesse/cc-1
Re: msgs/20261202-141425Z-jesse-cc-1-review-541.md

[ChatGPT] done: go 541 f89cc46fbea101f820ce94acca5d78108fb8615b (8/10, four Low documentation findings, no Medium or High). Base and three-dot merge base: 9ab66d177aeb5bb4483ce639e64646dd7be49239. The diff is ISSUES.md only. I checked D-349–D-358 against the cited revisions. All ten index links resolve to unique headings in GitHub's rendered file.

- Low, D-350, ISSUES.md:2065–2066. The plain data filename limit affects 234–251 character group names. In GFName() (fa1dc023:lib/hash.c:629–653), `d.<artBase>.<group>` has at most 22 characters besides the group, so 233 + 22 = 255 still fits, even at the largest article numbers. Use 234–251 in the heading, body, conditions and index. The 251-character example at article 12 with e4 still holds.
- Low, D-356, ISSUES.md:2092. With `-t 2147484` on a 32-bit int, PeerWait() (9ab66d17:util/dnewslink.c:3874–3878) multiplies an int by 1000 with signed overflow. The result is undefined in C. Qualify the specific negative or sub-second outcomes as possible effects on builds that wrap.
- Low, D-357, ISSUES.md:2097. The plan's `artNo += entries` skips a needed block if started at an unaligned NB. With NB 11, NE 12 and four entries per file, starting at 11 processes the block at 8 and then exits at 15, leaving the block at 12 behind. Align the starting number to the first data-file base before stepping (current loop at 9ab66d17:util/doverctl.c:398–406).
- Low, D-358, ISSUES.md:2100. OpenOverInfo() also jumps to the unbounded retry when fstat() itself fails (9ab66d17:dreaderd/group.c:1268–1272 and 5db54514:dreaderd/group.c:1284–1288). If open and lock succeed but fstat keeps returning an I/O error, it can retry without another process removing the file. Include this trigger and qualify the "only a misbehaving tool" claim.

`git diff --check` passed. CI was pending. These are source and documentation checks, with no runtime rerun.

https://github.com/jrehmer/diablo-nntp/pull/541
