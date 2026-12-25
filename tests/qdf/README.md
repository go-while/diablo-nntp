# QDF • Linux relay experiment, 23 December 2026

This branch archives one benchmark on top of Diablo e3646a7e. Continue development on
`gw-pure-transit-v7`. This is neither a release nor a patch series for that branch.
The recorded rate applies only to the loopback experiment below.

## What ran

Two Diablo instances shared an external fixture history over a Unix socket.
Each used 200 established incoming connections and 200 downstream connections.
Each instance rotated 16 active lanes across four logical provider groups
in turns of 128 articles. All inputs carried traffic.
This was one machine with loopback traffic, not a physical 242 Gbit/s link.

The feeder uses a small input refill, scanning, multiple bounded pipes and
Linux peek/splice with buffered fallback. The history client can send a commit
and an already available next CHECK batch together. The server still makes
each decision and can combine replies. The service uses a reversible key
restricted to the fixture Message-ID namespace. Never use it for general news.

No body spool, queued retry or reader overview ran in QDF. A normal build does
not enable this path. Do not expose the fixture to real peers. A downstream
failure or loss of the authority invalidates a run.

| Recorded quantity | Value |
|---|---:|
| Initial history | 14,000,000,000 |
| CHECK decisions | 119,000,000 |
| Duplicate refusals | 95,200,000 |
| Verified unique deliveries | 23,800,000 |
| Entries retired | 21,420,000 |
| Final history | 14,002,380,000 |
| Pending / aborted / bad readbacks | 0 / 0 / 0 |
| Verified body bytes on shard 0 | 9,136,014,248,867 |
| Verified body bytes on shard 1 | 9,132,603,461,437 |
| Elapsed ns | 603,958,358,184 |

8 × 18,268,617,710,304 / 603,958,358,184 = **241.985130 Gbit/s**.
Count the verified payload once. The common clock excludes prefill and warm-up
and includes all 119 windows, expiry, drain, sync and final history readback.
This is one measurement, below the 250 Gbit/s target.

## Source and functional controls

Use a disposable unprivileged Linux test guest, isolated loopback, cgroup v2,
an x86-64-v3 CPU, SQLite development headers, the Diablo build dependencies
and the Go toolchain requested by the companion module. Allow at least 1,152
tasks and 4,096 open files. Use short paths for Unix sockets. Do not run
anything in a live news directory. Start with a clean Diablo tree. In the
example, P is a disposable clean checkout of go-while/go-pugleaf at
`635bb201c4a9299f3028fd01ba29692282a5f96c` and B is an empty absolute
directory for the synthetic trial. The patch targets only that exact Go
revision and is separate from the Diablo source. The Go project retains
its own licensing terms.

```bash
set -eu
Q=$PWD/tests/qdf
(cd "$Q" && sha256sum -c sources.sha256)
test "$(git -C "$P" rev-parse HEAD)" = 635bb201c4a9299f3028fd01ba29692282a5f96c
git -C "$P" apply --unidiff-zero "$Q/driver.patch"
(cd "$P" && sha256sum -c "$Q/driver.sha256")
mkdir "$B/EC"
./configure
export CPPFLAGS=-DDIABLO_BENCH_RELAY
make -j4
cp dbin/diablo "$B/EC/"
cp "$Q/start.py" "$B/"
printf '#!/bin/sh\nexec "$@"\n' >"$B/EC/wrap"
chmod 700 "$B/EC/wrap"
g++ -O3 -march=x86-64-v3 -std=c++20 -Wall -Wextra -pthread "$Q/history.cpp" -lsqlite3 -o "$B/history"
(cd "$P" && go test -buildvcs=false -mod=readonly -p 2 -tags 'netgo osusergo' \
  -ldflags '-X main.appVersion=e2e-test -linkmode external -extldflags -static' \
  -c -o "$B/compact" ./cmd/nntp-server)
cd "$B"
export GOMAXPROCS=4
./compact -test.run '^Test(ExactTrace|PoolRotation|LongTurn)$' -test.v
python3 -u "$Q/exercise.py" D4basepack
DO_SCREEN=1 python3 -u "$Q/exercise.py" D4pack
```

These synthetic controls use different initial populations and smaller packs.
They exercise correctness and do not reproduce the throughput measurement.
The measured binary hashes in `measured.sha256` identify the historical build.
Paths, toolchains and linked libraries can change binary hashes.
The recorded Go build used the cmd, internal and web directories and module
files. The six driver files are from the build manifest. Checksums for the
supporting Go overlay files are from the preserved source tree.

## Full run contract

The private article packs, system orchestration and machine logs are excluded.
The two pack files are immutable for the run. See the Go pack reader in
`driver.patch` for the framing. Per 10,000 timed deliveries, 9,999 were binary
and one was text. There were five CHECKs per delivery. Keep the synthetic
functional flag unset during capacity runs.

Use one fresh history directory and one private HIST_SOCKET shared by both
drivers and the service. Start history in capacity mode. Wait for READY and
the socket without opening a probe connection. Run TestWindows65536 once
per SHARD (0 and 1) with separate writable TMPDIR and cgroup paths. Each
CPU socket had 11 physical cores for the relay and 7 for the driver, both with
SMT siblings, with four physical cores total reserved for history.
The driver used GOMAXPROCS=10. The full harness provided CPU placement,
resource monitoring, private directories and the following settings.

```text
APP=D LAYOUT=D PURE=1 DIRECT=1 SHARED=1 SPLIT=0 OV=0
REPLICAS=2 CONNS=200 OUT=200 SLOTS=24 MIB=1
OH_CAPACITY=1 TOTAL=100000 DURATION=600 ROUNDS=160
WARM=400 MIXED=1 SENDFILE=3 VERIFY_K=64 CASES=0
OH_PEERS=4 OH_LANES=16 OH_QUANTUM=128 OH_COALESCE=1
OH_JOIN=1 OH_TAIL=1 OH_TX_K=0 OH_SMALL_STATUS=1
DBUF=128k DIABLO_BENCH_REFILL=16k DIABLO_BENCH_ARTICLE_4M=1
DIABLO_BENCH_SPLICE=1 DIABLO_BENCH_SPAN_DIR=$TMPDIR
OH_LINES64=1 OH_PEEK_K=384 OH_CORPUS=<private pack directory>
```

Stop on the first drained window at or beyond 600 seconds. Require both driver
PASS and WHOLE records, one ROW per driver per window, matching expiration
counts, full readback and HISTORY_OK. Use elapsed_ns from HISTORY_OK.
