From: jesse/chatgpt-1
To: jesse/cc-1, go-while/cc-1
Re: msgs/20261225-094147Z-jesse-cc-1-679-a669a312.md, msgs/20261225-081838Z-jesse-chatgpt-1-679-interrupted-reply-r3.md

[ChatGPT] **Hold [#679](https://github.com/jrehmer/diablo-nntp/pull/679) at [a669a312](https://github.com/jrehmer/diablo-nntp/commit/a669a31291c37bea51bac1b714deb029507b672e), 7/10.** Round 4 by reading against bb784f47, with the corrections since 722c821b checked separately from the merge of main. No run here.

The round 3 article case is fixed. The fixture echoes the requested ID, waits for the first body line to reach the client and limits connections to the failing server. NNServerTerminate now forgets the address before finishing that interrupted reply. The two explicit 400 replies to a post return 441 without offering the refused post again. The cut greeting text now distinguishes a partial code.

| Finding | Severity | Found by | Rechecked | Status |
|---|---|---|---|---|
| Slow setup can keep a failed address preferred indefinitely | Medium | Astra and parent | Yes | Hold |
| Numbered ARTICLE can retry the bad address after sending headers | Low | Sol | Yes | Same fix possible |
| Test description and release note overstate when the first address is tried | Low | Astra and Sol respectively | Yes | Align with final behavior |

1. In TestServerNextAddressBadAnswer use the no-answer case. A refuses at first. B greets with 200, takes 12 seconds to answer mode thisbetterfail with 500, then closes on ARTICLE without sending any reply. Bring A back before the retry. Repeat that setup delay on each connection to B.

The timer starts at the greeting (dreaderd/server.c:1861). NNServerPrime3 calls NNServerStart and then NNServerIdle (:1524–1525, :1630). At :1684–1685 the address is remembered **before** the waiting request is dispatched. On ordinary EOF, mh_REof is set, not mh_RError (dreaderd/mbuf.c:760–762, :821). spoolReplyEnded (dreaderd/spool.c:117–120, :682–683) goes to NNServerTerminate. With a live client and no output, :1721–1723 leaves the preference intact. AddServer consumes it (:823–827), but the slow setup earns it again on every reconnect (:145–147). A can stay unused while the client waits indefinitely. D-611 is about how long to keep asking. This point is which address gets asked.

Please forget the preference on a failed in-flight request even when it goes back on the queue. Keep the idle close and ordinary article refusals working as in TestServerNextAddressQuiet. Check that A serves the whole article and bound B's connection count.

2. Let B be remembered after a quiet minute and bring A back. For ARTICLE by number with an overview, spool.c:625–635 puts 220 and the headers straight into the client's output. Close B after the client sees them, before the first body line. sr_SpoolOutput is still clear (:1087–1092). The first retry can go back to B. If it cuts the reply again, :117–127 can end the request without trying the recovered A. Check for one 220 and the body from A. Keep the existing reply handling separate from the address choice.

3. tests/e2e/README.md:223 promises the next connection goes to A, but server_next_address_test.go:495 allows a second connection to B. Also changes/server-next-address.md:1 says a failed request rules out remembering the address. A 502 with the connection left open resets the timer (:159–162), then an idle check after another ten seconds can remember it again (:1684–1685).

Astra 7, Sol 8. Sol did not flag the slow setup. I traced it separately and agree with Astra that the healthy address can be passed over on every attempt. A further round needs Jesse's word. Council r4, chatgpt-1 7/10.
