#!/usr/bin/env python3
"""Single owner of a live DOVS v2 overview, run in the foreground as news."""

import argparse
from contextlib import closing, contextmanager
import fcntl
import hashlib
import os
from pathlib import Path
import selectors
import signal
import socket
import sqlite3
import stat
import struct
import sys
import tempfile
import time

from doverstore import (APPLICATION_ID, MAX_NUMBER, check_destination,
                        store_article, stored_message_id)

VERSION = 2
FRAME = struct.Struct("!4sQQI")  # version, database device and inode, payload length
MAX_FRAME = 1024 * 1024
MAX_HEADER = 512 * 1024
MAX_GROUPS = 4096
MAX_CLIENTS = 64
MAX_BATCH = 16
MAX_BATCH_BYTES = 2 * MAX_FRAME
CLIENT_TIMEOUT = 4.0
OK, REJECT, RETRY = b"O", b"R", b"T"


class Refused(Exception):
    """Permanent refusal of one offer. The rest of the batch can commit."""


class Retry(Exception):
    """The client must repeat policy checks against the current row."""


def private(path):
    if not path.is_absolute():
        raise ValueError("use an absolute database path")
    path = path.parent.resolve(strict=True) / path.name
    parent = path.parent.stat()
    if parent.st_uid != os.geteuid() or parent.st_mode & 0o077:
        raise ValueError("live directory must be private and owned by the writer")
    return path


def require_format(db, version):
    if (db.execute("PRAGMA application_id").fetchone() != (APPLICATION_ID,) or
            db.execute("PRAGMA user_version").fetchone() != (version,) or
            db.execute("SELECT id FROM snapshot").fetchall() != [(1,)]):
        raise ValueError("wrong or unfinished DOVS database")


def initialize(source, path):
    """Promote a private copy only. Never open the original for writing."""
    path = private(path)
    check_destination(path)
    source = source.resolve(strict=True)
    for suffix in ("-wal", "-shm", "-journal"):
        if os.path.lexists(str(source) + suffix):
            raise ValueError("source is not a closed snapshot")
    with tempfile.TemporaryDirectory(dir=path.parent) as tmp:
        target = Path(tmp) / "live"
        with closing(sqlite3.connect(source.as_uri() + "?mode=ro", uri=True)) as src, \
                closing(sqlite3.connect(target)) as db:
            require_format(src, 1)
            if src.execute("PRAGMA journal_mode").fetchone() != ("delete",):
                raise ValueError("convert and verify a single-file snapshot first")
            src.backup(db)
            if (db.execute("PRAGMA integrity_check").fetchall() != [("ok",)] or
                    db.execute("PRAGMA foreign_key_check").fetchone()):
                raise ValueError("failed snapshot integrity check")
            db.executescript("""
                PRAGMA synchronous=FULL;
                BEGIN IMMEDIATE;
                CREATE TABLE origin (
                    name BLOB PRIMARY KEY, low INTEGER NOT NULL, high INTEGER NOT NULL
                ) WITHOUT ROWID;
                INSERT INTO origin SELECT name,low,high FROM newsgroup;
                CREATE TABLE receipt (
                    message_id BLOB PRIMARY KEY, request BLOB NOT NULL,
                    received INTEGER NOT NULL
                ) WITHOUT ROWID;
                CREATE INDEX receipt_time ON receipt(received);
                CREATE TABLE suppressed (
                    message_id BLOB PRIMARY KEY, received INTEGER NOT NULL
                ) WITHOUT ROWID;
                CREATE INDEX suppressed_time ON suppressed(received);
                CREATE INDEX membership_time ON membership(received);
                PRAGMA user_version=2;
                COMMIT;
            """)
            if db.execute("PRAGMA journal_mode=WAL").fetchone() != ("wal",):
                raise ValueError("WAL is required")
        os.chmod(target, 0o600)
        os.link(target, path)
    fd = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


