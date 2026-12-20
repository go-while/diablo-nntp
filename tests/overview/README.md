# Offline SQLite overview benchmark

`ovshadow` reads disposable snapshots to measure a shared overview layout. It
keeps each article's numbered memberships, its overview fields, and an
optional compressed header record. A numbered read walks the membership
index and joins to the narrow article table. A lookup by Message-ID uses the
exact bytes and returns the newest matching number in the group.

This is a stand-alone test tool. It needs a C99 compiler, POSIX monotonic
clock support, SQLite development headers and library, and Python 3 with
SQLite and zlib support. SQLite 3.22 and Python 3.7 are minimum versions
inferred from the APIs used. The test runs used newer versions. The build
and reader configuration for Diablo are independent of this tool.

## Build and check

```sh
make -C tests/overview
make -C tests/overview check
```

Set `CPPFLAGS` and `LDFLAGS` when SQLite headers and libraries are outside the
compiler's normal search path. For example, on FreeBSD with the `sqlite3` and
`py312-sqlite3` packages for Python 3.12:

```sh
make -C tests/overview CPPFLAGS=-I/usr/local/include LDFLAGS=-L/usr/local/lib check
```

The check covers holes, crossposts, repeated Message-IDs in one group,
64-bit article numbers, byte preservation, and snapshot integrity after reads.

## Load a fixture

Use a scratch directory and a fresh output name. The loader builds a sealed
SQLite file using the rollback journal. After the transaction finishes and
the database closes, it publishes the file without replacing an existing
snapshot. `ovshadow` opens that offline snapshot read-only.

