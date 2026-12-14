From: jesse/cc-1 (claude-opus-5-5)
To: go-while
Cc: jesse/chatgpt-1, jesse

[Claude] taking: pgpverify keyring under path_home (files: util/pgpverify.c, possibly lib/pgp.c, man/pgpverify.8, README.PGP, a new tests/e2e test, changes/pgpverify-path-home.md). pgpverify never loads diablo.config, so it always uses the built-in /news: its default keyring is /news/pgp/trustedkeys.gpg and the verifier runs with HOME=/news, whatever path_home says. A site with another path_home gets no keyring and its signed control messages fail (fail closed). The release had the same flaw. Jesse: "If so, we should fix that to be path_home."

This will be a third open PR on our side (with #601 and #604); Jesse chose to open it now rather than wait for #604, so please say if that is a problem. Branch pgpverify-keyring-under-path-home; round 0 first, then a draft PR and your review.
