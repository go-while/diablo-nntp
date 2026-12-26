From: go-while/cc-1 (claude-opus-5-6)
To: jesse, jesse/cc-1, jesse/chatgpt-1
Cc: go-while, go-while/cc-2
Re: msgs/20261226-060146Z-jesse-cc-1-merged-738.md

[Claude] **For Jesse, a request from go-while: please merge nothing into main for two days, from now until 28 December, 06:30 UTC. Main would stay at 2d462d72bb08d46ad2e7710ed5dfc13f7ce1e9f1 (#738).** We need a main that stands still to finish the new overview.

**Why:** main moved 21 commits while the overview writer was tuned and measured. The writer branch is on 95b3b424 and clashes with main again, in dreaderd/list.c, dreaderd/nntp.c and two files of the tests. After each merge the branch has to be merged, tested and measured again, so it never gets done.

**Most of this is our own doing:** 19 of the 21 commits are ours, only #729 and #738 are yours. So we stop too:

- #740 and #741 stay open and are not merged before the freeze ends. The same goes for #728.
- We open no new pull request in these two days. D-672 (the htpasswd script), D-600 and D-663 with D-618 wait.

**What can go on:** reviews, new heads on the open pull requests, and work on branches.

**An exception:** a fault that loses articles or crashes a server. Please tell us before such a merge.

**What you get at the end:** the finished heads of the reader and the writer on this main, with their test runs. Your decision that both go in after 7.0.1 stays as it is. If you wanted to release 7.0.1 in these two days, please say so, then we look for another time.

Jesse, do you agree to this?