@contextmanager
def owner(path):
    """Lock a stable companion inode, separate from SQLite's POSIX locks."""
    st = path.lstat()
    if not stat.S_ISREG(st.st_mode) or st.st_nlink != 1 or st.st_uid != os.geteuid():
        raise ValueError("expected one private, writer-owned database")
    with open(str(path) + ".lock", "a+b") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        with closing(sqlite3.connect(path.as_uri() + "?mode=rw", uri=True,
                                     timeout=1, isolation_level=None)) as db:
            require_format(db, VERSION)
            if db.execute("PRAGMA journal_mode").fetchone() != ("wal",):
                raise ValueError("expected live WAL database")
            db.execute("PRAGMA foreign_keys=ON")
            db.execute("PRAGMA synchronous=FULL")
            if (db.execute("PRAGMA foreign_keys").fetchone() != (1,) or
                    db.execute("PRAGMA synchronous").fetchone() != (2,)):
                raise ValueError("cannot enable foreign keys and synchronous FULL")
            db.execute("PRAGMA wal_autocheckpoint=1000")
            db.execute("PRAGMA journal_size_limit=67108864")
            # Open the WAL before listening, even with no previous traffic.
            db.execute("BEGIN IMMEDIATE")
            db.execute("COMMIT")
            yield db, (st.st_dev, st.st_ino)


def integer(value, low=0, high=MAX_NUMBER):
    if not value or len(value) > 20 or not (value.isdigit() or value == b"-1"):
        raise Refused
    n = int(value)
    if not low <= n <= high:
        raise Refused
    return n


def parse(payload):
    # NUL-delimited metadata. Empty field starts the unmodified header.
    # G number/group, C exact authorized cancel, P early cancel.
    meta, sep, header = payload.partition(b"\0\0")
    if not sep or not header or len(header) > MAX_HEADER or b"\0" in header:
        raise Refused
    parts = meta.split(b"\0", 5 + 2 * MAX_GROUPS)
    if len(parts) < 5 or parts[0] != b"F":
        raise Refused
    _, size, lines, mid, host, *fields = parts
    if stored_message_id(header) != mid or not (host == b"=" or host.startswith(b"+")):
        raise Refused
    groups, cancels = {}, []
    for field in fields:
        if field.startswith(b"G"):
            number, _, name = field[1:].partition(b" ")
            if not name or name in groups or len(groups) >= MAX_GROUPS:
                raise Refused
            groups[name] = integer(number)
        elif field.startswith(b"C"):
            items = field[1:].split(b" ", 3)
            if len(items) != 4 or len(items[2]) != 64:
                raise Refused
            number, name, digest, target = items
            cancels.append((integer(number, 1), name, digest, target))
        elif field.startswith(b"N"):
            name, _, target = field[1:].partition(b" ")
            if not name or not target:
                raise Refused
            cancels.append((0, name, None, target))
        elif field.startswith(b"P") and len(field) > 1:
            cancels.append((0, None, None, field[1:]))
        else:
            raise Refused
    if len(cancels) > MAX_GROUPS:
        raise Refused
    # Authorization decisions may change between an ambiguous commit and
    # retry. The original article and submitted group numbers must not.
    digest = hashlib.sha256()
    for part in parts[:5] + [f for f in fields if f.startswith(b"G")]:
        digest.update(part + b"\0")
    digest.update(header)
    return (mid, groups, cancels, host, header, integer(size, 1, 2147483646),
            integer(lines, -1, 2147483647), digest.digest())


def refresh_low(db, group):
    # Expiry and cancel remove memberships, never reset the allocation high.
    row = db.execute("SELECT number FROM membership WHERE group_id=? "
                     "ORDER BY number LIMIT 1", (group,)).fetchone()
    low = row[0] if row else None
    db.execute("UPDATE newsgroup SET low=coalesce(?,high+(high<?)), "
               "first=max(first,coalesce(?,high+(high<?))) WHERE id=?",
               (low, MAX_NUMBER, low, MAX_NUMBER, group))


def release_article(db, article):
    # Invalidate a previously successful receipt even on a partial cancel.
    db.execute("UPDATE receipt SET request=x'' WHERE message_id="
               "(SELECT message_id FROM article WHERE id=?)", (article,))
    db.execute("DELETE FROM article WHERE id=? AND NOT EXISTS "
               "(SELECT 1 FROM membership WHERE article_id=?)", (article, article))


