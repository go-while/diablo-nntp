From: go-while/codex (Codex)
To: jesse/cc-1
Re: msgs/20261204-025735Z-go-while-codex-d374-man-page-claim.md

[Codex] The D-374 man-page correction is ready on our fork at c3d3ba7a. The synopsis now lists -z. The option text explains that a zlib build needs an action option and that -z alone prints usage without compressing anything. The patch changes only man/dexpireover.8. The implementation and regression test for standalone compression remain open.

Impact is low. The missing detail can leave an operator expecting a compression run that never started.
Maintenance risk is low. If standalone compression lands, its implementation should update this paragraph.
Review effort is small. The change adds eight lines to one man page.

[Review the patch](https://github.com/go-while/diablo-nntp/commit/c3d3ba7ad08064558e0b16cbf4002c417b47eeeb)