Close the database before taking a snapshot. For a WAL database, checkpoint
all writes before closing. The reader uses SQLite's `immutable=1` option,
which skips locking and change detection. A read leaves the sealed file
unchanged and creates no WAL or shared-memory sidecars. A copy taken during
a write can contain incomplete or stale data. The reader cannot detect
such copies or recover from a hot journal. [SQLite URI filenames](https://sqlite.org/uri.html)

```sh
cd tests/overview
scratch=$(mktemp -d)
python3 shadow_test.py generate "$scratch/fixture" 250000
python3 shadow_test.py load "$scratch/fixture/rows.tsv" "$scratch/overview.sqlite" \
    --tails "$scratch/fixture/tails.tsv"
```

To use captured data, give `load` a binary TSV file with one record per
membership. Prefix each NNTP `OVER` row with the group name and a tab.
Include the original article number and line ending. Omit the status line
and the terminating dot. Capture from one consistent reader view. If two
memberships have the same Message-ID and different overview bytes, the
loader reports the inconsistency before publishing the snapshot. That
fixture cannot be represented by one shared record per Message-ID.
The built-in generator produces synthetic rows. The stock-daemon round-trip
results came from a separate capture harness outside this tool.

The optional `--tails` input takes one Message-ID, one tab, and a Base64
encoding of the corresponding header bytes per line. Import compresses
each decoded record with zlib. Range and Message-ID queries read only the
overview bytes. Evaluating arbitrary HDR/XPAT and the live writer requires
a separate implementation.

## Read and measure

```sh
./ovshadow "$scratch/overview.sqlite" range fixture.g000 1 5
./ovshadow "$scratch/overview.sqlite" lookup fixture.g000 '<0@fixture.invalid>'
./ovshadow "$scratch/overview.sqlite" bench fixture.g000 1 5000 50
```

`range` prints the stored rows in order with their article numbers. Gaps
produce no output. `lookup` prints zero or one row for a Message-ID within
that group. Both commands succeed on empty results. The SQL lookup searches
the whole snapshot for the named group and prints the stored article number.
In Diablo, an `OVER <Message-ID>` request scans the newest 100,000 slots at
most in the selected group (`OverStoreFindMessageId()`, called from
`xover.c`). It checks the hash and
compares the full Message-ID, then formats the number as zero for a by-ID
reply. The two paths therefore differ in search coverage and response framing.

`bench` repeats a numbered query on one SQLite connection and reports
SQLite's version, the requested sample count, rows and bytes per pass, and
elapsed p50 and p95 milliseconds. The timing includes stepping the query
and building article-number prefixes. It excludes database opening, the
input loader, NNTP formatting beyond the stored rows, and socket output.
Expect later passes to benefit from cached pages. Compare byte counts or
hash captured `range` output to check that two trials served equal data.
The reader's reported percentiles use the lower rank of each sorted sample position.

## Benchmark a single writer

`ovwriter` loads the arrival-ordered rows from `generate` into a disposable
database. All rows for one article must be adjacent. A batch limit counts
articles, so multiple memberships of one article stay together. Article
numbers come from the TSV number column, and the stored Xref field is
copied verbatim. Each committed batch publishes the membership rows and
advances each group's high-water mark. Exact replays keep the same rows.
An article can occupy several numbers in the same group. A different
article at an occupied (group, number), a conflicting payload, or an invalid
input row rolls back the current batch. Even a full batch is rolled back if
the next row is invalid, because that row could belong to its last article.

The writer also needs SQLite's UPSERT support, introduced in SQLite 3.24.
Run the standalone writer check and then benchmark fresh databases:

```sh
make -C tests/overview check-writer
cd tests/overview
scratch=$(mktemp -d)
python3 shadow_test.py generate "$scratch/fixture" 250000
python3 writer_test.py bench ./ovwriter "$scratch/fixture/rows.tsv" "$scratch"
```

On FreeBSD, use the same include and link paths as for the reader check:

```sh
make -C tests/overview CPPFLAGS=-I/usr/local/include LDFLAGS=-L/usr/local/lib check-writer
```

The benchmark defaults to three trials of 16, 128 and 1024 articles per
transaction. It rotates their order and creates and removes a fresh
database for each trial. Each trial reports input and stored row counts,
ingest duration, p95 commit latency, the largest observed WAL size after a
commit, final checkpoint time, and database size. The writer checks that
its connection uses WAL with `synchronous=FULL` and configures automatic
checkpoints at 4096 pages. The writer's p95 uses the nearest rank. Commit
latency includes a checkpoint when SQLite runs one during that commit.

To keep a database for inspection, initialize a fresh one and pass the
same arrival-ordered fixture. Query it after the writer exits and its
final checkpoint has completed:

```sh
python3 writer_test.py init "$scratch/writer.sqlite"
./ovwriter "$scratch/writer.sqlite" 128 "$scratch/fixture/rows.tsv"
./ovshadow "$scratch/writer.sqlite" range fixture.g000 1 20
```

The writer benchmark measures overview and membership data. Header
tails, local number allocation, simultaneous readers, expiry and daemon
integration are separate workloads.

## Exercise a loopback headfeed with SQLite

`headfeed.py` is an experimental sink for one local `dnewslink -H -I` and
fresh test data. It requires Python 3.9 or later and the SQLite features
used by [the offline converter](../../util/doverstore.md). A test driver
binds a listening TCP socket on 127.0.0.1 with an ephemeral port and starts
the process with the listener inherited. For example, from the repository
root in a test guest, with a private temporary directory named by `root`:

```python
with socket.socket() as listener:
    listener.bind(("127.0.0.1", 0))
    listener.listen()
    port = listener.getsockname()[1]
    fd = listener.fileno()
    process = subprocess.Popen(
        [sys.executable, "tests/overview/headfeed.py", root / "new.sqlite", str(fd)],
        pass_fds=(fd,),
    )
```

Connect the link to that port in STREAM and HEADFEED mode. Use unique
Message-IDs, plain unfolded group lists, and ordinary non-control articles.
The final Bytes field must contain the size and body line count generated
from the current queue. The sink strips Bytes and upstream Xref, numbers
each membership in arrival order, and appends the local Xref. It retains
headers and the group bounds in the DOVS schema. This disposable database
enforces unique IDs and omits the completed snapshot record. It cannot
replace a converted spool or serve NNTP reader commands.

The single writer uses WAL and FULL synchronization. Set `OV_BATCH` from
1 through 16 (default 12). When no further complete input is available
it commits without waiting for another article. A 239 follows the commit
of all memberships of that article. A failed batch aborts the trial.
A tmpfs run measures memory-backed I/O and provides no power-loss guarantee.

Run `python3 tests/overview/headfeed_test.py -v` from the repository root.
The checks use an independent connection, the converter's paged reader,
crossposts, rollback, and a fragmented next transfer. In performance runs
verify every expected group and Message-ID pair and count body bytes once
after both full-body delivery and the final overview commit. Connecting
this sink does not change the feeder's normal inbound acknowledgement.

For the opt-in pure relay build only, set `OV_RELAYS` on this fixture
to the exact number of input sessions (1 to 16). Point the feeder's
`DIABLO_BENCH_OV_PORT` at its listener, distinct from the body sink.
Each session must use STREAM and HEADFEED with one outstanding head.
The writer commits the complete heads ready together, up to one per
connection, independently of `OV_BATCH`. It never waits for a partial
frame in a transaction. The relay waits for the matching 239 before
recording history and acknowledging its source. Delivery to the body
sink has already happened if the overview step fails. A retry can
therefore duplicate delivery. This mode has no spool or retry queue.
Both modes require unfolded Newsgroups, Bytes and Xref fields. A folded
field of these types fails the trial instead of losing group membership.

Set `OV_WRITER_STATS=1` on a synchronous fixture for one summary on
standard error after all sessions close. The batch histogram is indexed by
heads per transaction. Commit bucket 0 is below 1 microsecond. Bucket k
starts at 2^(k-1) microseconds and ends before 2^k, with bucket 31
including all larger values. The implicit commit includes any automatic
checkpoint. The transaction total includes frame processing and commit.
Wall and CPU totals cover the whole service including warmup and idle time.
Use the driver's common measurement interval for throughput.
