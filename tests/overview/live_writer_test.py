#!/usr/bin/env python3
"""DOVS live writer, including a real dropped response and process restart."""

from concurrent.futures import ThreadPoolExecutor
from contextlib import closing, contextmanager, ExitStack, redirect_stderr
from io import StringIO
import ast
import os
import signal
from pathlib import Path
import socket
import sqlite3
import subprocess
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "util"))
import doverstore as store
import doverwriter as writer


def article(mid=b"<one@test.invalid>", groups=(b"G0 a", b"G0 b"), extra=b""):
    fields = [b"F", b"120", b"4", mid, b"+news", *groups]
    return b"\0".join(fields) + b"\0\0Message-ID: " + mid + b"\r\n" + extra


class Live(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        root = Path(tmp.name)
        self.snapshot = root / "snapshot"
        self.path = root / "live"
        with closing(sqlite3.connect(self.snapshot)) as db:
            db.executescript(store.SCHEMA)
            db.execute("INSERT INTO snapshot VALUES (1,0)")
            db.executemany("INSERT INTO newsgroup VALUES (?,?,1,0,1,0)", [(1, b"a"), (2, b"b")])
            db.commit()
        writer.initialize(self.snapshot, self.path)

    def test_owner_and_version(self):
        with self.assertRaises(FileExistsError):
            writer.initialize(self.snapshot, self.path)
        with self.assertRaises(ValueError), writer.owner(self.snapshot):
            pass
        with writer.owner(self.path) as (db, _):
            self.assertEqual(db.execute("PRAGMA synchronous").fetchone(), (2,))
            with self.assertRaises(BlockingIOError), writer.owner(self.path):
                pass

    def test_atomic_batch(self):
        first = article()
        with writer.owner(self.path) as (db, _):
            conflict = article(b"<two@test.invalid>", (b"G0 a", b"G1 b"))
            high = article(b"<wide@test.invalid>", (b"G2199023255784 a",))
            self.assertEqual(writer.commit_batch(db, [
                first, first, first + b"X: changed\r\n", conflict, b"F", high,
                article(b"<bad@test.invalid>", (b"G0 b", b"G0 unknown"))
            ]), [b"O", b"O", b"R", b"R", b"R", b"O", b"T"])
            self.assertEqual(db.execute("SELECT high FROM newsgroup ORDER BY id").fetchall(),
                             [(2199023255784,), (1,)])
            self.assertEqual(db.execute("SELECT count(*) FROM membership").fetchone(), (3,))
            self.assertIn(b"Xref: news a:1 b:1\r\n", db.execute(
                "SELECT header FROM article WHERE id=1").fetchone()[0])
            self.assertEqual(db.execute("PRAGMA foreign_key_check").fetchall(), [])

    def test_cancel_races_and_partial_crosspost(self):
        with writer.owner(self.path) as (db, _):
            self.assertEqual(writer.commit_batch(db, [article()]), [b"O"])
            def replace(spec):
                return article(b"<replace@test.invalid>", (b"G0 a", spec))
            target = b"<one@test.invalid>"
            stale = replace(b"C1 a " + b"0"*64 + b" " + target)
            missed = replace(b"Na " + target)
            self.assertEqual(writer.commit_batch(db, [stale, missed]), [b"T", b"T"])
            self.assertEqual(db.execute("SELECT sum(high) FROM newsgroup").fetchone(), (2,))
            digest = db.execute("SELECT hex(digest) FROM article").fetchone()[0].encode()
            good = replace(b"C1 a " + digest + b" " + target)
            self.assertEqual(writer.commit_batch(db, [good, good, article()]), [b"O", b"O", b"R"])
            self.assertEqual(db.execute("SELECT low,high,first FROM newsgroup ORDER BY id").fetchall(),
                             [(2, 2, 2), (1, 1, 1)])
            self.assertEqual(db.execute("SELECT group_id,number FROM membership ORDER BY group_id")
                             .fetchall(), [(1, 2), (2, 1)])
            early = article(b"<cancel@test.invalid>", (b"Na <later@test.invalid>",
                                                        b"P<later@test.invalid>"))
            self.assertEqual(writer.commit_batch(db, [early, article(b"<later@test.invalid>")]),
                             [b"O", b"R"])
            self.assertEqual(db.execute("PRAGMA foreign_key_check").fetchall(), [])

    def test_empty_slave_bounds(self):
        with writer.owner(self.path) as (db, _):
            for i, n in enumerate((2199023255784, 3199023255784)):
                mid = b"<%d@test.invalid>" % i
                writer.apply(db, article(mid, (b"G%d a" % n,)), 100)
                self.assertEqual(db.execute("SELECT low,high,first FROM newsgroup WHERE id=1")
                                 .fetchone(), (n, n, n))
                self.assertEqual(writer.expire_batch(db, 101), (1, False))
                self.assertEqual(db.execute("SELECT low,high,first FROM newsgroup WHERE id=1")
                                 .fetchone(), (n + 1, n, n + 1))
            writer.apply(db, article(), 102)
            self.assertEqual(db.execute("SELECT low,high,first FROM newsgroup WHERE id=1")
                             .fetchone(), (n + 1, n + 1, n + 1))

    def test_pinned_wal(self):
        with writer.owner(self.path) as (db, _), closing(sqlite3.connect(self.path)) as reader:
            reader.execute("BEGIN")
            reader.execute("SELECT count(*) FROM membership").fetchone()
            self.assertEqual(writer.commit_batch(db, [article()]), [b"O"])
            self.assertTrue(writer.wal_blocked(db, 1))
            self.assertFalse(writer.wal_blocked(db))
            reader.rollback()
            self.assertFalse(writer.wal_blocked(db, 1))
            self.assertEqual(reader.execute("SELECT count(*) FROM membership").fetchone(), (2,))

    def test_expire_while_reading(self):
        with writer.owner(self.path) as (db, _), closing(sqlite3.connect(self.path)) as reader:
            writer.apply(db, article(), 100)
            writer.apply(db, article(b"<live@test.invalid>", (b"G0 a",)), 101)
            reader.execute("BEGIN")
            self.assertEqual(reader.execute("SELECT count(*) FROM membership").fetchone(), (3,))
            self.assertEqual(writer.expire_batch(db, 100), (0, False))
            self.assertEqual(writer.expire_batch(db, 101, 1), (1, True))
            self.assertEqual(db.execute("SELECT count(*) FROM article").fetchone(), (2,))
            self.assertEqual(writer.expire_batch(db, 101), (1, False))
            self.assertEqual(db.execute("SELECT count(*) FROM article").fetchone(), (1,))
            self.assertEqual(reader.execute("SELECT count(*) FROM membership").fetchone(), (3,))
            reader.rollback()
            self.assertEqual(reader.execute("SELECT low,high,first FROM newsgroup ORDER BY id")
                             .fetchall(), [(2, 2, 2), (2, 1, 2)])
            self.assertEqual(reader.execute("SELECT count(*) FROM receipt").fetchone(), (1,))
            self.assertEqual(writer.commit_batch(db, [article()]), [b"O"])
            self.assertEqual(reader.execute("SELECT high FROM newsgroup ORDER BY id").fetchall(),
                             [(3,), (2,)])
            self.assertEqual(reader.execute("PRAGMA integrity_check").fetchall(), [("ok",)])
            self.assertEqual(reader.execute("PRAGMA foreign_key_check").fetchall(), [])

    def recovery_batch(self):
        # Large enough to force page allocation even with the smaller
        # records and all indexes already in the database.
        return [article(b"<small@test.invalid>"),
                article(b"<large@test.invalid>", extra=(b"X-Test: " + b"a"*800 + b"\r\n") * 500)]

    def check_recovery(self):
        with writer.owner(self.path) as (db, _):
            self.assertEqual(db.execute("SELECT high FROM newsgroup ORDER BY id").fetchall(),
                             [(1,), (1,)])
            self.assertEqual(db.execute("SELECT message_id FROM receipt").fetchall(),
                             [(b"<one@test.invalid>",)])
            self.assertEqual(db.execute("SELECT count(*) FROM membership").fetchone(), (2,))
            self.assertEqual(db.execute("SELECT count(*) FROM article").fetchone(), (1,))
            for _ in range(2):
                self.assertEqual(writer.commit_batch(db, self.recovery_batch()), [b"O", b"O"])
            self.assertEqual(db.execute("SELECT high FROM newsgroup ORDER BY id").fetchall(),
                             [(3,), (3,)])
            self.assertEqual(db.execute("SELECT count(*) FROM membership").fetchone(), (6,))
            self.assertEqual(db.execute("SELECT count(*) FROM receipt").fetchone(), (3,))
            self.assertEqual(db.execute("PRAGMA integrity_check").fetchall(), [("ok",)])
            self.assertEqual(db.execute("PRAGMA foreign_key_check").fetchall(), [])

    def test_full_during_batch(self):
        with writer.owner(self.path) as (db, _):
            self.assertEqual(writer.commit_batch(db, [article()]), [b"O"])
            cap = db.execute("PRAGMA page_count").fetchone()[0] + 4
            self.assertEqual(db.execute(f"PRAGMA max_page_count={cap}").fetchone(), (cap,))
            trace = []
            db.set_trace_callback(lambda s: trace.append(s) if s == "RELEASE offer" else None)
            errors = StringIO()
            with redirect_stderr(errors):
                self.assertEqual(writer.commit_batch(db, self.recovery_batch()), [b"T", b"T"])
            self.assertIn("database or disk is full", errors.getvalue())
            self.assertEqual(trace, ["RELEASE offer"])
            self.assertFalse(db.in_transaction)
        self.check_recovery()

    def test_crash_before_commit(self):
        with writer.owner(self.path) as (db, _):
            self.assertEqual(writer.commit_batch(db, [article()]), [b"O"])
        # The child uses the real transaction routine. Stop at COMMIT
        # preparation after both savepoints have been released. A small
        # page cache ensures uncommitted pages reach the WAL first.
        child = """
import os, signal, sqlite3, sys
from pathlib import Path
from live_writer_test import writer, Live
with writer.owner(Path(sys.argv[1])) as (db, _):
    db.execute("PRAGMA cache_size=8")
    def gate(op, name, *rest):
        if op == sqlite3.SQLITE_TRANSACTION and name == "COMMIT":
            os.kill(os.getpid(), signal.SIGKILL)
        return sqlite3.SQLITE_OK
    db.set_authorizer(gate)
    writer.commit_batch(db, Live().recovery_batch())
"""
        proc = subprocess.run([sys.executable, "-B", "-c", child, self.path],
                              cwd=Path(__file__).parent, timeout=15)
        self.assertEqual(proc.returncode, -signal.SIGKILL)
        self.assertGreater(Path(str(self.path) + "-wal").stat().st_size, 32)
        self.check_recovery()

    def test_commit_failure(self):
        with writer.owner(self.path) as (db, _):
            db.set_authorizer(lambda op, arg, *rest: sqlite3.SQLITE_DENY
                              if op == sqlite3.SQLITE_TRANSACTION and arg == "COMMIT"
                              else sqlite3.SQLITE_OK)
            self.assertEqual(writer.commit_batch(db, [article()]), [b"T"])
            self.assertFalse(db.in_transaction)
            self.assertEqual(db.execute("SELECT sum(high) FROM newsgroup").fetchone(), (0,))
            for table in ("membership", "receipt", "article"):
                self.assertEqual(db.execute("SELECT count(*) FROM " + table).fetchone(), (0,))

    @contextmanager
    def server(self):
        proc = subprocess.Popen([sys.executable, writer.__file__, "serve", self.path, "--retention-days", "30"],
                                stdout=subprocess.PIPE)
        try:
            self.assertEqual(proc.stdout.readline(), b"READY DOVS 2 WAL FULL\n")
            yield proc
        finally:
            proc.terminate()
            proc.wait(timeout=8)
            proc.stdout.close()

    def request(self, body, lost=False, wrong=False):
        st = self.path.stat()
        prefix = writer.FRAME.pack(b"DOW2", st.st_dev, st.st_ino + int(wrong), len(body))
        with socket.socket(socket.AF_UNIX) as client:
            client.settimeout(8)
            client.connect(str(self.path) + ".sock")
            client.sendall(prefix[:6])
            client.sendall(prefix[6:] + body)
            if not lost:
                return client.recv(1)

    def test_backlog_batches_without_waiting(self):
        # Stage a real burst while the process is parked. No timing guesses
        # about overlap between clients or how long a disk commit takes.
        st = self.path.stat()
        with self.server() as proc, ExitStack() as stack:
            proc.send_signal(signal.SIGSTOP)
            clients = []
            try:
                _, status = os.waitpid(proc.pid, os.WUNTRACED)
                self.assertTrue(os.WIFSTOPPED(status))
                for i in range(2 * writer.MAX_BATCH + 1):
                    client = stack.enter_context(socket.socket(socket.AF_UNIX))
                    clients.append(client)
                    client.settimeout(8)
                    client.connect(str(self.path) + ".sock")
                    body = article(b"<burst%d@test.invalid>" % i)
                    client.sendall(writer.FRAME.pack(b"DOW2", st.st_dev, st.st_ino, len(body)) + body)
            finally:
                proc.send_signal(signal.SIGCONT)
            for client in clients:
                self.assertEqual(client.recv(1), b"O")
            proc.terminate()
            self.assertEqual(proc.wait(timeout=8), 0)
            totals = ast.literal_eval(proc.stdout.read().decode().splitlines()[-1].split(" ", 1)[1])
            self.assertEqual(totals["accepted"], len(clients))
            self.assertEqual(totals["batches"], 3)
            with closing(sqlite3.connect(self.path.as_uri() + "?mode=ro", uri=True)) as db:
                self.assertEqual(db.execute("SELECT count(*) FROM membership").fetchone(),
                                 (2 * len(clients),))

    def test_lost_reply_and_recovery(self):
        with self.server() as proc:
            self.assertEqual(self.request(b"", wrong=True), b"T")
            self.request(article(), lost=True)
            with closing(sqlite3.connect(self.path.as_uri() + "?mode=ro", uri=True)) as reader:
                for _ in range(50):
                    if reader.execute("SELECT count(*) FROM membership").fetchone() == (2,):
                        break
                    self.request(b"")
                else:
                    self.fail("commit not visible before crash")
            proc.kill()
            proc.wait(timeout=8)
        with self.server():
            with ThreadPoolExecutor(max_workers=8) as pool:
                results = list(pool.map(self.request, [article()] * 32))
            self.assertEqual(results, [b"O"] * 32)
            with closing(sqlite3.connect(self.path.as_uri() + "?mode=ro", uri=True)) as db:
                self.assertEqual(db.execute("SELECT count(*) FROM membership").fetchone(), (2,))
                self.assertEqual(db.execute("SELECT sum(high) FROM newsgroup").fetchone(), (2,))
                self.assertEqual(db.execute("PRAGMA integrity_check").fetchone(), ("ok",))


if __name__ == "__main__":
    unittest.main()
