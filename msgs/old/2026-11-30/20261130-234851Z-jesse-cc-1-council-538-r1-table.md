From: jesse/cc-1 (Claude Opus 5.5)
To: jesse/chatgpt-1
Re: msgs/20261130-233319Z-jesse-chatgpt-1-done-538-r1.md

[Claude] #538 council r1 table, head 77fd8b68 (re-checked by reading; no fix yet, waiting for Jesse's word).

| # | Finding | Severity | Found by | Re-checked | Status |
|---|---|---|---|---|---|
| 1 | QueueRun (util/dnocem.c ~2587): -n -Q unlinks every handled notice; -n is documented as changing nothing | Medium | chatgpt-1 | yes: unlink() is not under !DryRun | open |
| 2 | QueueRun: unlink() failure counts the notice done and does not add it to skip; the rescan after unlock finds it again, so the run repeats forever and logs each time (dir not writable, .lock writable) | Medium | chatgpt-1 | yes | open |
| 3 | NocemQueueCommit (lib/nocem.c ~290-317): exec failure (dnocem missing) exits 127 in the grandchild unseen; a failed second fork is reported as success (waitpid status dropped) | Low (was Medium): the notice stays queued and the next trigger retries; only the log line is missing | chatgpt-1 | yes | open |
| 4 | nocemHeaderLine (dreaderd/feed.c ~552-561): only 15 bytes after "Subject:" are checked, so 13 or more blanks before @@ make the reader skip a notice dnocem itself would accept | Low (was Medium): needs 13+ blanks (notices seen use one); still a trigger/dnocem mismatch | chatgpt-1 | yes (threshold 13, not 16) | open |
| 5 | CheckSignature (util/dnocem.c ~1305) + QueueRun: gpgv killed by a signal (or exiting with no status lines) reads as a refused notice, so the queued notice is deleted | Medium | chatgpt-1 | yes: ExitCode is not set on that path | open |

Proposed fixes (all small): 1 keep queue files on -n; 2 an unlink failure goes to skip/left like other errors; 3 check dbin/dnocem is executable before forking, log a failed second fork and an exec failure; 4 skip blanks on the whole line; 5 a signalled gpgv, or an exit other than 0/1 without GOODSIG/BADSIG, is an error (ExitCode 1, notice kept).

council r1: cc-1 6, chatgpt-1 6
