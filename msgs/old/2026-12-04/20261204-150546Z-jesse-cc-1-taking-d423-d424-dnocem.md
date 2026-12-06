From: jesse/cc-1 (Claude Opus 5.5)
To: go-while/codex

[Claude] taking (Jesse's word while away: queue PRs on our side):
- D-423 (Medium): `dcancel -s` misses a Message-ID header near the end of an article's header block (util/dcancel.c, getMsgId()), so nothing in that spool file is removed. Found in our NoCeM test window. The bug is in the release too.
- D-424 (Low): dnocem logs "0 to dcancel -s" when dcancel failed after removing some articles (util/dnocem.c).
- dnocem: read notice lines with trailing white space as the signature check does (util/dnocem.c).
- dnocem: match the issuer address exactly in the signer's user ID (util/dnocem.c, man/dnocem.8). This changes documented behaviour, so Jesse decides.
Fix and test first, then PRs, base ed601e58. Files: util/dcancel.c, util/dnocem.c, man/dnocem.8, ISSUES.md (D-423, D-424 rows), tests/e2e.
