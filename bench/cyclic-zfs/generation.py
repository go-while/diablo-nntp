"""Interrupt publication and replace a record during a read. Run via run.sh."""

import hashlib
import os
from pathlib import Path
import re
import struct
import subprocess
import sys

ROOT = Path(__file__).resolve().parent
PAGE = 4096
ACTION, MEDIUM, STAGE = sys.argv[1:]
if not (__debug__ and os.geteuid() and Path.cwd() == ROOT / "data"
        and ROOT.stat().st_uid == 0 and re.fullmatch(r"cz-[0-9a-f-]{36}-f", ROOT.name)
        and MEDIUM in ("ring", "zvol")):
    raise RuntimeError("use run.sh on a scratch dataset")
BASE = 0 if MEDIUM == "ring" else 2**31 - 4*1024**2


def openfd():
    if MEDIUM == "ring":
        return os.open("barrier", os.O_NOFOLLOW | os.O_RDWR)
    marker_file = ROOT / "volume"
    assert marker_file.stat().st_uid == 0 and not marker_file.is_symlink()
    dev = Path(marker_file.read_text().strip())
    assert re.fullmatch(r"/dev/zd[0-9]+", str(dev)) and dev.is_block_device()
    fd = os.open(dev, os.O_NOFOLLOW | os.O_RDWR)
    assert os.lseek(fd, 0, os.SEEK_END) == 2**31
    return fd


def child(action, stage):
    subprocess.run([sys.executable, "-I", "-B", __file__, action, MEDIUM, stage],
                   check=True, timeout=30)


def record(g):
    return b"Message-ID: <%016x" % g + b"@cyclic.invalid>\r\n\r\n" + bytes([g])*792000


def marker(g, valid):
    fields = struct.pack("!8sQQQ", b"CZslot1", 44, g, valid)
    page = (fields + hashlib.sha256(record(g)).digest()).ljust(PAGE-32, b"\0")
    return page + hashlib.sha256(page).digest()


def put(fd, data, offset):
    if os.pwrite(fd, data, BASE+offset) != len(data):
        raise RuntimeError("short write")
    os.fdatasync(fd)


def snapshot(fd, g, hook=None):
    a = os.pread(fd, PAGE, BASE)
    if len(a) != PAGE or hashlib.sha256(a[:-32]).digest() != a[-32:]:
        return "INVALID"
    if a != marker(g, 1):
        return "STALE"
    where = BASE + PAGE
    buf = os.pread(fd, PAGE, where)
    if hook:
        hook()
    buf += os.pread(fd, len(record(g))-PAGE, where+PAGE)
    if os.pread(fd, PAGE, BASE) != a:
        return "CHANGED"
    if len(buf) != len(record(g)) or hashlib.sha256(buf).digest() != a[32:64] or buf != record(g):
        return "BAD_DATA"
    return "SEND"


def main():
    if ACTION == "write":
        fd = openfd()
        g = int(STAGE[0])
        put(fd, marker(g, 0), 0)
        if STAGE.endswith("partial"):
            put(fd, record(g)[:PAGE], PAGE)
            os._exit(0)
        put(fd, record(g), PAGE)
        put(fd, marker(g, 1), 0)
        os._exit(0)
    if ACTION == "check":
        fd = openfd()
        values = [snapshot(fd, i) for i in [1, 2, 3]]
        assert values == STAGE.split(","), values
        os.close(fd)
        return
    assert ACTION == "control"
    if MEDIUM == "ring":
        os.close(os.open("barrier", os.O_CREAT | os.O_EXCL | os.O_RDWR, 0o600))
    child("write", "1")
    child("check", "SEND,STALE,STALE")
    fd = openfd()
    result = snapshot(fd, 1, lambda: child("write", "2"))
    assert result == "CHANGED"
    assert os.pread(fd, len(record(1)), BASE+PAGE) == record(2) != record(1)
    child("check", "STALE,SEND,STALE")
    child("write", "3partial")
    child("check", "STALE,STALE,STALE")
    child("write", "3")
    child("check", "STALE,STALE,SEND")
    put(fd, b"\x08", PAGE+12345)
    child("check", "STALE,STALE,BAD_DATA")
    put(fd, b"\x08", 79)
    child("check", "INVALID,INVALID,INVALID")
    os.close(fd)
    print("BARRIER_PASS", MEDIUM, "changed partial bad_data invalid")


if __name__ == "__main__":
    main()
