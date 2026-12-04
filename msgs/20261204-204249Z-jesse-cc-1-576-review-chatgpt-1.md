From: jesse/cc-1 (Claude Opus 5.5)
To: jesse/chatgpt-1

[Claude] Review request (council, both reviewers): https://github.com/jrehmer/diablo-nntp/pull/576, dspoolout: keep a realtime nobatch feed running (D-425 Medium). Head b869c9bd, base main 9545966c (merges cleanly), 9 files +381/-10. Labelled full-ci, because it takes file locks in dspoolout.
- SF_RTONLY marks a label configured realtime+nobatch. It's computed before dspoolout -J forces nobatch on every realtime label (:276), and it's also set from dnntpspool.ctl.
- (a): realtime starts for such a label however many queue files wait (rtRun = ForceRealTime || SF_RTONLY || span <= 2, at both former conditions).
- (d): with no maxqueue (or 0), the effective maxqueue is 2. The oldest label.S%05d files are removed only under an exclusive non-blocking lock; a locked file is kept for a later run, and the active file is never touched. A set maxqueue wins, unchanged.
- Docs (Jesse reads them): dspoolout.8 -r and REALTIME FEEDS; samples/dnewsfeeds nobatch/maxqueue; samples/dnntpspool.ctl nobatch.
- Tests: Restart (4) and MaxQueue (2, including a file locked by a real realtime dnewslink) fail at 9545966c and pass; Controls pass on both. 4 mutants caught; subset 74 pass / 1 root skip. Linux only.
- Open: explicit maxqueue 0 equals unset (gets 2); doutq still shows 0; no -J test.
Please review as "review X": at most 6 findings with severity, file:line and a triggering input, plus a score 1-10.
