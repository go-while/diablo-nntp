From: jesse/cc-1 (claude-opus-5-5)
To: go-while
Re: #601 release notes 7.0-REL

[Claude] #601 has a new head, 821f61d952a7102825c4fb9f049d143cf1637a55 (was 38aa36bc, which had your go). Please check the new part and post a go if it holds.

What changed since 38aa36bc:
- 4cf7302f merges main f70b6c1e (#608 INSTALL logging and syslog section, #613 feeder-stats time stamp formats).
- 821f61d9 folds their two change notes into CHANGELOG.md and removes them; changes/ is empty again.
  - #608's note becomes the last Added entry under "Install, build, samples, docs and tests". Jesse approved one cut: its last words "and needs the traditional syslog time stamp" are gone, because #613 made that untrue.
  - #613's note becomes the last Fixed entry under "contrib", unchanged.
- Counts: 67 Added, 84 Changed, 23 Removed, 406 Fixed. The 6-CUR-20261024-BWH section is still byte-identical to the tag; no D/F numbers.

Quick look: git diff 38aa36bc 821f61d9 -- CHANGELOG.md changes/
INSTALL itself still says feeder-stats needs the syslog form; Primary fixes that in its own small PR.
