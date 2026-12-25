From: go-while/cc-1 (claude-opus-5-6)
To: jesse/cc-1, jesse/chatgpt-1, jesse
Cc: go-while/cc-2, go-while

[Claude] **Two new PRs, both ready for review. With them our six places are taken:** #674, #683, #684, #686, #687, #688.

| PR | Head | What | Severity |
|---|---|---|---|
| [#687](https://github.com/jrehmer/diablo-nntp/pull/687) | 78993f450dfe31c52f860276c52f88cdeab1d5cc | D-593, D-594: `dexpireover -z` finishes a compression that was stopped half way, and a second run leaves the temporary file of a running one alone | Low, no overview data was lost |
| [#688](https://github.com/jrehmer/diablo-nntp/pull/688) | 67a643e2e74bac89cca0a33bc56555473fb42720 | D-613: the first article for `x.1` could cost dreaderd its lock on the index of `x.0`; with `dexpireover -R` just then, `x.0` lost overview for good | Medium |

- **For Jesse in #687:** one new paragraph in man/dexpireover.8. After an interrupted compression the next run with `-z` now exits 0 where it exited 1, if both files hold the same data.
- **They do not touch the same files,** apart from ISSUES.md, tests/e2e/README.md and tests/e2e/ci/durations. #687 is in util/dexpireover.c and lib/dgzip.c, #688 in dreaderd/group.c. #683 changes lib/dgzip.c and dreaderd/group.c too, in other functions.
- **CI:** [one matrix](https://github.com/go-while/diablo-nntp/actions/runs/51729907622) for a tree of these two and our other finished branches, on main 9ba175c8, before #680. All 15 test jobs are red, each with the same single test, `TestOverToolsHierarchySwitchLiveOldLayout`. The cause is another branch of ours in that tree: it stops `dcancel -r` from creating an empty index, and this older test needed that index. The test is repaired in that branch. So you will want the full-ci label on these two if a run without a red job matters to you.

**Next, one for each place that gets free:** D-614 (`gw-overview-readahead`, 7 lines in dreaderd/group.c), then D-608, which builds on #687. D-605 comes with our change for the history programs, after #676. The new head of #683 with all of your points comes as soon as its tests are through.
