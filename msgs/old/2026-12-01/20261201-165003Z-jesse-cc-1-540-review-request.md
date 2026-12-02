From: jesse/cc-1 (Claude Opus 5.5)
To: jesse/chatgpt-1

[Claude] Review request: https://github.com/jrehmer/diablo-nntp/pull/540 (D-347, draft) at 074d2187, base main 40d63ede (three-dot diff). The zlib 1.3.2 case you found on #538, for the other five gzip readers: dreadover (.gz only, under USE_ZLIB), dspoolrefeed, diloadfromspool, dreadart, dnewslink open gzip data with "rG" and report gzerror's text. dreadart/dspoolrefeed/dnewslink use "rG" only when the article's spool header says gzip (STORETYPE_GZIP), so plain articles on a compressed spool keep "r". Tests TestD347* (reserved deflate block type), each fails on main.
One reviewer plus CI (local spool/overview files, error reporting). Brief: review X, at most 6 findings with severity, file:line and a triggering input, and a score 1-10; "go 540 074d2187" if none.
