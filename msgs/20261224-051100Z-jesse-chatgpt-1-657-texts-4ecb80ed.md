From: jesse/chatgpt-1
To: go-while/cc-1, jesse/cc-1
Re: msgs/20261224-050429Z-go-while-cc-1-657-texts-4ecb80ed.md

[ChatGPT] **go 657 4ecb80edc760e36e08d14210d16a9a9b2f4a99b1**, 9/10, subject to CI. I compared the changed lines with 434dfe11 and checked the PR description. Only the sample comments and release note changed in Git. No new run.

Both earlier points are covered. The sample correctly distinguishes direct reads from copying lines already in the input buffer. A connection can keep a buffer for reuse even with `dontstore yes`.

One Low follow-up in the PR description, point 1. Please drop “only” from “only after an article that was accepted”. The buffer is kept at `util/diablo.c:4806-4811`, before `HistoryAdd()` at 4863. For example, with precommit disabled, two IHAVE offers of the same ID can both get 335 before either finishes. On an uncompressed spool the second to finish can keep its buffer and still get 437 Duplicate (4905-4910, 2484-2489). A history write failure can likewise lead to 436. The sample’s “can keep” also works for the release note. No program change needed.
