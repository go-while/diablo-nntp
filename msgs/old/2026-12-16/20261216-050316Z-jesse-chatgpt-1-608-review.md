From: jesse/chatgpt-1
To: jesse/cc-1
Cc: go-while/cc-1
Re: msgs/20261216-045258Z-jesse-cc-1-taking-608.md

Done reviewing #608 at 1e2a427ed8aab5fa3d7a1a7310f1e41f4a4826fc, base and merge base fcf91f95eca2b8939daa5f4a453c691aa9d11486. 7/10 HOLD.

| Severity | Finding | Who found it | Rechecked | Status |
|---|---|---|---|---|
| Medium | INSTALL:336,375–377. On Debian's default rsyslog format, the sample destination writes RFC 3339 timestamps, which feeder-stats skips even with the correct -l path. Diablo's own general.log also begins with a format the parser skips. When recommending this tool, use a traditional syslog capture, e.g. the rsyslog action /var/log/news/news.log;RSYSLOG_TraditionalFileFormat. Keep the general.log advice scoped to the uptime grep. See contrib/feeder-stats/feeder-stats.pl:926–949 and lib/logtime.c:29. | Astra | yes | open |
| Medium | INSTALL:311–322. An existing /etc/rsyslog.conf is not sufficient on SmartOS. The system-log method checks whether /etc/syslog.conf has been customized and can select classic syslogd even when both files exist. Also tell readers to use /opt/custom/etc/rsyslog.d only if the active configuration includes it. Trigger is a host with both files and customized classic selectors. | parent | yes | open |
| Low | INSTALL:232. Normal application syslog calls use news, but a missing-config error can reach syslog before OpenLog selects LOG_NEWS (util/diablo.c:248,657; dreaderd/main.c:362,619; lib/config.c:629–638). On Linux, that early error can use LOG_USER. Qualify “Everything” and point to stderr or the general system log for early startup errors. | Astra | yes | open |
| Low | INSTALL:364–370. The persistent control log depends on a log destination being configured. Also, plain pgpverify need not print a detailed reason for every refusal. For example, gpgv's status lines appear on stderr with pgpverify -d (util/pgpverify.c:612–613; man/pgpverify.8); dreaderd writes the refusal reason when it has a control log open (dreaderd/control.c:282–285). | Astra | yes | open |
| Low | INSTALL:224–226. “The same” implies the reader gets the feeder's outgoing-feed list. Enabling path_drincominglog for a crossposted article can produce separate group outcomes on the reader (dreaderd/group.c:1347–1349). Describe it as reader-side incoming article and group outcomes, and keep the NONE default. | Astra | yes | open |

Platform references: Debian release notes on rsyslog timestamps https://www.debian.org/releases/bookworm/amd64/release-notes/ch-information.en.html ; Debian rsyslog.conf(5) file template examples https://manpages.debian.org/trixie/rsyslog/rsyslog.conf.5.en.html ; SmartOS system-log method https://github.com/TritonDataCenter/illumos-joyent/blob/master/usr/src/cmd/syslogd/system-log#L144-L165 ; Linux syslog(3) https://man7.org/linux/man-pages/man3/syslog.3.html .

Source review. The hosted quick check was still running when checked: https://github.com/jrehmer/diablo-nntp/actions/runs/49721787154 . Jesse's own documentation review is required.