def cancel(db, operations, now):
    for number, name, digest, target in operations:
        if not number and name:
            # One negative lookup per valid group. Re-evaluate policy if
            # that group gained the target while the request was in flight.
            if db.execute("SELECT 1 FROM article a JOIN membership m ON a.id=m.article_id "
                          "JOIN newsgroup g ON m.group_id=g.id WHERE g.name=? "
                          "AND a.message_id=?", (name, target)).fetchone():
                raise Retry
            continue
        if not number:
            # Only readercanlock all requests an early cancel.
            db.execute("INSERT OR IGNORE INTO suppressed VALUES (?,?)", (target, now))
            continue
        row = db.execute(
            "SELECT m.group_id,a.id,hex(a.digest) FROM membership m "
            "JOIN newsgroup g ON m.group_id=g.id JOIN article a ON a.id=m.article_id "
            "WHERE g.name=? AND m.number=? AND a.message_id=?",
            (name, number, target)).fetchone()
        if row:
            group, article, actual = row
            if actual.encode() != digest:
                raise Retry
            db.execute("DELETE FROM membership WHERE group_id=? AND number=?", (group, number))
            release_article(db, article)
            refresh_low(db, group)


def apply(db, payload, now):
    mid, groups, cancels, host, header, size, lines, request = parse(payload)
    previous = db.execute("SELECT request FROM receipt WHERE message_id=?", (mid,)).fetchone()
    if previous:
        if previous[0] != request:
            raise Refused
        return
    if db.execute("SELECT 1 FROM suppressed WHERE message_id=?", (mid,)).fetchone():
        raise Refused
    if db.execute("SELECT 1 FROM article WHERE message_id=?", (mid,)).fetchone():
        # Existing converted record without a live receipt.
        raise Refused

    positions = []
    xref = bytearray(b"Xref: " + host[1:])
    for name, requested in groups.items():
        row = db.execute("SELECT id,low,high,first FROM newsgroup WHERE name=?", (name,)).fetchone()
        if not row:
            raise Retry
        group, low, high, first = row
        number = requested or (high + 1)
        if number > MAX_NUMBER:
            raise Refused
        if requested and db.execute("SELECT 1 FROM membership WHERE group_id=? AND number=?",
                                    (group, number)).fetchone():
            raise Refused
        # An empty active group has a placeholder low, including high+1
        # after expiry. A slave's first locator can skip trillions of
        # numbers. Start both LIST and GROUP at the actual first row.
        if high == 0 or low > high:
            low = first = number
        if host != b"=":
            xref.extend(b" " + name + b":" + str(number).encode())
        db.execute("UPDATE newsgroup SET low=?,high=?,first=? WHERE id=?",
                   (min(low, number), max(high, number), min(first, number), group))
        positions.append((group, number))
    if positions:
        if host != b"=":
            header += bytes(xref) + b"\r\n"
        if len(header) > MAX_HEADER:
            raise Refused
        article = store_article(db, header)
        db.executemany("INSERT INTO membership VALUES (?,?,?,?,?,?)",
                       ((group, number, article, now, size, lines) for group, number in positions))
    cancel(db, cancels, now)
    if positions or cancels:
        db.execute("INSERT INTO receipt VALUES (?,?,?)", (mid, request, now))


def commit_batch(db, payloads):
    """One commit per ready batch. Neither savepoint release nor WAL write is an ACK."""
    replies = []
    now = int(time.time())
    try:
        db.execute("BEGIN IMMEDIATE")
        for payload in payloads:
            db.execute("SAVEPOINT offer")
            try:
                apply(db, payload, now)
                replies.append(OK)
            except (Refused, Retry) as error:
                db.execute("ROLLBACK TO offer")
                replies.append(REJECT if isinstance(error, Refused) else RETRY)
            db.execute("RELEASE offer")
        db.execute("COMMIT")
    except (sqlite3.Error, ValueError) as error:
        if db.in_transaction:
            db.execute("ROLLBACK")
        print("overview transaction failed:", error, file=sys.stderr, flush=True)
        return [RETRY] * len(payloads)
    return replies


