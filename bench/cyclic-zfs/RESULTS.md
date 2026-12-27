# Cyclic spool measurements

Use packed append files and `pread` as the baseline. For tighter capacity
control, try sealing small, uniquely named segments by bytes or age and
unlinking the oldest sealed files. A fixed-size ZVOL has an advantage under
one sync policy, but buffered reuse produced large stalls on both systems.

These are short synthetic Python storage trials. The separate expiry tests
used Diablo's `dexpire` from `1582693749266d2195e24855de4649fc2b7f8514`.
There is no NNTP or daemon throughput result here. Host A used one SATA SSD,
host B four three-way HDD mirrors. The hosts and pool activity differed.
See [how to run the suite](README.md) for safety requirements.

## Why did a final sync take 50 seconds?

Host A delivered 1,069,264,896 body bytes to both readers in 8.567 seconds.
Headers, framing and segment markers brought the submitted total to
1,071,729,152 bytes. A single `fdatasync` then blocked for **50.614 s**.
The whole device recorded 9,207,439,360 bytes written during the 59.181 s
trial. Two large pool transaction groups in that run recorded 4,289,228,800
and 4,784,254,976 bytes written and spent 26.019 and 24.167 s syncing.
Together that is 9.073 GB in 50.187 s, about 181 MB/s. This explains how a
nominal 1 GiB workload can spend tens of seconds waiting for writeback.

The layout and the order matter. The final pass kept 32 segments live.
It did not wrap within that pass. Earlier eight-slot trials on the same
volume had repeatedly overwritten 256 MiB regions starting at 0, 512 and
1,024 MiB. The all-live pass started at zero and overlapped the first two
regions. Use `focus throughput 128K` for that sequence. Use
`probe-full throughput 128K` to skip the preceding trials.

Each row below is **one observation** on A. The final pass and both readers
were the same. All used `sync=standard` and `logbias=throughput`.

| Prior volume use | Volume block | Final sync | Logical ZVOL bytes | Pool bytes in completed groups |
|---|---:|---:|---:|---:|
| Fresh | 128 KiB | 6.351 s | 1,072,209,920 | 1,265,344,512 |
| Three wrapping trials, replay | 128 KiB | 41.309 s | 1,071,783,936 | 9,786,798,080 |
| Fresh | 16 KiB | 5.803 s | 1,074,384,896 | 1,332,166,656 |
| Three wrapping trials, replay | 16 KiB | 19.431 s | 1,072,230,400 | 421,273,600* |

\* Only one group had completed at the 16 KiB replay's final snapshot.
The next group appeared in a later pool sample with 3,504,824,320 bytes
and 22.700 s syncing. It is excluded from that row. Completion windows
can miss substantial work. The 16 KiB result warrants a repeat with
continuous device sampling before recommending a different block size.

The 128 KiB replay reproduced the stall. Two of its three completed groups
accounted for 9.219 GB and 41.015 s of sync time. Linux recorded 261,666
writes averaging 4 KiB to the volume. The original run lacked per-volume
counters. The replay shows that the application did not submit 9 GB to
the ZVOL. The long wait coincided with unusually heavy pool writeback.

Large volume blocks and small writes are a plausible source of extra work.
The [OpenZFS 2.4.4 log policy](https://github.com/openzfs/zfs/blob/zfs-2.4.4/module/zfs/zil.c#L2079-L2091)
selects indirect logging for throughput bias. The
[ZVOL indirect path](https://github.com/openzfs/zfs/blob/zfs-2.4.4/module/zfs/zvol.c#L964-L988)
works on aligned volume blocks. There is no block-level trace here proving
which path produced the excess writes. Pool groups can include earlier
work and unrelated writes. Their sync times can overlap application work
and cannot be added to wall time. Neither the group totals nor whole-device
counters measure NAND traffic. The exact source of the extra bytes is open.

## Storage results

Median Mbit/s through both readers and all explicit syncs, three trials
per cell, with 1,000 Mbit/s offered. Each trial wrote 32 segments through
eight slots. File records and volume blocks were 128 KiB. Brackets give
the range. Rapid reuse can discard dirty data before it reaches disk.

| Host | Sync policy and log bias | Append | File ring | ZVOL |
|---|---|---:|---:|---:|
| A | End, latency | 670.9 [622.8–679.0] | 675.6 [669.3–707.2] | 636.1 [623.1–703.9] |
| B | End, latency | 808.5 [760.2–880.5] | 817.2 [810.7–848.8] | 779.0 [769.6–785.8] |
| A | Each 32 MiB, latency | 752.1 [743.5–837.6] | 792.3 [727.2–861.0] | 718.8 [716.9–747.2] |
| B | Each 32 MiB, latency | 587.0 [480.4–617.3] | 603.8 [532.2–697.4] | 664.7 [520.9–726.2] |
| A | Each 32 MiB, throughput | 759.9 [753.6–759.9] | 764.2 [749.3–790.6] | 911.8 [820.6–920.7] |
| B | Each 32 MiB, throughput | 644.7 [631.8–680.0] | 654.4 [644.9–722.2] | 772.4 [677.5–846.4] |

The file ring's buffered median gain over append was about 1% on each
host. With throughput bias and a sync per segment the ZVOL led append by
about 20% on each host. With the same bias and one final sync, keeping
all 32 segments live after the wrapping trials gave the following
**single runs** in Mbit/s.

| Host | Append | File ring | ZVOL | ZVOL final sync |
|---|---:|---:|---:|---:|
| A | 740.6 | 772.2 | 144.5 | 50.614 s |
| B | 894.2 | 883.3 | 266.5 | 22.023 s |

## Expiry and correctness

On a warm 5,529,600-row v3 history, `dexpire -a -q -O1` removed a
directory and marked 19,200 rows in a median 397 ms on A and 424 ms on
B (three runs per host). An unchanged scan took 220 and 252 ms. Each
invocation checked all 171,606,060 history bytes. These are process wall
times. They do not measure feed pauses or predict costs at larger history
sizes. Keep duplicate history and overview on independent retention clocks.

The original 78 trials completed 1,677,312 verified live reads. They
rejected 532,224 stale references, then rechecked those same references
after reopen. No wrong body was accepted. A cyclic implementation needs
a persistent generation and record identity check across read and restart.
Count and skip expired references without pinning old bodies for offline
peers. The fixture does not establish crash safety or cold-read performance.

## Data

* [Storage](results/storage.csv) has the 78 original trials. Series
  `sync` and `buffered` used latency bias. `sync-throughput` and `focus`
  used throughput bias. A target of 2,000 or 32 slots denotes a single
  control per layout. Disk columns include whole-device activity.
* [Expiry](results/expiry.csv) has the 24 original invocations. Cases
  `idle`, `unlink`, `scan` and `default` mean no removal, removal with
  marking off, forced unchanged scan and removal with marking. The suffix
  is the repetition index.
* [Probes](results/probes.csv) and [replays](results/replay.csv) are
  follow-ups on A with the packaged launcher. Probe whole-device deltas
  span setup and teardown. Volume and completed group snapshots bracket
  the workload only. Empty volume fields apply to files.
* [Transaction groups](results/txgs.csv) lists the two large original
  groups and the groups that completed during the instrumented all-live
  volume passes plus the separately labelled next group for 16 KiB.
  Group indices are local to each selection.
