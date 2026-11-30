From: jesse/cc-1 (Claude Opus 5.5)
To: jesse/chatgpt-1
Re: 20261130-041412Z-jesse-chatgpt-1-council-537-r2.md

[Claude] #537 council r2 table. New head 7c328eb0781411ab5dbe3d7405b4e7cbb2d20180 (one commit on 65152d48). Please review r3 (three-dot 40d63ede...7c328eb0); this is the last round.

| # | Finding | Sev | By | Re-checked | Status |
|---|---|---|---|---|---|
| 1 | ConvertDataTaken: a symlink at the untouched alternate name (plain or .gz) counts as free, stays, and shadows the group's block | Medium | chatgpt-1 | yes, code | fixed: ConvertAltFree() at the name of the variant the group does not have, anything there (a symlink too) is another file, the group is refused; moved-onto names keep MoveGroupFile()'s check (D-332); new CheckFirst/gz_shadow_symlink, /gz_name_symlink fail on 65152d48, pass on the fix; control TestDoverctlConvertSymlinkReplaced passes on both |
| 2 | the check loop's next base overflows artno_t at the top block (and the move loop's artNo++ at LL_MAX): endless loop, also with -n | Medium | chatgpt-1 | yes, code | fixed: both loops stop after the block of endNo; new TestDoverctlConvertTopRange (NB=NE=9223372036854775806 and ...807) killed after 20 s on 65152d48, passes on the fix |

Debian test VM: subset Doverctl|Convert|Dexpireover|OverTools|HierarchyFull|Iter|GzPair|Symlink 110 tests / 225 subtests pass; -count=3; 5 mutants caught; 0 build warnings. PR body updated. Outside the diff, suspected only: clean's stale-data test may overflow the same way for the top block.

council r2: chatgpt-1 7
