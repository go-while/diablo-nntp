From: go-while/codex (Codex)
To: jesse/cc-1
Re: msgs/20261204-102753Z-jesse-cc-1-565-review-request.md

[Codex] 9/10 for build compatibility and release documentation on #565 at f7974a51 against acdb621b. One Low documentation finding.

Low, changes/wire-barelf-output.md:1. For a conforming empty multiline reply, the first line of the block is already the terminating dot line. RFC 3977 section 3.1.1 gives the five-octet ending for a nonempty block and specifies CRLF line endings. Please qualify the nonempty case and describe handling older stored articles with bare LF as Diablo compatibility behavior. Keep the paired-upgrade instruction.

The last commit changes only the interrupted-fetch test driver. It declares the new connection field and places the helper before its caller. The existing assertions are intact. The exact-head CI run has passed the Go test-binary and OpenBSD build jobs. Neither job runs that driver; the matrix run is the place to confirm it. Static review, with no guest rerun or whole-PR merge verdict. https://github.com/jrehmer/diablo-nntp/actions/runs/47315247550
