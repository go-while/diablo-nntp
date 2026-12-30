# Cyclic spool experiments

This is a Python storage model. Only the expiry series runs a Diablo program
(`dexpire`). It does not install a server, speak NNTP, or implement a production
spool. See [measurements and limitations](RESULTS.md).

**Destructive I/O on an isolated test pool.** The launcher creates a disposable
filesystem and, except in expiry mode, a 2 GiB ZVOL. It writes directly to the
new block device, deliberately overwrites records and corrupts test markers,
then destroys its own children. Never use a production pool. Other datasets
on the same pool can suffer long write stalls even with a small quota.
Use a trusted checkout. Inspect the scripts before running them as root.

## Requirements

* Linux with OpenZFS, Bash, systemd, udev with `/lib/udev/zvol_id`, util-linux,
  coreutils, a non-root `news` account and Python 3.10+ at `/usr/bin/python3`.
  Only the Python standard library is needed. The hosts used Python 3.13,
  OpenZFS 2.4.4 and Linux 7.0. The optional expiry run needs a compatible,
  trusted, little-endian v3 Diablo build supporting SipHash Message-ID history.
* Supply an existing mounted **scratch dataset with its own quota** in a
  dedicated pool. Allow at least 8 GiB available to the parent. Its mount
  point must be root-owned, without group or other write permission. Its
  ancestors must be trusted and traversable by the worker. Use ordinary
  path components without spaces. Keep snapshots, dependent clones and
  automated volume consumers off this scratch tree. The pool must be online.
* The process needs Linux I/O PSI, procfs and sysfs. It starts as `news` in
  a transient service with a private network, 2 GiB memory limit, no swap,
  two CPUs of quota and a 480 s time limit. Segment checks require more than
  3 GiB host memory available and full I/O pressure below 65% over 10 s.
  A check cannot interrupt an in-progress sync. Keep the host idle otherwise.
* Setup uses a new UUID, a 4 GiB filesystem quota (`FS_QUOTA`, see below), compression and dedup off,
  128 KiB file records, primary cache all, and `sync=standard`. There is no
  option to reuse an existing device. Cleanup checks GUIDs and refuses
  recursive destruction. Check the printed names after any interruption.
  In particular a host crash or SIGKILL can leave scratch children behind.

## Running

Run from this directory on the test host. Set `PARENT` to the ZFS **name**
of the existing scratch parent, including the pool and at least one child
component. A mount path is not a dataset name. Start with one smoke run.
Use one command at a time and save stdout and stderr outside the children.

```sh
sudo bash run.sh --create-scratch "$PARENT" smoke
sudo bash run.sh --create-scratch "$PARENT" probe throughput 128K
sudo bash run.sh --create-scratch "$PARENT" probe-full latency 128K
```

The last two options are the requested log bias (`latency` or `throughput`)
and volume block size (`16K` or `128K`). Defaults are latency and 128K.
The smoke run exercises both sync policies on all three storage layouts
and two separate generation controls. A probe writes eight 32 MiB segments
to a fresh volume without wrapping, then syncs once. Probe-full does the
same with 32 segments. **One final sync exceeded 50 seconds in testing.**

Two more modes show where that time went (see RESULTS.md):

```sh
sudo env PRIME=1 bash run.sh --create-scratch "$PARENT" late throughput 128K
sudo env FS_QUOTA=none bash run.sh --create-scratch "$PARENT" files
```

`late` writes 64 MiB once to unused space and flushes while ZFS syncs the
transaction group with that data. `PRIME=1` flushes one 4 KiB block before, so
that the volume has an intent log. It works with both probes too. Without it
the first flush of a new volume takes another path and is quick. With
`throughput` and 128K, `late` writes 2 GB to the pool.

`files` runs the two file layouts alone. `FS_QUOTA` is the quota of the
scratch filesystem, 4G by default, or `none` for the parent's quota only.

The longer series below reproduce the original workload order. The first
command includes a final higher-rate control. Omit `OVERDRIVE=1` to skip it.

```sh
sudo env OVERDRIVE=1 bash run.sh --create-scratch "$PARENT" sync latency 128K
sudo bash run.sh --create-scratch "$PARENT" buffered latency 128K
sudo bash run.sh --create-scratch "$PARENT" sync throughput 128K
sudo bash run.sh --create-scratch "$PARENT" focus throughput 128K
sudo env DEXPIRE="$(command -v dexpire)" bash run.sh --create-scratch "$PARENT" expiry
```

For expiry, set `DEXPIRE` to an absolute path if the binary is outside PATH.
An optional `DEXPIRE_LIBDIR` points to a trusted directory containing its
shared libraries. The test uses private configuration, a new synthetic
history and tiny directory entries. It never needs a running Diablo instance.
It compares the complete history against expected bytes after each invocation.
Do not deploy the `-h0` control on live history.

## Timings and checks

* Append gives each segment a unique file, uses cached descriptors and
  checks EOF before a header write and an article write. A file ring and
  a buffered raw volume use two positional writes. Each segment has a 4 KiB
  generation marker. The replay has 42 bundles per segment, each seven
  512-byte bodies and one 792,000-byte body, with deterministic synthetic
  contents, unique IDs per trial, 192-byte headers and Diablo-style framing.
* The schedule is absolute at 1,000 Mbit/s of body data with catch-up. Two
  readers verify each record with pread, one immediately and one eight
  bundles behind. Throughput credits body bytes once through reader drain
  and all explicit syncs. Reopen verification is outside the clock. Small
  pacing differences at the last bundle are expected.
* Regular trials use eight slots over 32 segments, exercising three wraps.
  Every old reference is checked and counted as stale after reuse. Slow
  live readers cause a failed trial. The separate `generation.py` control
  replaces a record mid-read and checks interrupted publication, damaged
  data and torn-marker detection in fresh processes. This tests a proposed
  protocol, not power-loss recovery. It runs after smoke and buffered.
* Sync mode waits for fdatasync after each segment. Buffered mode syncs all
  surviving descriptors after both readers finish. The final buffered control
  keeps all 32 segments live. Its ZVOL starts at zero over previously used
  space. The focused run repeats just the wrapping volume trials and then
  the three all-live layouts. Rapid wraps may drop dirty data before it
  reaches disk. Neither case measures long-term steady state.
* Require exit status zero, the applicable PASS or EXP_PASS and the final
  EXIT 0. Check BARRIER_PASS for both media where applicable. RESULT emits
  the schedule, delivered bytes, checks and monotonic nanosecond timing.
  Each sync interval in sync_ns has a start and end. Latency arrays give
  median, p99 and max in ms. CPU is user then system ms per Gbit for this
  process including both verifiers.
* COUNTERS samples the volume's logical Linux block counters (512-byte
  sectors) and completed pool transaction groups between snapshots. A null
  group list means the interval was unavailable or rolled out of the
  history. An empty list means no completion was observed. These numbers
  differ from the original CSV's whole-device traffic. POOL_WRITES lists the
  pool's cumulative writes before and after a run: size, then synchronous
  (single, aggregated) and asynchronous (single, aggregated). None measures
  physical NAND programming. Collect separate device statistics on an idle
  pool if investigating amplification.
