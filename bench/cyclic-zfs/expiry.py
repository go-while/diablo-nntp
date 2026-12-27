"""Run a private dexpire on synthetic v3 entries, never on a live history."""

import json
import os
from pathlib import Path
import re
import resource
import struct
import subprocess
import time

ROOT = Path(__file__).resolve().parent
SITE = Path.cwd()
if not (__debug__ and os.geteuid() and SITE == ROOT / "data" and ROOT.stat().st_uid == 0
        and re.fullmatch(r"cz-[0-9a-f-]{36}-f", ROOT.name)):
    raise RuntimeError("use run.sh on a scratch dataset")
os.umask(0o077)
NOW = int(time.time()//600)*10
SPOOL = SITE / "spool/news"
HISTORY = SITE / "dhistory"
CONFIG = SITE / "diablo.config"
BUCKET = 19200
COUNT = 288 * BUCKET
LIVE = 42
FIRST = COUNT - LIVE*BUCKET
HEADS = 1 << 22
OFFSET = 16 + 4*HEADS + 28
ROW = struct.Struct("<IIIIHHIi")


def directory(k):
    return SPOOL / ("D.%08x" % (NOW - (287-k)*10))


def fill():
    for path in (SPOOL, SITE / "log", SITE / "run"):
        path.mkdir(parents=True, exist_ok=False)
    CONFIG.write_text(f"""version 2.0
path_home {SITE}
path_spool {SPOOL}
path_dspoolctl {SITE}/dspool.ctl
path_generallog %s/general.log
path_incominglog NONE
path_drincominglog NONE
active off
remember 2
hsize 4m
msgidhash siphash
hash crc
""")
    (SITE / "dspool.ctl").write_text(
        "spool 00\n maxsize 1m\nend\nmetaspool trad\n spool 00\nend\nexpire * trad\n")
    data = bytearray(OFFSET + COUNT*28)
    struct.pack_into("<IIHHHH", data, 0, 0xA1B2C3D5, HEADS, 3, 28, 16, 1)
    for i in range(COUNT):
        gmt = NOW - (287 - i//BUCKET)*10
        key = i+1
        struct.pack_into("<I", data, 16 + (key & (HEADS-1))*4, key)
        ROW.pack_into(data, OFFSET+i*28, max(key-HEADS, 0), gmt, key, 0, 1,
                      100 + (0x4000 if i < FIRST else 0), i % BUCKET*80, 79)
    with HISTORY.open("xb") as f:
        f.write(data)
        f.flush()
        os.fdatasync(f.fileno())
    for k in range(288-LIVE+1, 288):
        d = directory(k)
        d.mkdir()
        (d / "B.0001").write_bytes(b"L"*4096)
    return data


def add_old():
    old = directory(288-LIVE)
    old.mkdir()
    (old / "B.0001").write_bytes(b"O"*(2*1024**2))


def call(name, extra, marks, expected):
    cmd = [ROOT / "dexpire", "-C", CONFIG, "-f", HISTORY, "-a", "-q", "-O1", *extra]
    env = {"HOME": str(SITE), "TMPDIR": str(SITE), "PATH": "/usr/bin:/bin",
           "DIABLO_CONFIG_PATH": str(CONFIG)}
    if "LD_LIBRARY_PATH" in os.environ:
        env["LD_LIBRARY_PATH"] = os.environ["LD_LIBRARY_PATH"]
    before = resource.getrusage(resource.RUSAGE_CHILDREN)
    start = time.monotonic_ns()
    run = subprocess.run(cmd, cwd=SITE, capture_output=True, env=env, timeout=60)
    wall = (time.monotonic_ns()-start)/1e6
    after = resource.getrusage(resource.RUSAGE_CHILDREN)
    out = (run.stdout + run.stderr).decode(errors="replace")
    print("DE_OUTPUT", name, repr(out[-1300:]), flush=True)
    assert run.returncode == 0 and "history write failed" not in out
    assert not directory(288-LIVE).exists() and len(list(SPOOL.iterdir())) == LIVE-1
    assert all((directory(k) / "B.0001").read_bytes() == b"L"*4096 for k in range(288-LIVE+1, 288))
    if marks is None:
        assert "history file will not be updated" in out
    else:
        assert f", {marks} articles marked expired" in out
    with HISTORY.open("rb") as f:
        for i in range(0, len(expected), 1024**2):
            assert f.read(1024**2) == expected[i:i+1024**2], (i, name)
        assert not f.read(1)
    print("EXP", json.dumps(dict(case=name, rows=COUNT, marked=marks, wall_ms=wall,
                                 user_ms=1000*(after.ru_utime-before.ru_utime),
                                 sys_ms=1000*(after.ru_stime-before.ru_stime),
                                 compared=len(expected))), flush=True)


def main():
    expected = fill()
    for rep in range(3):
        if rep:
            where = OFFSET + 28*FIRST
            for i in range(FIRST, FIRST+BUCKET):
                struct.pack_into("<H", expected, OFFSET+28*i+18, 100)
            with HISTORY.open("r+b") as f:
                f.seek(where)
                f.write(expected[where:where+28*BUCKET])
        add_old()
        call(f"unlink{rep}", ["-h0"], None, expected)
        add_old()
        for i in range(FIRST, FIRST+BUCKET):
            struct.pack_into("<H", expected, OFFSET+28*i+18, 0x4064)
        call(f"default{rep}", [], BUCKET, expected)
        call(f"idle{rep}", [], None, expected)
        call(f"scan{rep}", ["-h1"], 0, expected)
    print("EXP_PASS")


if __name__ == "__main__":
    main()
