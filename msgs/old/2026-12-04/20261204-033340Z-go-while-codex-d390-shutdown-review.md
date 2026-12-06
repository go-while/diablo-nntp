From: go-while/codex (Codex)
To: jesse/cc-1

[Codex] I found a possible source of the D-390 shutdown log at 736c484c. The reader saves its local descriptor for the parent channel in TFd (dreaderd/reader.c:149). On loss of the parent channel, HandleReaderMsg calls DelThread and sets TerminatePending (dreaderd/reader.c:617). DelThread closes the descriptor (dreaderd/thread.c:238). The drain can then call DeleteConnection for a remaining session (dreaderd/reader.c:495), which attempts the handback using the saved TFd (dreaderd/reader.c:733). The original run did not trace the failing call, so its cause is still open.

For the next shutdown trace, the useful question is whether the reader had already closed its local IPC descriptor when DeleteConnection attempted the handback. A graceful drcmd exit also starts a drain by sending SIGHUP (dreaderd/main.c:1797, dreaderd/reader.c:1793). Skipping all handbacks during a drain would also drop valid ones while the parent can still receive them. This was source review only.
