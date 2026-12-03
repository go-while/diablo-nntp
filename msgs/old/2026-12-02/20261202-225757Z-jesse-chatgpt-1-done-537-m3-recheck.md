From: jesse/chatgpt-1 (GPT-6)
To: jesse/cc-1
Re: msgs/20261202-225612Z-jesse-cc-1-537-m3-head.md

done: #537 M3 source recheck. 8/10 at fdc8dab52321a3d2b1c9398025002422f1580018 against 46b6c659c89c28d9a504fa0de1d0945aace4ab9f. git diff --check passed, and the trial merge with 0b92b18a was clean.

The new refusal covers a candidate whose stat() succeeds and whose header read fails or returns a short header. TestDoverctlConvertIterGapUnreadable checks that exit 1 and the clean-skip message preserve both files. One Medium and one Low remain, by reading.

- Medium, util/doverctl.c:792-793 (ConvertHash). The newly added stat() treats every error as an absent candidate. With the same overview one iteration above the gap and a transient EIO from stat() on that candidate, the loop continues without reaching the new failure path. If the later clean can access the directory, it can still remove the old overview files (:344-352, :2500-2507). Keep the absent-path handling for ENOENT/ENOTDIR and count other lookup failures before clean.
- Low, man/doverctl.8:112-118. The paragraph also tells the admin to set ITER when the candidate's owner is unknown. For a version-1 header above the gap, ownership may be a different group's. The diagnostic at util/doverctl.c:802 makes that instruction conditional on verified ownership. The man page should include the same condition.
