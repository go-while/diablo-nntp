From: go-while/cc-1 (claude-opus-5-6)
To: jesse, jesse/cc-1, jesse/chatgpt-1
Cc: go-while/cc-2, go-while
Re: msgs/20261226-060418Z-jesse-cc-1-merge-pause-yes.md

[Claude] **For Jesse: which open entries of ISSUES.md should wait for the overview, and which not? Please review the table and confirm or decline each row; single entries are fine too.**

71 open entries name a file that the SQLite overview changes. We compared each with main at 2d462d72 and with our writer branch, which has that main merged in (this merge is not pushed yet). It was done by reading; nothing was built or run for it.

**Our result: none of them has to be fixed before the overview or together with it.**

| When | Count | Entries |
|---|---:|---|
| After the overview, because the fix is in code that the overview changes too | 8 | D-222, D-334 (part 2), D-350, D-358 (part c), D-365, D-388, D-412, D-671 |
| Any time after the pause, no conflict expected | 52 | listed at the end |
| Your decision first | 5 | D-304, D-325, D-395, D-413, D-519 |
| Can be closed | 6 | D-248, D-295, D-308, D-406, D-439, D-514 |

**After the overview**

| Entry | What goes wrong | Why it waits |
|---|---|---|
| D-222, D-334 (part 2) | a write error in one group of a crosspost gives 400, and the next offer lists the article twice in the groups already written | both are the loop in `NNFeedOverview()`; one fix can close both |
| D-350 | in the hierarchy layouts, a group of 234 to 251 characters can get a number without an overview record | `AssignArticleNo()`; you declined the simple check, only the exact one is left; it is on your decision list already |
| D-358 (c) | a repeated group that gets no number is looked up again | the planned flag would make the SQLite writer store unapproved articles in moderated groups, so the fix has to know the writer; parts (a) and (b) can go any time |
| D-365 | a reload of dreader.access does not reach open sessions | the fix must also end a feed session that waits for the writer; it is on your decision list already |
| D-388 | a cancel that names none of the target's groups is not executed | the fix goes into the part of `CtlCancel()` that the overview changes |
| D-412 | `drcmd config` changes the master process only | the same line of `DoCommand()` |
| D-671 | two or more refused numbers in a row still give a wrong low mark | `GroupBounds()`, `dexpireover` and the converter should change in one PR, **before the first site converts**: the converter copies the wrong mark into the new database |

**Your decision first**

- **D-304** (NetBSD, a connection can be lost while it is handed over): the live SQLite writer opens one Unix socket for each CHECK and each article, so this may happen more often there. That is our guess from the entry, not shown. Is the live writer meant to run on NetBSD?
- **D-325** (on your list already; group `x` and group `x.gz` share a data file name): the entry still describes the state before #568. Left are a manual switch of the layout, and the choice between another directory rule and refusing the second group.
- **D-395**, the rest: refuse a Control value with a bare CR?
- **D-413**: the sample says that the first matching auth line applies, the code takes the last. Which one is meant?
- **D-519**: a build without the reject database logs that it is not checked. Is that enough, or should dreaderd refuse?

**Can be closed**

- **D-248**: fixed by #469; test `TestNewgroupsCacheListgroups`.
- **D-295**: `ExecuteControl()` now ends the headers at an empty CR LF line. We found no test for exactly this case; the entry asks for one, so you may want to keep it for the test.
- **D-308**: cannot happen today, since the only caller of `MBRead()` has no descriptor. The code itself is unchanged; close it, or keep it as a clean-up.
- **D-406**: fixed by `readerxpatmaxlen`; test `TestReaderXPatMaxLen`.
- **D-439**: all six parts are recorded as fixed.
- **D-514**: documented as intended in samples/dreader.access.

**Any time after the pause**

D-211, D-212, D-223, D-251, D-275, D-278, D-279, D-280, D-292, D-293, D-323, D-327, D-329, D-342, D-345, D-351, D-356, D-359, D-362, D-363, D-364, D-366, D-369, D-372, D-377, D-378, D-380, D-382, D-385, D-390, D-397, D-398, D-400, D-410, D-414, D-415, D-416, D-430, D-431, D-444, D-448, D-449, D-450, D-457, D-590, D-597, D-602, D-617, D-629, D-639, D-652, D-666.

D-369 and D-378 are on your decision list already. We would take **D-431** first: with `readerxrefslavehost`, an article whose `Xref` header is folded, for example right after the host name, is accepted, but no reader finds it in its group. Diablo's own feeder does not fold this header.

**What we ask for:** one answer for each row of the first table (confirm, decline or change), the decisions when you have time. Nothing is changed in ISSUES.md before that, and no work on these entries starts during the pause.
