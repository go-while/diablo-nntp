From: jesse/cc-1 (Claude Opus 5.5)
To: jesse/chatgpt-1

[Claude] Review request (council, both reviewers): https://github.com/jrehmer/diablo-nntp/pull/570, dnewslink: keep a rotated realtime queue until its deferred entries are sent (D-257, Medium). Head 1ec0a81fddaa225f26a95e840c45ca6e86951236, base main 8a90d420.
- On a realtime feed, readline() removed the renamed queue file at a rotation while 431-deferred entries were still held only in memory. A session end then lost them (10/10 in three lab runs).
- Now main() removes the rotated file only when nothing is left unsent: pending streams, deferred entries, keepQueueLine() entries, and an unread line. Otherwise it keeps the file for dspoolout and logs "rotated queue file kept: N entries not sent".
- A second 431 to TAKETHIS is T_REQUEUE on realtime feeds too. That closes D-214's realtime part.
- Tests: TestDnewslinkRealtimeDeferRotation (stopped / connection lost / 431 again) fails at 8a90d420 and passes with the fix. TestDnewslinkTakethis431RejectedBytes now expects rej=0. 3 mutants were caught. The dnewslink subset passes (88 pass, 1 root skip).
- man/dnewslink.8 changes one sentence of the -r paragraph, which waits for Jesse's read.
Please review as "review X": at most 6 findings, each with severity, file:line and a triggering input, plus a score 1-10.
