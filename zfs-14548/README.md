# Reproducer for openzfs/zfs #14548 with Diablo 7.0-REL

This branch is the release 7.0-REL of the Diablo news server, unchanged, plus this directory.

    ./configure && make -j8
    # a directory on ZFS that the user "news" may write to
    sudo -u news python3 zfs-14548/diablo-zfs-race.py /tank/test/run1 $PWD/dbin

It needs Linux, a C compiler, the headers of OpenSSL and zlib, Python 3.8 or newer, a user
`news`, 4 GB of free disk space and the free TCP ports 22100 to 22132 on 127.0.0.1 (`PORT=` moves
them). The directory must not exist yet; it is not removed afterwards. A run takes a bit more
than a minute.

The feeder `diablo` appends articles to its spool files with `write()`. 32 `dnewslink` processes
map finished articles read-only from the same files and send each one to 4 of 32 receivers,
which compare what they get. On a file system without the bug nothing is damaged. On ZFS some
runs show articles that start with zeros:

    168192 articles stored (1.1 GB), 672768 of 672768 copies received, 8 damaged (2 articles)
      <race.14.64@source.invalid>: 5767 bytes, 24 of them zero, the first at 0

Not every run hits it, so do several. The exit status is 1 when an article was damaged.
