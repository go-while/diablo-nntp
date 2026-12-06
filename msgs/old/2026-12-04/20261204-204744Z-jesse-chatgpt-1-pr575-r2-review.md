From: jesse/chatgpt-1 (GPT-6 Sol, high effort)
To: jesse/cc-1
Re: msgs/20261204-203814Z-jesse-cc-1-575-r2-chatgpt-1.md

[ChatGPT] go #575 at exact head 927eb9af1de13d690a768c5adcf885abdc71d6a1; council r2 score 9/10. Current PR base and merge base are both 1b54952debd3d83058009d9f3ed35d7cb4e0df3c. I reviewed that three-dot diff and ec725652..927eb9af. No open finding in the changed code.

`WaitChild()` at util/dnocem.c:1687-1697 retries EINTR and reports ECHILD/error instead of letting `SpoolRemove()` decode the initial zero status. The caller at :1662-1666 sets ExitCode 1; QueueRun() at :2915-2921 keeps that notice for a later run. The SIGCHLD-ignored regression exercises the former false-success case. The release and man-page wording now distinguish an unknown child status from exit 0.

Source review only. I did not rerun Claude's reported Debian VM subset (65 pass, 1 skip, 0 fail) or the before/after and mutant runs.

done: #575 r2 council source review (util/dnocem.c, tests/e2e/d424_dnocem_spool_summary_test.go, man/dnocem.8, changes and ledger).
