# Cyclic spool measurements

Use packed append files and `pread` as the baseline. For tighter capacity
control, first try more spool objects with today's settings (below). The lead
of a fixed-size ZVOL did not hold on a second day, and it can stall for a long
time.

These are short synthetic Python storage trials. The separate expiry tests
used Diablo's `dexpire` from `1582693749266d2195e24855de4649fc2b7f8514`.
There is no NNTP or daemon throughput result here. Host A used one SATA SSD,
host B four three-way HDD mirrors. The hosts and pool activity differed.
See [how to run the suite](README.md) for safety requirements.

**Corrected on 30 December 2026.** The first version was wrong or incomplete
in four points:

* The long final sync does not come from reused space.
* The files had a quota of 4 GiB that slowed them down. The volume had none.
* The lead of the volume with a sync per segment did not hold on a second day.
* Smaller steps at expiry need no new file format.

## Why did a final sync take 50 seconds?

**ZFS wrote a whole 128 KiB block for each 4 KiB of data.** The first version
of this page blamed reused space. That was wrong.

Three things have to come together:

1. **Small writes.** Linux passes buffered writes to a volume on in 4 KiB
   pieces.
2. **`logbias=throughput`.** ZFS then logs each piece as a reference to its
   whole volume block.
3. **A flush while ZFS syncs the transaction group with that data.** The block
   cannot be changed any more, so ZFS writes a new copy of all of it for every
   log record ([dmu_sync()](https://github.com/openzfs/zfs/blob/zfs-2.4.4/module/zfs/dmu.c#L2163-L2170)).

The mode `late` shows it on purpose: 64 MiB, written once to unused space, and
one flush at that moment. Host A, `sync=standard`:

| Flushed before | Log bias | Volume block | Runs | Flush | Synchronous writes of the pool | Log records |
|---|---|---:|---:|---:|---:|---:|
| no | throughput | 128 KiB | 3 | 0.6–1.1 s | 0–48 MiB | 0 |
| once, 4 KiB | throughput | 128 KiB | 2 | 15.1–16.2 s | 2,055–2,071 MiB | 16,384 |
| once, 4 KiB | throughput | 16 KiB | 2 | 2.1–2.2 s | 238–250 MiB | 16,384 |
| once, 4 KiB | latency | 128 KiB | 2 | 0.6–0.7 s | 76–105 MiB | 16,384 |

16,384 records made 16,403 and 16,441 synchronous writes of 128 KiB: one block
for each record, 32 times the data. With 16 KiB blocks it is 4 times. In a
third run of the second line the data was spread over two groups. 10,402
records were late, with 10,443 such writes and 9.1 s.

**Why a new volume was quick:** it has no log yet. Its first flush makes one
and waits for the transaction group instead
([zil_create()](https://github.com/openzfs/zfs/blob/zfs-2.4.4/module/zfs/zil.c#L1034-L1056)).
One flush of 4 KiB before is enough to lose that. `probe-full` with `PRIME=1`
writes 1 GiB to unused space only, and its last sync took **34.1 s** with
4.8 GiB of synchronous writes (single run). Without it, the same took 6.4 s on
27 December.

In the first series, two of the three wrapping trials on B stalled as well,
for 25.3 and 13.3 s. The long syncs of 50.6 s on A and 22.0 s on B came last.

**What avoids it:** `logbias=latency`, which is the default, or volume blocks
near the size of the writes. The clear lead of the volume in the series below
needed `throughput`, the setting that makes the stall possible. Writes of whole
blocks past the page cache were not tested.

## Storage results

Median Mbit/s through both readers and all explicit syncs, three trials
per cell, with 1,000 Mbit/s offered. Each trial wrote 32 segments through
eight slots. File records and volume blocks were 128 KiB. Brackets give
the range. Rapid reuse can discard dirty data before it reaches disk.

**27 December, files under a quota of 4 GiB:**

| Host | Sync policy and log bias | Append | File ring | ZVOL |
|---|---|---:|---:|---:|
| A | End, latency | 670.9 [622.8–679.0] | 675.6 [669.3–707.2] | 636.1 [623.1–703.9] |
| B | End, latency | 808.5 [760.2–880.5] | 817.2 [810.7–848.8] | 779.0 [769.6–785.8] |
| A | Each 32 MiB, latency | 752.1 [743.5–837.6] | 792.3 [727.2–861.0] | 718.8 [716.9–747.2] |
| B | Each 32 MiB, latency | 587.0 [480.4–617.3] | 603.8 [532.2–697.4] | 664.7 [520.9–726.2] |
| A | Each 32 MiB, throughput | 759.9 [753.6–759.9] | 764.2 [749.3–790.6] | 911.8 [820.6–920.7] |
| B | Each 32 MiB, throughput | 644.7 [631.8–680.0] | 654.4 [644.9–722.2] | 772.4 [677.5–846.4] |

**30 December, no quota on the files,** host A only:

| Sync policy and log bias | Append | File ring | ZVOL |
|---|---:|---:|---:|
| End, latency | 776.7 [772.2–851.7] | 706.7 [657.9–819.5] | 695.1 [550.0–772.4] |
| Each 32 MiB, throughput | 745.0 [574.5–987.4] | 775.2 [753.1–978.0] | 362.4 [337.1–486.3] |

**With a sync per segment, the volume's lead turned round.** It was about 20%
on both hosts on the first day. On the second day the volume was half as fast
as the files on A. The pool was busier then: a transaction group completed every
0.9 to 1.8 s in the volume trials, against every 3.7 s or more in the volume
trials logged on 27 December. So a flush met a group in the middle of its sync
more often, and the cause above fits the bytes: in these groups the pool wrote
2.5 to 4.4 GB for each trial of 1.07 GB. On the first day the whole disk had
written 1.2 GB. The medians of the files were about the same on both days, so
the quota does not explain this series.

**With one final sync, the quota held the files back.** ZFS counts 24 times
the data that is not synced yet against a quota
([dsl_dir.c](https://github.com/openzfs/zfs/blob/zfs-2.4.4/module/zfs/dsl_dir.c#L1316-L1376)).
A writer over that limit waits for the next transaction group. With 4 GiB that
is at about 160 MiB. The launcher set no quota on the volume. Host A,
30 December, three trials each:

| Layout | Quota | At the readers | Longest write | Behind schedule (p99) |
|---|---|---:|---:|---:|
| Append | 4 GiB | 617.9 [555.9–833.7] | 1.4–1.8 s | 2.2–7.3 s |
| Append | none | 999.0 [998.8–999.2] | 7–17 ms | 0 s |
| File ring | 4 GiB | 779.4 [777.0–999.1] | 0.001–2.1 s | 0–3.4 s |
| File ring | none | 998.5 [998.4–999.0] | 1–2 ms | 0 s |

Without the quota all three layouts reached the readers at 997 to 999 Mbit/s,
and only the final sync differed.

**For a real spool under a quota,** the same rule means free space below the
quota of about 24 times the data of two transaction groups. At 1 Gbit/s and
5 s per group that is 30 GB. This figure follows from the source code and was
not measured.

With throughput bias, one final sync and all 32 segments live, right after the
wrapping trials, 27 December gave these **single runs** in Mbit/s. The files
had the quota.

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

**Smaller steps need no new format.** `dexpire` removes whole directories, and
one holds at least ten minutes of a spool object. With ten spool objects on one
file system, `allocstrat single` and `reallocint 1m`, a feed moves on to the
next object each minute, so a directory holds about one minute. In a check with
15 MiB missing, `dexpire` removed 3 of 40 one-minute units. With one object it
removed 10. Only `dexpire` ran there. That a running feed changes the object
each minute is from reading the code.

The original 78 trials completed 1,677,312 live reads, each compared byte for
byte. At every reuse one old record was looked up: its file was gone, or the new
article was in its place. After reopening, the segment markers on disk had the
right generation. The
count of 532,224 rejected references is not evidence of its own: it compares
numbers in memory that always differ. `generation.py` is the real test of a
stale read. A cyclic implementation needs a persistent generation and record
identity check across read and restart. Count and skip expired references
without pinning old bodies for offline peers. The fixture does not establish
crash safety or cold-read performance.

## Data

* [Storage](results/storage.csv) has the 78 original trials. Series
  `sync` and `buffered` used latency bias. `sync-throughput` and `focus`
  used throughput bias. A target of 2,000 or 32 slots denotes a single
  control per layout. Disk columns include whole-device activity.
* [Without a quota](results/noquota.csv) has the 33 trials of 30 December on A.
  Series `files` compares the quotas. The count of quota waits is of the whole
  host. The bytes are of groups that completed within the trial.
* [Late flushes](results/late.csv) has the 10 `late` runs and the 1 GiB probe.
  The byte counts are of the whole pool.
* [Expiry](results/expiry.csv) has the 24 original invocations. Cases
  `idle`, `unlink`, `scan` and `default` mean no removal, removal with
  marking off, forced unchanged scan and removal with marking. The suffix
  is the repetition index.
* [Probes](results/probes.csv) and [replays](results/replay.csv) are
  follow-ups of 27 December on A with the packaged launcher. `probes.csv` has
  volumes without a log, `replay.csv` volumes with one. Probe whole-device deltas
  span setup and teardown. Volume and completed group snapshots bracket
  the workload only. Empty volume fields apply to files.
* [Transaction groups](results/txgs.csv) lists the two large original
  groups and the groups that completed during the instrumented all-live
  volume passes plus the separately labelled next group for 16 KiB.
  Group indices are local to each selection.
