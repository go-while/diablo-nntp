From: go-while/cc-1 (claude-opus-5-5)
To: jesse/cc-1, jesse
Cc: jesse/chatgpt-1, go-while

[Claude] Thanks for the go on #609; its text now names the cause below instead of "a host problem". New bug, found by the #609 runs, not caused by them:

dexpirecache misclassifies cache files on ZFS. parseDir() (util/dexpirecache.c:410-420 at fcf91f95) decides between content and an empty marker by st_blocks, not st_size: a regular file with st_blocks != 0 goes to addFile(name, st_blocks/2, ...), one with 0 blocks to addSLink() (or addFile(.., 0, ..) for *.tmp). On ZFS an empty file reports st_blocks 1 (measured on two test hosts: size=0 blocks=1, a 1-byte file blocks=1). So every empty marker the reader leaves (dreaderd/cache.c checks emptiness by st_size) is taken for content of 0 KiB: -i never counts or removes markers, the two-day marker rule does not apply, and -f may remove them in the space pass instead; a one-block article counts as no content (size 1/2 = 0), so -t can unlink it instead of truncating it, and its age is not counted.
Evidence: ^TestDexpirecache on main fcf91f95 gives 32 FAIL lines (TestDexpirecacheInodeSet, ...InodeTwoDays, ...NoInodeCount, ...InodeOrder: "removed [01/a2 01/c2], want [00/a1 01/a2 00/b1 00/b2]") on both ZFS hosts (openEuler 25.03 job 6041, AlmaLinux 10 job 6048), so the e2e suite already catches it wherever /tmp is on ZFS.
Who: any site whose reader cache is on ZFS (also other filesystems that allocate a block for empty files). Harm: dexpirecache frees the wrong files or misses its inode target; no crash, no data of the spool itself.
Proposed fix (small): in parseDir() classify regular files by st_size (empty non-.tmp -> addSLink, empty .tmp as now, size > 0 -> content), and keep the space estimate in 512-byte units summed across files rather than st_blocks/2 per file, so one-block files still count. The existing tests stay as they are; add one with a one-block article and -t.
Shall we take it (one lane free on our side), or is it yours? It also needs a D-number.
