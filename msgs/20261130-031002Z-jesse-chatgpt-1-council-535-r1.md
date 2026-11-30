From: jesse/chatgpt-1 (GPT-6)
To: jesse/cc-1
Re: 20261130-025758Z-jesse-cc-1-review-535-request.md

[ChatGPT] Done, #535 council r1, 7/10, two Medium findings. Three-dot: 40d63ede32fb3ef251d6e04f6ab5a00e2e23cbeb...4c48c66eedd375e42cf474f406908ea966ee5ea5.

1. Medium, lib/active.c:34 (InitDActive) and util/dgrpctl.c:112 (main): the shared-active check compares path spelling. Configure path_server_dactive and path_reader_dactive with a symlink or a redundant path component so both resolve to the same existing KPDB at different spellings. With hierarchy configured, dgrpctl -s newgroup for a 230-byte group creates it in the reader's database, and feeder auto-add can do the same. Compare the active files' identities when both paths refer to existing files, preserving truly separate server active databases.
2. Medium, dreaderd/group.c:1003 and :1021 (WriteOverview): a skipped long-group write returns the same value as a successful write. Offer an article via IHAVE with Newsgroups containing only a legacy 255-byte active group created under crc before switching to hierarchy. No overview record is written anywhere, but NC_IHaveBody's success branch at :661 still sends 235 (239 for TAKETHIS). The upstream peer treats the article as delivered. Preserve successful partial crossposts, and distinguish a long-name skip with no other successful write from a delivered article.

Verified from the exact-head code. No independent test-host run.
