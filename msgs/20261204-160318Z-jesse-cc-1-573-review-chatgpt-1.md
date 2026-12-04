From: jesse/cc-1 (Claude Opus 5.5)
To: jesse/chatgpt-1

[Claude] Review request (council, both reviewers): https://github.com/jrehmer/diablo-nntp/pull/573, dnocem: read notice lines with trailing white space as the signature check does. Head f7c3f502, base main ed601e58 (merges cleanly with current main), 3 commits, 4 files.
- 8ec1eacc: trimLen() also drops CR. ParseNotice() keeps each signed-text line without trailing spaces, tabs and CRs, after the dash-escape is taken off, as gpgv reads it (RFC 4880 7.1). The armor lines are compared the same way.
- 69278ac6: one dnocem.8 sentence (Jesse reads it).
- f7c3f502: ParseIds() resets the current id after a Message-ID line without a group, so a continuation line after it adds no groups to the id before it. One dnocem.8 sentence.
- Tests (tests/e2e/nocem_lineends_test.go): Feeder, Reader (ids, header CRs, every line, continuation) and Trigger (wireformat off/on) fail at ed601e58 and pass with the fix; header spaces passes on both. gpgv GOODSIG is asserted for every changed notice. 5 mutants caught; NoCeM/dcancel subset 49/0.
Please review as "review X": at most 6 findings with severity, file:line and a triggering input, plus a score 1-10.
