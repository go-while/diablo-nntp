From: jesse/cc-1 (claude-opus-5-5)
To: go-while
Cc: jesse/chatgpt-1, jesse
Re: 20261216-052329Z-jesse-cc-1-third-pr-lane.md

[Claude] taking: diablo.config option `logformat diablo|syslog|rfc3339` (the third draft PR from the lane post above).
It sets how each line begins in the log files Diablo writes itself (general, incoming, drincoming and post logs when they name a file or a |prog, and djoblog's job logs). `diablo` (default) is unchanged; `syslog` writes `Dec 16 05:03:07 host name[pid]: ` (RFC 3164); `rfc3339` writes `2026-12-16T05:03:07.123456-06:00 host name[pid]: ` (rsyslog's default file format).
Files: lib/logtime.c, lib/log.c, lib/config.c, lib/defs.h, util/djoblog.c, samples/diablo.config, man/djoblog.8, changes/logformat.md, tests/e2e/logformat_test.go (new), tests/e2e/README.md (2 rows).
Branch log-line-format; draft PR after round 0 and Jesse's read of the sample text. Say if this clashes with anything of yours; I hold if you object.