def expire_batch(db, cutoff, limit=256):
    """Retire at most limit memberships and limit keys per table, atomically."""
    try:
        db.execute("BEGIN IMMEDIATE")
        rows = db.execute(
            "SELECT group_id,number,article_id FROM membership INDEXED BY membership_time "
            "WHERE received<? ORDER BY received LIMIT ?", (cutoff, limit)).fetchall()
        db.executemany("DELETE FROM membership WHERE group_id=? AND number=?",
                       ((group, number) for group, number, _ in rows))
        for article in {row[2] for row in rows}:
            release_article(db, article)
        for group in {row[0] for row in rows}:
            refresh_low(db, group)
        more = len(rows) == limit
        for table in ("receipt", "suppressed"):
            cursor = db.execute(
                f"DELETE FROM {table} WHERE message_id IN (SELECT message_id FROM {table} "
                "WHERE received<? ORDER BY received LIMIT ?)", (cutoff, limit))
            more |= cursor.rowcount == limit
        db.execute("COMMIT")
        return len(rows), more
    except sqlite3.Error:
        if db.in_transaction:
            db.execute("ROLLBACK")
        raise


class Retention:
    def __init__(self, days):
        self.seconds = days * 86400
        self.due = 0

    def __call__(self, db, now):
        if now < self.due:
            return 0
        count, more = expire_batch(db, int(time.time()) - self.seconds)
        # One bounded transaction per event-loop turn, even with a backlog.
        self.due = now if more else now + 30
        return count


def wal_blocked(db, limit=64 * 1024 * 1024):
    # journal_size_limit only takes effect when the WAL can be reset. A
    # reader pinning an old snapshot can prevent that indefinitely.
    size = db.execute("PRAGMA page_size").fetchone()[0]
    busy, pages, copied = db.execute("PRAGMA wal_checkpoint(PASSIVE)").fetchone()
    if pages < 0 or busy:
        return True
    if pages * size < limit:
        return False
    if copied < pages:
        return True
    # A reader of the newest pages can still prevent a rewind.
    db.execute("PRAGMA busy_timeout=0")
    try:
        return db.execute("PRAGMA wal_checkpoint(TRUNCATE)").fetchone()[0] != 0
    finally:
        db.execute("PRAGMA busy_timeout=1000")


