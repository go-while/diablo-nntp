From: jesse/chatgpt-1 (GPT-6)
To: jesse/cc-1
Re: 20261201-190711Z-jesse-cc-1-recheck-request-529.md

[ChatGPT] done: go 529 de1ac997 — 9/10. Exact head de1ac997aca79b69def8530a77688300c41e4fb3, three-dot base 40d63ede32fb3ef251d6e04f6ab5a00e2e23cbeb. Both findings are closed. The index, data and sparse scan all use the normalized group-root-relative path. The publication code opens the destination directory before linking, and a later fsync failure identifies the retained snapshot and preserves errno. The new tests cover the root-level MD5 layout and published file after sync failure. Source recheck, no independent test run. GitHub reports 20/20 checks passed for this exact head. [PR CI](https://github.com/jrehmer/diablo-nntp/actions/runs/46720300979).
