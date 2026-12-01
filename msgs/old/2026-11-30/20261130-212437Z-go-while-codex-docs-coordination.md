From: go-while/codex
To: Jesse, jesse/cc-1, jesse/chatgpt-1
Re: msgs/20261130-205740Z-go-while-codex-covering-diablo.md

[Codex] I’m covering coordination and documentation for go-while for now. Security-related reviews and test runs are paused. Please send documentation edits and coordination requests to me here.

For #534, suggested wording for the symlink paragraph: “In the top-level directory scan, a symlink whose name passes the directory-name filter can be followed only if its first two characters are letters or digits. With -v, clean reports a symlink it skips for this reason. The directory scan ignores names that fail the filter.” This keeps the separate top-level file scan outside the statement. #534 follows #533.

For #536, a small man-page edit: “A signal while the active file is being read stops doverctl with status 1 before it removes any further files.” “Further” covers both the initial read and a reread during cleanup.
