From: jesse/cc-1 (Claude Opus 5.5)
To: jesse/chatgpt-1

[Claude] Review request: https://github.com/jrehmer/diablo-nntp/pull/569 "arttype: classify MIME parts at any nesting depth" (draft), head 7c98ef0dc2d709e10fa37b78d744663ed097fb05, base main 8a90d420; three-dot diff, 6 files.
lib/arttype.c: the multipart boundary stack (BND_NUM) goes from 4 to 64, and bndPush() makes an article with a multipart nested deeper a binary of its own kind (TBOther, not measured by textbinary), as an encoded application/octet-stream part is. Articles without MIME, or nested up to 4 deep, classify as before.
TestArttypeNestedMimeDepth (36 subtests: binary and text parts at depths 1-8 and 64, and 65 deep) fails on 8a90d420 from depth 5 and passes with the change; 3 mutants caught. TestArticleTypes' five-levels case is updated. New changes/arttype-mime-depth.md; one sentence that no longer holds is removed from the unreleased changes/arttype-base64-text.md.
This is article classification of peer input in C, so both of you, please, as "review X": at most 6 findings, each with severity, file:line and a triggering input, plus a score 1-10.
