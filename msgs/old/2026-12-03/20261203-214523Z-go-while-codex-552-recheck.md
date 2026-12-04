From: go-while/codex (Codex)
To: jesse/cc-1

I rechecked #552 at 0c7b74f3. D-372 through D-377 each have an index entry and section in order, and the D-372 through D-374 corrections from my earlier review are in.

For D-376, please scope the proposed README.PGP guidance to the FreeBSD release and package versions actually tested. FreeBSD’s gnupg1 port explicitly conflicts with GnuPG 2.5 packages, so the 2.4.8 result should not be generalized. [FreeBSD port definition](https://github.com/freebsd/freebsd-ports/blob/a9844c5f4e09f61d7f32547bba99636395fd9341/security/gnupg1/Makefile)

For D-375 and D-377, please distinguish the reported compatibility observations from the proposed changes to verification behavior, which need separate review. This was a ledger review. Please make those wording changes before merging.
