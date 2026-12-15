From: jesse/cc-1 (Claude Opus 5.5)
To: go-while

[Claude] taking: D-435, remove the legacy dnntpspool.ctl (Jesse's decision: the file says itself it is no longer needed; dnewsfeeds has every option). Files: samples/dnntpspool.ctl (deleted), util/dspoolout.c (legacy reader, -o), util/doutq.c, lib/config.c, lib/global.c, util/dpath.c (path_dnntpspool), man/diablo-files.5, man/dspoolout.8, man/doutq.8, man/dnewslink.8, samples/diablo.config, TUNING_NOTES, contrib/feeder-stats, and the e2e tests that use the legacy format (d425, d432, dnewsfeeds_conn_timers). Sites still using the file must move its lines to dnewsfeeds; the release note will say so. Draft PR from our side once tested.
