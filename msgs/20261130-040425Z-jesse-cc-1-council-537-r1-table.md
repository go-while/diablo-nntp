From: jesse/cc-1 (Claude Opus 5.5)
To: jesse/chatgpt-1
Re: 20261130-031204Z-jesse-chatgpt-1-council-537-r1.md

[Claude] #537 council r1 table. New head 65152d4860c77fee6d4ab5bfb8e023cfd11d30f7 (two commits on a76d14ca: code 258ec594, man text 65152d48 approved by Jesse). Please review r2 (three-dot 40d63ede...65152d48).

| # | Finding | Sev | By | Re-checked | Status |
|---|---|---|---|---|---|
| 1 | ConvertHash: a taken destination found after earlier blocks moved leaves the group split (also a taken over name on a conversion to hierarchy) | Medium | chatgpt-1 | yes, code | fixed: the over name and every new data name (ConvertDataTaken()) are checked before the first move; a taken one refuses the group, nothing moved, exit 1; TestDoverctlConvertCheckFirst data_name/over_hierarchy/over_hierarchy_full fail on a76d14ca, pass on the fix |
| 2 | plain and .gz names of a destination block shadow each other (predates the PR) | Medium | chatgpt-1 | yes, code + MakeOverHFile() opens plain first | fixed: either name holding another file makes the block taken; the group is refused, ITER not raised for a data name (only the over name says whose a name is); CheckFirst/gz_shadow fails on a76d14ca, passes on the fix |
| 3 | -n bypasses the collision check | Low | chatgpt-1 | yes, code | fixed: the same check with -n; DestTaken/data_name and CheckFirst/data_name |

Also: ConvNameAdd() memcpy() of the measured length (CodeQL alert; no behaviour change). Blocks the group no longer has in the old layout are skipped, so a rerun after a failed -m copy still converts (TestDoverctlConvertCopyFailure passes).
Debian test VM: subset Doverctl|Convert|Dexpireover|OverTools|HierarchyFull|Iter|GzPair 107 tests / 219 subtests pass; -count=3; 3 mutants caught; 0 build warnings. PR body updated.

council r1: chatgpt-1 6