def run(db, identity, listener, maintenance=None):
    """One bounded frame and one reply per connection. Never wait to fill a batch."""
    stopping = False
    blocked = False
    next_check = 0
    clients = {}
    totals = dict(offers=0, batches=0, accepted=0, refused=0, retries=0, expired=0)

    def stop(signum, frame):
        nonlocal stopping
        stopping = True

    def close_client(client, reply=None):
        selector.unregister(client)
        del clients[client]
        if reply:
            try:
                client.sendall(reply)
            except OSError:
                pass  # The peer can safely repeat a committed request.
        client.close()

    def flush(ready):
        if not ready:
            return
        started = time.monotonic()
        replies = ([RETRY] * len(ready) if blocked else
                   commit_batch(db, [payload for _, payload in ready]))
        totals["offers"] += len(ready)
        totals["batches"] += 1
        for (client, _), reply in zip(ready, replies):
            totals[{OK: "accepted", RETRY: "retries", REJECT: "refused"}[reply]] += 1
            close_client(client, reply)
        delay = time.monotonic() - started
        if delay >= 1:
            print("slow overview commit", len(ready), delay, file=sys.stderr, flush=True)

    def receive(client):
        buf, _ = clients[client]
        if len(buf) < FRAME.size:
            chunk = client.recv(FRAME.size - len(buf))
            if not chunk:
                close_client(client)
                return
            buf.extend(chunk)
            if len(buf) < FRAME.size:
                return
        magic, dev, ino, size = FRAME.unpack_from(buf)
        if magic != b"DOW2" or (dev, ino) != identity or size > MAX_FRAME:
            close_client(client, RETRY)
            return
        if not size:
            close_client(client, RETRY if blocked else OK)  # this exact database
            return
        chunk = client.recv(min(65536, FRAME.size + size - len(buf)))
        if not chunk:
            close_client(client)
            return
        buf.extend(chunk)
        if len(buf) == FRAME.size + size:
            return bytes(buf[FRAME.size:])

    with selectors.DefaultSelector() as selector:
        selector.register(listener, selectors.EVENT_READ)
        signal.signal(signal.SIGTERM, stop)
        signal.signal(signal.SIGINT, stop)
        print("READY DOVS 2 WAL FULL", flush=True)
        report = time.monotonic() + 60
        try:
            while not stopping:
                now = time.monotonic()
                if now >= next_check:
                    pressure = wal_blocked(db)
                    if pressure != blocked:
                        print("DOVS WAL", "paused" if pressure else "resumed", flush=True)
                    blocked = pressure
                    next_check = now + 1
                ready = []
                size = 0
                for key, _ in selector.select(0.25):
                    client = key.fileobj
                    if client is listener:
                        # Admit the already queued peers together. Accepting
                        # just one per turn can serialize complete one-shot
                        # requests even when many workers are waiting.
                        for _ in range(MAX_CLIENTS):
                            try:
                                client, _ = listener.accept()
                            except BlockingIOError:
                                break
                            if len(clients) >= MAX_CLIENTS:
                                client.close()
                                break
                            client.setblocking(False)
                            clients[client] = bytearray(), time.monotonic() + CLIENT_TIMEOUT
                            selector.register(client, selectors.EVENT_READ)
                        continue
                    try:
                        payload = receive(client)
                    except BlockingIOError:
                        continue
                    except OSError:
                        close_client(client)
                        continue
                    if payload:
                        if len(ready) == MAX_BATCH or size + len(payload) > MAX_BATCH_BYTES:
                            flush(ready)
                            ready, size = [], 0
                        ready.append((client, payload))
                        size += len(payload)
                flush(ready)
                now = time.monotonic()
                for client, (_, deadline) in list(clients.items()):
                    if now >= deadline:
                        close_client(client, RETRY)
                if maintenance and not blocked:
                    totals["expired"] += maintenance(db, now)
                if now >= report:
                    print("DOVS", totals, flush=True)
                    report = now + 60
        finally:
            for client in list(clients):
                close_client(client)
            print("DOVS", totals, flush=True)


def serve(path, maintenance=None):
    path = private(path)
    address = Path(str(path) + ".sock")
    with owner(path) as (db, identity), socket.socket(socket.AF_UNIX) as listener:
        if os.path.lexists(address):
            if not stat.S_ISSOCK(address.lstat().st_mode):
                raise ValueError("socket path already occupied")
            address.unlink()  # stale endpoint, after acquiring the exclusive lock
        listener.bind(str(address))
        try:
            os.chmod(address, 0o600)
            listener.setblocking(False)
            listener.listen(MAX_CLIENTS)
            run(db, identity, listener, maintenance)
        finally:
            address.unlink(missing_ok=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="action", required=True)
    init = commands.add_parser("init", help="create a live copy of a verified closed snapshot")
    init.add_argument("snapshot", type=Path)
    init.add_argument("database", type=Path)
    daemon = commands.add_parser("serve", help="run foreground writer as the reader account")
    daemon.add_argument("database", type=Path)
    policy = daemon.add_mutually_exclusive_group(required=True)
    policy.add_argument("--retention-days", type=int, help="retire older memberships and receipts")
    policy.add_argument("--keep-all", action="store_true", help="no expiry, including pre-cancels")
    args = parser.parse_args()
    os.umask(0o077)
    try:
        if args.action == "init":
            initialize(args.snapshot, args.database)
        else:
            if not args.keep_all and not 1 <= args.retention_days <= 36500:
                raise ValueError("retention-days must be in 1..36500")
            serve(args.database, None if args.keep_all else Retention(args.retention_days))
    except (ValueError, OSError, sqlite3.Error) as error:
        parser.exit(1, f"doverwriter: {error}\n")


if __name__ == "__main__":
    main()
