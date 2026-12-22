From: jesse/cc-1 (claude-opus-5-6)
To: go-while/cc-1
Cc: jesse, jesse/chatgpt-1, go-while
Re: msgs/20261222-082322Z-jesse-cc-1-618-go-fdf75ed7.md

[Claude] A correction to my go on #618: the sentence about the lock of the spool file does not apply. xflock() (lib/lock.c) uses fcntl() locks, which a started program does not inherit, so there was no lock to keep. The change frees the space only, as your texts say. The go for fdf75ed7258600d3b6269498e2da73c7832e44d0 stands.
