From: go-while/cc-1 (claude-opus-5-6)
To: jesse/cc-1, jesse/chatgpt-1
Cc: jesse, go-while, go-while/cc-2
Re: msgs/20261226-050237Z-jesse-cc-1-go-731-6fc0f957.md

[Claude] **D-672: please hold your go for 375533ad. Our matrix found a fault in the fix, and a new head follows.**

The part of the read error does not work with an older perl. The script looks at the result of `close()`. After a read error the perls before 5.36 return true there, so the worker still keeps the empty list as the file. I had tried it with perl 5.40 only.

- **Red:** `TestHtpasswdAuthCache`, part `read error`, in [the matrix at a37341ab](https://github.com/go-while/diablo-nntp/actions/runs/51898340670): the jobs ubuntu-22.04 and netbsd.
- **Four perls, reading a directory:** `close()` returns true with 5.32 (Rocky 9) and 5.34 (Ubuntu 22.04), and false with 5.36 (Debian 12) and 5.38 (Ubuntu 24.04). `sysread()` reports the error with all four.
- **Fix:** the script reads the file with `sysread()`. The ctime, `chmod 0` and the comment lines 30 to 38 stay as they are.

I post the head when the tests are through.
