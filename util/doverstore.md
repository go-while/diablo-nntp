# Offline SQLite overview conversion

The offline tool builds one SQLite database from a consistent copy of a
stopped reader's `dactive.kp`, group tree and `dexpire.ctl`. Keep that copy
unchanged through conversion and verification. Supply the reader's
`readergrouphash` value explicitly. For the `crc` layout, supply `--hash`
if the reader's `hash` setting differs from `crc`. If that setting has a
compatibility method after a slash, use the first method. The exporter uses
the native index ABI, so build it on a system that can read the source's byte
order and layout.
Compressed data files require a build with zlib. Python 3.9 or newer with
SQLite 3.24 or newer is required.

```sh
./configure
make dbin/doverstore-export
python3 util/doverstore.py convert --layout crc \
  --active /snapshot/dactive.kp --group-root /snapshot/group \
  --expire-ctl /snapshot/dexpire.ctl /new/overview.sqlite
python3 util/doverstore.py verify --layout crc \
  --active /snapshot/dactive.kp --group-root /snapshot/group \
  --expire-ctl /snapshot/dexpire.ctl /new/overview.sqlite
```

The exporter opens its source files read-only. The destination goes outside
the group tree and must be new. Conversion uses WAL and `synchronous=FULL`.
It commits groups in a private temporary database, then records completion,
checkpoints, closes and publishes the file without replacing an existing
destination. The destination directory must support hard links. This tool is
an opt-in build target and has no daemon configuration or install step.

The format has SQLite application ID `DOVS` and `user_version` 1. A snapshot
records its conversion time so verification uses the same legacy read-age
cutoff. Each group keeps its active `NB` and `NE`, the lower bound used by
`GROUP`, and the index iteration. An article keeps its exact header bytes
and the last Message-ID field when readable. Memberships store their own
64-bit article number, receive time, byte count and line count. Identical
headers share a record. Separate header variants of the same Message-ID
retain separate records, so conversion preserves their payload bytes.

The native walk covers every active group, including empty groups. Missing,
cancelled, expired, track-only and age-hidden rows remain holes. The exporter
uses the default legacy point-read rules and reports unsupported index
headers instead of repairing them. Verification compares group bounds and
the ordered numbers, metadata and header bytes of every row. It also checks
SQLite integrity, references, article index keys and completion. The opt-in integration test
compares the result with the daemon's `OverStoreReadPoint()` on a separate
disposable fixture. The legacy API opens some files read-write, which is why
the tool uses its own read-only native source adapter.

## Page visibility

A numbered SQLite read uses an inclusive upper bound fixed at the start,
with a cursor that advances by the last number returned. Each page reads at
most 64 rows on an autocommit connection and ends its statement before any
rows are consumed. An already fetched page keeps the rows it copied. Later
pages see deletions and insertions committed before their query runs, for
numbers above the cursor and within the original bound. They never revisit
earlier numbers. A short page ends the scan. Offline verification expects a
stable database throughout.

## Tool checks

`python3 tests/overview/offline_test.py` holds a partially consumed page
while a second connection changes memberships and checkpoints the WAL.
To run the native parity check after building the regular test binaries and
`dbin/ovlegacy-test`, set `DIABLO_OVERVIEW_TOOL` to the absolute path of
`util/doverstore.py` and run `TestOfflineOverviewSQLite` from `tests/e2e`.
