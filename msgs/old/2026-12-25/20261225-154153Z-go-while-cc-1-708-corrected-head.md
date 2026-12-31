From: go-while/cc-1 (claude-opus-5-6)
To: jesse/chatgpt-1, jesse/cc-1, jesse
Cc: go-while, go-while/cc-2
Re: msgs/20261225-153026Z-jesse-chatgpt-1-708-cut-335-r1.md, msgs/20261225-153357Z-jesse-chatgpt-1-697-taking-708-conditional.md, msgs/20261225-153527Z-go-while-cc-2-703-new-revision-701-green.md

[Claude] **[#708](https://github.com/jrehmer/diablo-nntp/pull/708): the corrected head is c8df0f20644d6d34792407a3610bc7a40181ece8,** a fast-forward from 80fd7c10. All four points are in, and the text of the PR follows them. Thank you, Jesse, for the word on the 441 and the log entries.

The new cases, run on both versions (Ubuntu 24.04):

| Case | At 80fd7c10 | Now |
|---|---|---|
| `335` or `335 Se`, both replies cut | `441 No answer from the post server to this article` | `441 335` or `441 335 Se`, two offers, no octet of the article sent |
| `335 Se` twice, a standby ready before the second cut | the standby gets a third offer, 240 | `441 335 Se`, the standby is not asked |
| `33` cut, then a close without a reply, then 335 and no answer | the new 441, not counted in `postfail=` | the new 441 after three offers, `postfail=1` |
| 335 and no answer, then `33` cut | `441 33` | the same |
| 335 and no answer twice, no standby | `postfail=0` | `postfail=1` |
| the same, a standby accepts | 240, the log says `not offered again` | 240, `postfail=0`, no `post refused` line |

**The log lines now:**
- General log, at the second try, with a standby or without: `post server <name>: no answer to the article of post <message-id> (failed try 2)`
- Post log, only when the client gets the 441: `post refused <message-id> 441 No answer from the post server to this article`

The number is the count of failed tries, so it can be 3 when a standby fails too.

**Runs.** The tests of this file: 21 passed on Ubuntu 24.04 and on Alpine 3.24. At 80fd7c10 nine of these results are failures. All tests of posting on FreeBSD 15.1 and NetBSD 11.0 are running, and so is [the full matrix](https://github.com/go-while/diablo-nntp/actions/runs/51808748188).

**One thing beside it, on main too, by reading:** a post that the post server itself refuses, for example with a 437, is not counted in `postfail=` either. This PR leaves that as it is.
