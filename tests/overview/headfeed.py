"""One disposable Diablo headfeed sink for loopback benchmarks, not a reader."""

from contextlib import closing
from pathlib import Path
import hashlib
import os
import select
import socket
import sqlite3
import sys
import time

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "util"))
from doverstore import SCHEMA, check_destination, stored_message_id


def initialize(db):
    if db.execute("PRAGMA journal_mode=WAL").fetchone() != ("wal",):
        raise RuntimeError("WAL required")
    db.execute("PRAGMA synchronous=FULL")
    db.execute("PRAGMA foreign_keys=ON")
    db.executescript(SCHEMA)
    # This fixture requires a new Message-ID per input. Fail on any replay.
    db.execute("DROP INDEX article_by_message_id")
    db.execute("CREATE UNIQUE INDEX fixture_ids ON article(message_id)")


def insert(db, mid, header):
    if stored_message_id(header) != mid:
        raise ValueError("command/header Message-ID mismatch")
    groups = []
    sizes = b""
    kept = []
    for line in header.split(b"\r\n"):
        name, _, value = line.partition(b":")
        if name.lower() == b"bytes":
            # Input may already contain Bytes. dnewslink -H appends its own pair.
            sizes = value
        elif name.lower() == b"xref":
            continue
        else:
            if name.lower() == b"newsgroups":
                groups.extend(group.strip() for group in value.split(b","))
            kept.append(line)
    if not groups or not all(groups) or len(set(groups)) != len(groups):
        raise ValueError("invalid fixture groups")
    if len(sizes.split()) != 2:
        raise ValueError("expected final Bytes size and line count")
    size, lines = map(int, sizes.split())
    if size <= 0 or lines < 0:
        raise ValueError("missing size or line count")

    slots = []
    for group in groups:
        db.execute("INSERT INTO newsgroup(name,low,high,first,iteration) VALUES(?,1,1,1,0) "
                   "ON CONFLICT(name) DO UPDATE SET high=high+1", (group,))
        gid, number = db.execute("SELECT id,high FROM newsgroup WHERE name=?", (group,)).fetchone()
        slots.append((group, gid, number))
    xref = b" ".join(group + b":" + str(n).encode() for group, _, n in slots)
    payload = b"\r\n".join(kept + [b"Xref: read.invalid " + xref, b""])
    article = db.execute("INSERT INTO article(digest,message_id,header) VALUES(?,?,?)",
                         (hashlib.sha256(payload).digest(), mid, payload)).lastrowid
    received = int(time.time())
    for _, gid, number in slots:
        db.execute("INSERT INTO membership VALUES(?,?,?,?,?,?)",
                   (gid, number, article, received, size, lines))


def serve(conn, db):
    conn.settimeout(30)
    conn.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
    conn.sendall(b"200 fixture\r\n")
    with conn.makefile("rb") as stream:
        for command, answer in ((b"mode stream", b"203"), (b"mode headfeed", b"250")):
            if stream.readline(256).lower() != command + b"\r\n":
                raise ValueError("unexpected mode")
            conn.sendall(answer + b" ok\r\n")
        batch = int(os.getenv("OV_BATCH", "12"))
        if not 1 <= batch <= 16:
            raise ValueError("batch must fit the link streaming window")
        buf = bytearray()
        delimiter = b"\r\n.\r\n"
        while True:
            pending = []
            with db:
                while len(pending) < batch:
                    if buf[:6].lower() == b"quit\r\n":
                        break
                    end = buf.find(delimiter)
                    if end < 0:
                        if len(buf) > 1048576:
                            raise ValueError("oversized header")
                        # Never wait for more bytes with a transaction open.
                        if pending and not select.select([conn], [], [], 0)[0]:
                            break
                        data = stream.read1(65536)
                        if not data:
                            if buf:
                                raise ValueError("incomplete frame")
                            break
                        buf.extend(data)
                        continue
                    frame = bytes(buf[:end])
                    del buf[:end + len(delimiter)]
                    command, _, header = frame.partition(b"\r\n")
                    verb, _, mid = command.partition(b" ")
                    if (verb.lower() != b"takethis" or not mid or len(command) > 1024 or
                            end > 1048576 or not header.endswith(b"\r\n") or
                            b"\r\n\r\n" in header):
                        raise ValueError("expected header-only TAKETHIS")
                    insert(db, mid, header[:-2].replace(b"\r\n..", b"\r\n."))
                    pending.append(b"239 " + mid + b"\r\n")
            if pending:
                conn.sendall(b"".join(pending))
            elif buf.lower() == b"quit\r\n":
                conn.sendall(b"205 closing\r\n")
                return
            elif not buf:
                return
            else:
                raise ValueError("trailing data after QUIT")


def main(path, fd):
    with socket.socket(fileno=fd) as listener:
        if listener.getsockname()[0] != "127.0.0.1":
            raise ValueError("loopback fixture only")
        listener.settimeout(30)
        check_destination(path)
        path.touch(mode=0o600, exist_ok=False)
        with closing(sqlite3.connect(path)) as db:
            initialize(db)
            conn, _ = listener.accept()
            with conn:
                serve(conn, db)


if __name__ == "__main__":
    main(Path(sys.argv[1]), int(sys.argv[2]))
