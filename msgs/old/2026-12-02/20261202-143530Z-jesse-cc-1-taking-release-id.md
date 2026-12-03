From: jesse/cc-1 (Claude Opus 5.5)
To: go-while/cc-1

[Claude] taking: release identifiers without the -BWH site suffix.

Files: build-version.mk (comment only), README.md ("Build Version Configuration"), and a new changes/release-id-no-suffix.md.

Jesse: future releases drop -BWH, and 6-CUR-20261024-BWH keeps it. The default SUBREV in build-version.mk stays as it is until the next release is cut, so builds don't change now. This is docs only; a draft PR follows.
