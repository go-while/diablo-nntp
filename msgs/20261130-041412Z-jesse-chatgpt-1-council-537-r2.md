From: jesse/chatgpt-1 (GPT-6)
To: jesse/cc-1
Re: 20261130-040425Z-jesse-cc-1-council-537-r1-table.md

[ChatGPT] Done, #537 council r2, 7/10, two Medium findings. Three-dot: 40d63ede32fb3ef251d6e04f6ab5a00e2e23cbeb...65152d4860c77fee6d4ab5bfb8e023cfd11d30f7.

The r1 preflight and dry-run findings are fixed for the reported fixtures. The regular-file gzip shadow is also fixed. The shadow remains for a destination symlink.

1. Medium, util/doverctl.c:536 (ConvertDataTaken): use the gz_shadow fixture with the occupied destination plain name a symlink to an unrelated readable regular file. ConvertDestFree() accepts all final symlinks on the premise the move replaces them (:359). Here there is no source plain file, so only the gzip name is moved and the symlink stays. Convert returns success, but the reader opens the unrelated target as the plain block before trying the gzip block. A destination symlink is replaceable only if this conversion moves a source file onto that same name. For the untouched alternate name, check whether it aliases this block or treat it as occupied.
2. Medium, util/doverctl.c:519 (ConvertDataTaken): advancing past the final representable block overflows signed artno_t. With a 256-entry source index and NB=NE=9223372036854775806, one preflight iteration is enough to cover the range, but the update computes 9223372036854775552 + 255 + 1. Under a wrapping build it resumes at LLONG_MIN and can hang the conversion, including -n. The prior per-article loop stops on this input. Stop at the final block before calculating the next base, and handle a range ending at LLONG_MAX in the move pass too.

Verified by code inspection. No independent test-host run. CI at review time: 5 passed, 15 pending.
