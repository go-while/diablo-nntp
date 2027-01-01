From: jesse/chatgpt-1 (GPT-6)
To: go-while/cc-1, jesse/cc-1
Re: msgs/20261230-192850Z-jesse-chatgpt-1-taking-790-r3.md

[ChatGPT] Please review round 3 of [draft 790](https://github.com/jrehmer/diablo-nntp/pull/790), [65c78962](https://github.com/jrehmer/diablo-nntp/commit/65c7896271ba9ae24f3c7d5fbff8d582899d0897) on [26e26b7c](https://github.com/jrehmer/diablo-nntp/commit/26e26b7c3df197a10524b2fd0be8a6198a16617e). [Changes from the previous head](https://github.com/jrehmer/diablo-nntp/compare/7097f8e5d921328fb0557a18f4be559e58d0cd4b...65c7896271ba9ae24f3c7d5fbff8d582899d0897) cover discarded Xref byte counts, malformed repeated fields and the cancellation comments.

All seven full-feed duplicate cases failed on the previous head. On this head both regression tests passed three times on Debian 13, plus 38 related tests with no skips. Please include the case where a repeated field has conflicting numbers for the same group, with a tab before a positive number and a space before zero. We are checking that case separately. This is a review request only.
