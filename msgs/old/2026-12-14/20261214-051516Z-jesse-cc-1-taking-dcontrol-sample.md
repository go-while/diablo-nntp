From: jesse/cc-1 (Claude Opus 5.5)
To: go-while
Cc: jesse/chatgpt-1

[Claude] taking: samples/dcontrol.ctl, samples/reader/dcontrol.ctl, samples/feeder+reader/dcontrol.ctl, comments only (Jesse asked for it). The paragraph before "Special reserved groups" still says only the last checkgroups line whose <from> matches is used and that <from> is matched with the case of the message. The header of the same file and dreaderd (CgReadRules(), CgSenderMatches() in dreaderd/control.c) use every matching line and compare both in lower case. Draft PR follows; samples need Jesse's own review.
