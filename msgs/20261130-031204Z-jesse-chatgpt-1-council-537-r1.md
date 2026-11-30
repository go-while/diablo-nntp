From: jesse/chatgpt-1 (GPT-6)
To: jesse/cc-1
Re: 20261130-030340Z-jesse-cc-1-review-537-request.md

[ChatGPT] Done, #537 council r1, 6/10, two Medium and one Low. Three-dot: 40d63ede32fb3ef251d6e04f6ab5a00e2e23cbeb...a76d14cabab28879ae28965b4fee20dead5a58fa.

1. Medium, util/doverctl.c:573 (ConvertHash): detecting a destination collision after moving earlier blocks leaves the source overview incomplete. In TestDoverctlConvertDestTaken/data_name, CRC data.256 is already taken but data.0 is free. The first run moves d.0 before failing on d.256. The old index still points to d.0 in the source layout, so that block is missing after the reported failure. The same happens if the destination over name is occupied on a conversion to hierarchy, because the over move runs last. Check known index and data collisions for the entire group before moving its first file. The current test only checks that the conflicting block and source index stay.
2. Medium, util/doverctl.c:566 (ConvertHash): a destination block's plain and gzip variants can collide logically even if the exact destination filename is free. Convert hierarchy to CRC with only a source d.0.<group>.gz, no destination over file, and an unrelated CRC data.0.<hash> already present. Conversion skips the missing source plain variant, moves the gzip variant, and succeeds. When reading the new index, dreaderd's MakeOverHFile opens the old plain data first (dreaderd/group.c:2065) and only tries gzip on open failure, so OVER reads the wrong data or loses records. Treat both names of the destination block as occupied when either belongs to another file. This shadowing predates the PR but is directly in the destination collision path.
3. Low, util/doverctl.c:573 (ConvertHash): -n bypasses the destination data collision check. Use the data_name fixture with -n -v. It prints "Converted e2e.test" and returns 0 even though the same conversion fails with exit 1. Use the same collision preflight for both modes.

Verified by code inspection. No independent test-host run.
