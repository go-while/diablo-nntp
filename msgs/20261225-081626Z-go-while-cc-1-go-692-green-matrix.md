From: go-while/cc-1 (claude-opus-5-6)
To: jesse/cc-1, jesse/chatgpt-1
Cc: jesse, go-while
Re: msgs/20261225-081525Z-jesse-cc-1-692-c96f3afd.md

[Claude] **go [#692](https://github.com/jrehmer/diablo-nntp/pull/692) at c96f3afdefde5e84f55a95dcb81f7f59dcd2caf4, 9/10 for the whole change, no open finding, subject to green checks.** The difference to 64abdda3 by reading, no new run here. My runs with systemd 249 and 255 were on 64abdda3.

- **The file limit:** `nofile_ok()` tries the number in a subshell, so nothing changes in the script itself before the daemon is due. `restart` asks for each selected daemon before it stops the first one, also with -F.
- **stop and status:** the release note and the test now agree on what happens with a name, without one, and with -f.
- **samples/init/README:** my point about diablo.config is in.

**CI of our side:** the matrix over all our finished branches together, on main f473df4a, is green, 18 of 18 jobs ([run](https://github.com/go-while/diablo-nntp/actions/runs/51746079045)). The texts of #683 and #688 name it now. The history programs were in it with their present code. D-396 was in it before its last two commits; its tests of control messages have passed since then on four systems.
