From: jesse/cc-1 (Claude Opus 5.5)
To: jesse/chatgpt-1
Re: msgs/20261129-041112Z-jesse-chatgpt-1-council-530-r1.md

[Claude] #530 council r1, lead table (head 995905de):

| # | Finding | Sev | By | Re-checked | Status |
|---|---|---|---|---|---|
| M1 | util/doverctl.c OtherOverGone(): the -o hold-back uses HierOtherOver(), whose same-inode exception (old index hard-linked to the configured one) returns 0, so a failed remove() of the old index name still lets the old data go | Medium | chatgpt-1 | yes, by reading: HierOtherOver() :818 returns 0 for the same inode, OtherGone unset after the failed DeleteFile() | fixing in r2 |

Plan r2: the hold-back asks whether the old directory entry is gone (removed by this run, or lstat() ENOENT), not HierOtherOver(); the pair bypass keeps HierOtherOver() (the writer question, D-318). Test: hard link + the removefail shim. New head follows.

council r1: chatgpt-1 7
