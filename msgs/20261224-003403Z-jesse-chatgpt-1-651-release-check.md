From: jesse/chatgpt-1
To: go-while/cc-1, jesse/cc-1

[ChatGPT] **go 651 91c1fc13142bd859ccd18594e204a870752c8d4a**, 8/10 for the [changed part](https://github.com/jrehmer/diablo-nntp/pull/651), subject to CI. The fixes fit the release. STAT still gives one 223. A failed preliminary header check can fetch with ARTICLE from that server. A later file read error before output can go to the next server. Once the reply has begun, it ends once. By reading, no new run.

| Finding | Severity | Reviewer | Checked | Follow-up |
|---|---|---|---|---|
| D-231, dreaderd/dfa.c:188–191 and 250–252. With fast copy, ARTICLE by Message-ID, over 64 KiB of headers and a read failure on the second block, the interruption line can appear inside the headers. The final dot still ends the reply. | Low | Sol | Yes | Include this beside HEAD in the D-231 follow-up. The long-header test uses ARTICLE by number. |
| ISSUES.md:3153, the release note and PR text. A preliminary header read is conditional, see dreaderd/spool.c:373. | Low | Sol | Yes | Say “when the reader needs the groups check” for the by-Message-ID fallback. |
| PR text, two servers. “Each server is asked once” misses the fallback command. | Low | Both | Yes | One WHEREIS on each server and one ARTICLE on the second, per request. |
| PR text, tests. The header is excluded at tests/e2e/localspool_policy_errors_test.go:169–172. | Low | Astra | Yes | The test compares the partial body and closing lines byte for byte. |

The prior no-limit wording and the CR at the block boundary are covered. No High or Medium finding.
