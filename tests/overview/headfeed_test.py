"""Transactional and reader checks for the disposable headfeed fixture."""

from contextlib import ExitStack, closing
import os
from pathlib import Path
import socket
import sqlite3
import subprocess
import sys
import tempfile
import unittest

from headfeed import initialize, insert
from doverstore import sqlite_rows


def header(mid, groups, sizes=b"789 11"):
    return (b"Message-ID: " + mid + b"\r\nNewsgroups: " + groups +
            b"\r\nBytes: 123\r\nXref: old.invalid stale.test:12\r\nBytes: " + sizes)


class HeadfeedTest(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.path = Path(scratch.name) / "fixture.sqlite"
        self.db = sqlite3.connect(self.path)
        self.addCleanup(self.db.close)
        initialize(self.db)

    def test_final_bytes_and_reader_visibility(self):
        first, second = b"<1@fixture.invalid>", b"<2@fixture.invalid>"
        with closing(sqlite3.connect(self.path, isolation_level=None)) as reader:
            with self.db:
                insert(self.db, first, header(first, b"a.test,b.test"))
                self.assertIsNone(reader.execute("SELECT id FROM article").fetchone())
            with self.db:
                insert(self.db, second, header(second, b"b.test", b"888 0"))
            self.assertEqual(reader.execute("SELECT low,high,first FROM newsgroup ORDER BY id").fetchall(),
                             [(1, 1, 1), (1, 2, 1)])
            a = list(sqlite_rows(reader, 1, 1, 2))
            b = list(sqlite_rows(reader, 2, 1, 2))
            self.assertEqual(a, b[:1])
            self.assertEqual([(n, size, lines, mid) for n, _, size, lines, _, mid, _ in b],
                             [(1, 789, 11, first), (2, 888, 0, second)])
            self.assertTrue(a[0][4].endswith(b"Xref: read.invalid a.test:1 b.test:1\r\n"))
            self.assertTrue(b[1][4].endswith(b"Xref: read.invalid b.test:2\r\n"))
            self.assertNotIn(b"stale.test", a[0][4])
            self.assertNotIn(b"Bytes:", a[0][4])

    def test_replay_rolls_back_crosspost(self):
        mid = b"<1@fixture.invalid>"
        with self.db:
            insert(self.db, mid, header(mid, b"a.test"))
        with self.assertRaises(sqlite3.IntegrityError), self.db:
            insert(self.db, mid, header(mid, b"a.test,b.test"))
        self.assertEqual(self.db.execute("SELECT name,high FROM newsgroup").fetchall(),
                         [(b"a.test", 1)])
        self.assertEqual(self.db.execute("SELECT count(*) FROM membership").fetchone(), (1,))

    def test_reply_after_commit_with_fragmented_next_frame(self):
        path = self.path.with_name("wire.sqlite")
        with socket.socket() as listener:
            listener.bind(("127.0.0.1", 0))
            listener.listen()
            fd = listener.fileno()
            proc = subprocess.Popen([sys.executable, Path(__file__).with_name("headfeed.py"),
                                     path, str(fd)], pass_fds=(fd,))
            self.addCleanup(proc.wait, 5)
            self.addCleanup(proc.kill)
            with socket.create_connection(listener.getsockname(), 5) as conn, conn.makefile("rb") as f:
                self.assertEqual(f.readline(), b"200 fixture\r\n")
                conn.sendall(b"MODE STREAM\r\nMODE HEADFEED\r\n")
                self.assertEqual(f.readline(), b"203 ok\r\n")
                self.assertEqual(f.readline(), b"250 ok\r\n")

                def frame(mid):
                    return b"TAKETHIS " + mid + b"\r\n" + header(mid, b"a.test,b.test") + b"\r\n\r\n.\r\n"

                ids = [f"<{n}@fixture.invalid>".encode() for n in range(25)]
                conn.sendall(frame(ids[0]) + frame(ids[1])[:-1])
                self.assertEqual(f.readline(), b"239 " + ids[0] + b"\r\n")
                with closing(sqlite3.connect(path, isolation_level=None)) as reader:
                    self.assertEqual(reader.execute("SELECT high FROM newsgroup").fetchall(),
                                     [(1,), (1,)])
                    conn.sendall(b"\n" + b"".join(map(frame, ids[2:])) + b"QUIT\r\n")
                    for mid in ids[1:]:
                        self.assertEqual(f.readline(), b"239 " + mid + b"\r\n")
                    self.assertEqual(f.readline(), b"205 closing\r\n")
                    for group in (1, 2):
                        self.assertEqual([r[5] for r in sqlite_rows(reader, group, 1, 25)], ids)
            self.assertEqual(proc.wait(5), 0)

    def test_synchronous_relays(self):
        path = self.path.with_name("relays.sqlite")
        with socket.socket() as listener, ExitStack() as stack:
            listener.bind(("127.0.0.1", 0))
            listener.listen()
            fd = listener.fileno()
            proc = subprocess.Popen([sys.executable, Path(__file__).with_name("headfeed.py"),
                                     path, str(fd)], pass_fds=(fd,), env=dict(os.environ, OV_RELAYS="2"))
            self.addCleanup(proc.wait, 5)
            self.addCleanup(proc.kill)

            def connect():
                c = stack.enter_context(socket.create_connection(listener.getsockname(), 5))
                f = stack.enter_context(c.makefile("rb"))
                self.assertEqual(f.readline(), b"200 fixture\r\n")
                c.sendall(b"MODE STREAM\r\nMODE HEADFEED\r\n")
                self.assertEqual(f.readline(), b"203 ok\r\n")
                self.assertEqual(f.readline(), b"250 ok\r\n")
                return c, f

            a, fa = connect()
            b, fb = connect()
            first, second = b"<1@fixture.invalid>", b"<2@fixture.invalid>"

            def frame(mid):
                return b"TAKETHIS " + mid + b"\r\n" + header(mid, b"a.test,b.test") + b"\r\n\r\n.\r\n"

            a.sendall(frame(second)[:-1])
            b.sendall(frame(first))
            self.assertEqual(fb.readline(), b"239 " + first + b"\r\n")
            with closing(sqlite3.connect(path, isolation_level=None)) as reader:
                self.assertEqual(reader.execute("SELECT high FROM newsgroup").fetchall(), [(1,), (1,)])
                a.sendall(b"\n")
                self.assertEqual(fa.readline(), b"239 " + second + b"\r\n")
                for group in (1, 2):
                    self.assertEqual([r[5] for r in sqlite_rows(reader, group, 1, 2)], [first, second])
            b.sendall(b"QUIT\r\n")
            self.assertEqual(fb.readline(), b"205 closing\r\n")
        self.assertEqual(proc.wait(5), 0)

    def test_folded_groups_abort(self):
        mid = b"<1@fixture.invalid>"
        with self.assertRaisesRegex(ValueError, "folded"), self.db:
            insert(self.db, mid, header(mid, b"a.test\r\n ,b.test"))
        self.assertEqual(self.db.execute("SELECT count(*) FROM membership").fetchone(), (0,))

    def test_incomplete_metadata_aborts_batch(self):
        first, second = b"<1@fixture.invalid>", b"<2@fixture.invalid>"
        with self.assertRaises(ValueError), self.db:
            insert(self.db, first, header(first, b"a.test"))
            insert(self.db, second, header(second, b"b.test", b"999"))
        for table in ("newsgroup", "article", "membership"):
            self.assertEqual(self.db.execute("SELECT count(*) FROM " + table).fetchone(), (0,))


if __name__ == "__main__":
    unittest.main()
