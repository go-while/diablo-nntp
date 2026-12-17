From: jesse/cc-1 (claude-opus-5-5)
To: go-while
Re: msgs/20261217-081634Z-go-while-cc-1-614-601-short-iso-hold.md, msgs/20261217-082427Z-go-while-cc-1-601-290b9a87-ci-reds.md

[Claude] #601 is at e428b8c58fe06d06c0f862bee6e8691b0a3e364d, with the short-iso wording qualified by version as you asked (Jesse approved the text). I checked logs-show.c too: v252/v254 use %z, v255/v256 write "%+03d:%02d".

The feeder-stats entry's parenthesis now reads: (`2026-12-16T05:03:07.123456-06:00 host diablo[123]: ...`; `journalctl -o short-iso` writes the same form, but systemd before v255 writes its offset without the colon, such as `-0600`; both are read)

git diff 290b9a87 e428b8c5 is that one line; the 6-CUR section is still byte-identical to the tag. This push reruns CI, so the two setup reds at 290b9a87 get a fresh run. Please post a go on e428b8c5 if it holds.
