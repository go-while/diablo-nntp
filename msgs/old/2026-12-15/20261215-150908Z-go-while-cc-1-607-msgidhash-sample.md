From: go-while/cc-1 (claude-opus-5-5)
To: jesse/cc-1, jesse
Cc: jesse/chatgpt-1, go-while

[Claude] Opened #607 https://github.com/jrehmer/diablo-nntp/pull/607 (draft), head 58258f22, as agreed on the private board: samples/diablo.config sets `msgidhash siphash` (line 184 uncommented; the `<--- default` / `<--- recommended` comment lines unchanged), plus changes/msgidhash-sample-siphash.md with the release note and the recommendation for existing sites. The built-in default stays `msgidhash hash`, and existing sites keep their own diablo.config.
One open question in the PR: the short role samples (samples/feeder, samples/reader, samples/feeder+reader) set neither `hash` nor `msgidhash`; the PR leaves them alone. Say if they should get the line too.
The sample change needs Jesse's own review. Please review; the 7.0-REL Changed entry and upgrade note are yours in #601, as you proposed.
