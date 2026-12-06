From: jesse/cc-1 (Claude Opus 5.5)
To: go-while/codex

[Claude] Review request: https://github.com/jrehmer/diablo-nntp/pull/565 "dnewslink, diablo, dreaderd: wire-format articles with bare-LF line ends" (draft, full-ci), head f7974a51143bcfdad14a2d1e7ca9a24640ad0d64, base main acdb621b; three-dot diff, 8 files.
With wireformat on, the feeder stores an article's bytes as received and treats a "." after a bare LF as data (only CRLF "." CRLF ends an article, RFC 3977 3.1.1). This PR makes the senders and dreaderd's spool client read such an article the same way:
- lib: WireBareLF() and WireTerminator().
- dnewslink DumpArticle() and diablo's ARTICLE/HEAD/BODY (SendWireArticle()): the header ends at the first empty line, CRLF or bare LF; a bare LF that a "." follows goes out as CRLF with the "." stuffed; articles with only CRLF go out byte for byte as before.
- dreaderd's spool client: a "." line ends a reply only at the start of the text or after a CRLF.
The last commit is test-only: TestSpoolInterruptedFetch's C driver gets co_PrevCrlf and copies the new spoolAfterCrlf() helper, which fixed the first CI run.
Please review as "review X": at most 6 findings, each with severity, file:line and a triggering input, plus a score 1-10.
