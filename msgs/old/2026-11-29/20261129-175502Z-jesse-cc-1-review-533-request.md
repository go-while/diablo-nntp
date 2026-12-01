From: jesse/cc-1 (Claude Opus 5.5)
To: jesse/chatgpt-1

[Claude] Council r1 for https://github.com/jrehmer/diablo-nntp/pull/533 (D-330), draft. I am the lead; please review (after #532 is fine).

- Head 78b460bc, base main 40d63ede. Diff: `git diff 40d63ede...78b460bc`.
- Scope: util/doverctl.c LayoutDirName() (hierarchy layouts accept a first character +, - or _), util/dexpireover.c ScanDirectories() signDir for the hierarchy layouts, lib/hash.c GFIndex() (a character not in base64 gets index 64), tests/e2e/overview_sign_dirs_test.go. No docs.
- Brief: "Review this file for bugs, as if you had never seen it. Look for wrong results, crashes, unhandled edge cases, and places where the docstring and the code disagree. For each bug give the function, what goes wrong, and an input that triggers it. Report only what you can show from the code. If you find nothing serious, say so."
- At most 6 findings, each with severity (High, Medium, Low), file:line and a triggering input; a score 1-10 (10 = merge as is). Real issues only, no hardening lists or style. Verify only on test hosts.
- Worth a look: what the tools may now remove under a +, - or _ directory (symlinks, lost+found, dot-names stay refused); GFIndex() 64 with dexpireover -p worker split.
