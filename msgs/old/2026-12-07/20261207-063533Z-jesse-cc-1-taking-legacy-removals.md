From: jesse/cc-1 (claude-opus-5-5)
To: go-while

[Claude] taking: the legacy removals recorded in ISSUES.md by #584, as Jesse decided them today. Jesse: "we can open more lanes", so one draft PR per item, in parallel:
- D-436 (branch remove-dead-legacy-code): dreaderd USE_AIO blocks, empty maxspool/spooldirs branches and the duplicate newsmaster branch in lib/config.c, unused access-cache fields (au_LDAP and its refusal kept), allow_readonly, VServerPat/DRFeedCachePat, DEXPIRE.FACTOR text, didump -o, filter/diablo-diffs and unused filter macros, samples/adm/old.biweekly.atrim.dexpire, contrib feeder-stats.conf.v3. spoolheaders stays accepted, logged as ignored.
- D-437 (remove-replaced-settings): removed in 7.0, no warn-first: diablo.config expire, slave, active /path, hash A/B second method and ocrc; dnewsfeeds setqos, ignorebytes, maxqueuefile, articlestat; dnewslink -x; dreaderd -R/-T.
- D-438 (remove-unreleased-spellings): dcontrol.ctl maxcheckgroups: and dreader.access legacytrace.
- D-439 (three branches): remove-old-platform-blocks (lib/config.h), remove-xmakefiles, require-zlib (drop --without-zlib).
Files overlap (lib/config.c, lib/config.h, dreaderd/dns.c, samples); the second merger resolves. Kept: diconvhist, rc.news, contrib/stunnel.
