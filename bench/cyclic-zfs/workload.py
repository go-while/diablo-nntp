"""Linux storage model. Always use run.sh on a dedicated test host."""

import ctypes
import json
import math
import os
from pathlib import Path
import queue
import random
import re
import resource
import stat
import struct
import subprocess
import sys
import time
from collections import deque
from concurrent.futures import ThreadPoolExecutor

ROOT = Path(__file__).resolve().parent
MIB = 1024**2
SEGMENT = 32 * MIB
BODY_BYTES = 7 * 512 + 792000
clock = time.monotonic_ns


def check(condition, message):
    if not condition:
        raise RuntimeError(message)


def log(name, **fields):
    print(name, json.dumps(fields, separators=(",", ":")), flush=True)


def guard():
    available = next(line for line in Path("/proc/meminfo").read_text().splitlines()
                     if line.startswith("MemAvailable:"))
    pressure = Path("/proc/pressure/io").read_text().splitlines()[1]
    memory = int(available.split()[1])
    full = float(pressure.split()[1].split("=")[1])
    check(memory > 3 * MIB and full < 65, f"pressure guard: {memory} KiB, full={full}%")


def samples(values):
    if not values:
        return None
    v = sorted(values)
    return [round(x / 1e6, 4) for x in (v[len(v)//2], v[math.ceil(.99*len(v))-1], v[-1])]


def snapshot(pool, device):
    # Pool-wide TXGs and the block layer's logical ZVOL traffic are separate.
    # Linux reports sectors in units of 512 bytes, even with larger volblocks.
    result = {"ns": clock()}
    if device:
        fields = (Path("/sys/class/block") / device.name / "stat").read_text().split()
        result["zvol"] = dict(read_B=int(fields[2])*512, written_B=int(fields[6])*512,
                              writes=int(fields[4]), flushes=int(fields[15]) if len(fields) > 15 else None)
    try:
        table = (Path("/proc/spl/kstat/zfs") / pool / "txgs").read_text().splitlines()
        result["txg"] = [dict(zip(table[0].split(), line.split())) for line in table[1:]]
    except (OSError, IndexError) as error:
        result["txg_error"] = str(error)
    return result


def emit_counters(before, after):
    old = before.pop("txg", None)
    new = after.pop("txg", None)
    completed = None
    if old and new:
        previous = {row["txg"] for row in old if row["state"] == "C"}
        # If the history rolled completely, avoid reporting a partial interval.
        if any(row["txg"] in previous for row in new):
            completed = [row for row in new
                         if row["state"] == "C" and row["txg"] not in previous]
    log("COUNTERS", before=before, after=after, completed_pool_txgs=completed)


def intent_log(pool):
    """The volume's own ZIL counters. Indirect records are the ones that log a whole block."""
    name = (ROOT / "objset").read_text().strip()
    rows = (line.split() for line in (Path("/proc/spl/kstat/zfs") / pool / name).read_text().splitlines())
    return {row[0]: int(row[2]) for row in rows
            if row and re.fullmatch(r"zil_(commit|itx|itx_(indirect|needcopy|copied))_(count|bytes)", row[0])}


def tx_waits():
    """Host-wide counts of writers that had to wait. A quota makes them wait long before it is full."""
    rows = (line.split() for line in Path("/proc/spl/kstat/zfs/dmu_tx").read_text().splitlines())
    return {row[0]: int(row[2]) for row in rows
            if row and row[0] in ("dmu_tx_quota", "dmu_tx_delay", "dmu_tx_dirty_delay", "dmu_tx_dirty_over_max")}


def groups(pool):
    table = (Path("/proc/spl/kstat/zfs") / pool / "txgs").read_text().splitlines()
    return {int(line.split()[0]): line.split()[2] for line in table[1:]}


def settle(pool):
    """Wait until the transaction group that is open now is complete."""
    group, limit = max(groups(pool)), clock() + 60*10**9
    while groups(pool).get(group) != "C":
        check(clock() < limit, "transaction group did not complete")
        time.sleep(.01)


def volume():
    marker = ROOT / "volume"
    check(marker.stat().st_uid == 0 and not marker.is_symlink(), "invalid volume marker")
    path = Path(marker.read_text().strip())
    check(re.fullmatch(r"/dev/zd[0-9]+", str(path)) and path.is_block_device(), "invalid device")
    return path


def open_volume():
    fd = os.open(volume(), os.O_RDWR | os.O_NOFOLLOW)
    check(stat.S_ISBLK(os.fstat(fd).st_mode) and os.lseek(fd, 0, os.SEEK_END) == 2**31,
          "unexpected scratch volume")
    return fd


def prime():
    """Flush once, so that the volume has an intent log. Nothing reads or reuses this block."""
    fd = open_volume()
    check(os.pwrite(fd, b"p"*4096, 2**31-4096) == 4096, "short write")
    os.fdatasync(fd)
    os.close(fd)
    log("PRIMED")


def late(pool, size=64*MIB):
    """Write once to unused space and flush while that data's transaction group syncs."""
    device, fd = volume(), open_volume()
    data = random.Random(741).randbytes(size)
    push = ctypes.CDLL(None, use_errno=True).sync_file_range
    push.argtypes = (ctypes.c_int, ctypes.c_int64, ctypes.c_int64, ctypes.c_uint)
    settle(pool)
    before, log_before = snapshot(pool, device), intent_log(pool)
    first = max(groups(pool))
    check(os.pwrite(fd, data, 0) == size, "short write")
    # Hand the dirty pages to the volume. This does not flush it.
    check(push(fd, 0, size, 7) == 0, "sync_file_range")
    last = max(groups(pool))
    limit = clock() + 20*10**9
    while (state := groups(pool).get(last)) not in ("S", "C") and clock() < limit:
        time.sleep(.0005)
    start = clock()
    os.fdatasync(fd)
    stop = clock()
    settle(pool)
    after, log_after = snapshot(pool, device), intent_log(pool)
    check(os.pread(fd, size, 0) == data, "bad data")
    os.close(fd)
    log("LATE", size=size, groups=[first, last], state=state, flush_ms=round((stop-start)/1e6, 3),
        zil={key: log_after[key]-log_before[key] for key in log_after})
    emit_counters(before, after)


class Articles:
    """Seven short records and one large record per bundle, unique ID per trial."""

    def __init__(self):
        rng = random.Random(741)
        self.binary = [rng.randbytes(792000) for _ in range(24)]
        self.text = [rng.randbytes(512) for _ in range(32)]

    def body(self, n):
        return self.binary[(n//8) % 24] if n % 8 == 7 else self.text[n % 32]

    @staticmethod
    def header(n):
        h = b"Message-ID: <%016x" % n + b"@cyclic.invalid>\r\nNewsgroups: alt.test\r\nX-Pad: "
        return h.ljust(188, b"x") + b"\r\n\r\n"

    def frame(self, n):
        size = len(self.body(n)) + 192
        return struct.pack("<5B3xIII4x", 255, 153, 1, 24, 4, 192, size, size+25)

    def verify(self, record, n):
        check(len(record) == 217 + len(self.body(n)) and record[:24] == self.frame(n)
              and record[24:216] == self.header(n) and record[-1] == 0
              and record[216:-1] == self.body(n), f"bad record {n}")


class Store:
    def __init__(self, mode, rep, slots):
        self.mode = mode
        self.path = Path(f"{mode}-{rep}")
        self.epoch = 1000 + rep
        self.live = [None] * slots
        self.slots = slots
        self.base = 0
        if mode == "append":
            self.path.mkdir()
        elif mode == "ring":
            self.fd = os.open(self.path, os.O_CREAT | os.O_EXCL | os.O_RDWR, 0o600)
        elif mode == "zvol":
            # The final all-live case starts at zero and overlaps earlier extents.
            self.base = (rep-1)*512*MIB if slots != 32 else 0
            check(self.base + slots*SEGMENT <= 2**31, "volume bounds")
            self.fd = open_volume()
        else:
            raise ValueError(mode)

    def position(self, slot):
        return 0 if self.mode == "append" else self.base + slot*SEGMENT

    def begin(self, g):
        slot = g % self.slots
        old = self.live[slot]
        if old:
            self.live[slot] = None
            if self.mode == "append":
                os.close(old[1])
                (self.path / str(old[0])).unlink()
        if self.mode == "append":
            fd = os.open(self.path / str(g), os.O_CREAT | os.O_EXCL | os.O_RDWR, 0o600)
        else:
            fd = self.fd
        start = self.position(slot)
        marker = struct.pack("<16sQQ", b"CZ-exp1", self.epoch, g).ljust(4096, b"\0")
        check(os.pwrite(fd, marker, start) == 4096, "short marker write")
        self.live[slot] = (g, fd)
        return fd, start+4096

    def write(self, fd, at, frame, article):
        if self.mode == "append":
            check(os.fstat(fd).st_size == at and os.lseek(fd, at, os.SEEK_SET) == at, "bad EOF")
            check(os.write(fd, frame) == 24 and os.write(fd, article) == len(article),
                  "short sequential write")
        else:
            check(os.pwrite(fd, frame, at) == 24 and os.pwrite(fd, article, at+24) == len(article),
                  "short positional write")

    def readers(self, inbox, articles, expected, total):
        count = size = 0
        reads, delays = [], []
        while (item := inbox.get()) is not None:
            refs, published = item
            for g, at, length, seq in refs:
                slot = g % self.slots
                current = self.live[slot]
                check(current and current[0] == g, "live reader fell behind")
                t = clock()
                data = os.pread(current[1], length, at)
                reads.append(clock()-t)
                check(self.live[slot] is current, "overwritten during live read")
                articles.verify(data, seq)
                count += 1
                size += len(articles.body(seq))
            delays.append(clock()-published)
        check(count == expected and size == total, "reader accounting")
        return dict(count=count, body_B=size, read_ms=samples(reads), delay_ms=samples(delays))

    def reopen(self, articles, refs, per_segment):
        for fd in {fd for _, fd in self.live}:
            os.close(fd)
        ok = skip = 0
        if self.mode != "append":
            fd = open_volume() if self.mode == "zvol" else os.open(self.path, os.O_RDONLY)
        for slot in range(self.slots):
            newest = len(refs)-self.slots+slot
            if self.mode == "append":
                fd = os.open(self.path / str(newest), os.O_RDONLY)
            marker = os.pread(fd, 4096, self.position(slot))
            check(len(marker) == 4096 and marker[:32] == struct.pack(
                "<16sQQ", b"CZ-exp1", self.epoch, newest), "bad marker on reopen")
            for segment in range(slot, len(refs), self.slots):
                for g, at, length, seq in refs[segment]:
                    if (self.epoch, g) != struct.unpack_from("<QQ", marker, 16):
                        check(g != newest, "false stale")
                        skip += 1
                    else:
                        check(g == newest, "false live")
                        articles.verify(os.pread(fd, length, at), seq)
                        ok += 1
            if self.mode == "append":
                os.close(fd)
                (self.path / str(newest)).unlink()
        if self.mode == "append":
            self.path.rmdir()
        else:
            os.close(fd)
            if self.mode == "ring":
                self.path.unlink()
        check(ok == self.slots*per_segment and skip == (len(refs)-self.slots)*per_segment,
              "reopen accounting")
        return dict(valid=ok, stale=skip)


def trial(pool, mode, rep, articles, *, buffered, segments=32, slots=8, bundles=42, rate=1000):
    check(segments % slots == 0 and 4096 + bundles*(BODY_BYTES + 8*217) <= SEGMENT,
          "bad geometry")
    guard()
    store = Store(mode, rep, slots)
    total = segments*bundles*BODY_BYTES
    expected = segments*bundles*8
    refs = [[] for _ in range(segments)]
    queues = [queue.SimpleQueue(), queue.SimpleQueue()]
    lagged = deque()
    writes, lag, syncs, rotations = [], [], [], []
    held = stale = stored = 0

    def flush(fd):
        begin = clock()
        os.fdatasync(fd)
        syncs.append((begin, clock()))

    log("BEGIN", mode=mode, rep=rep, segments=segments, slots=slots, buffered=buffered)
    device = volume() if mode == "zvol" else None
    before = snapshot(pool, device)
    waits = tx_waits()
    with ThreadPoolExecutor(2) as threads:
        fans = [threads.submit(store.readers, q, articles, expected, total) for q in queues]
        try:
            usage = resource.getrusage(resource.RUSAGE_SELF)
            start = clock()
            for g in range(segments):
                guard()
                t = clock()
                slot = g % slots
                prev = store.live[slot]
                if prev:
                    old_g, old_at, _, old_seq = refs[g-slots][7]
                    prefix = os.pread(prev[1], 128, old_at)
                    check(prefix == articles.frame(old_seq) + articles.header(old_seq)[:104],
                          "bad prefix before reuse")
                fd, at = store.begin(g)
                rotations.append(clock()-t)
                for k in range(bundles):
                    j = g*bundles + k
                    due = start + j*BODY_BYTES*8000//rate
                    remaining = due-clock()
                    if remaining > 0:
                        time.sleep(remaining/1e9)
                    block = []
                    for seq in range(j*8, j*8+8):
                        frame = articles.frame(seq)
                        article = articles.header(seq) + articles.body(seq) + b"\0"
                        t = clock()
                        store.write(fd, at, frame, article)
                        writes.append(clock()-t)
                        length = 24 + len(article)
                        block.append((g, at, length, seq))
                        at += length
                        stored += length
                    now = clock()
                    lag.append(max(0, now-due-BODY_BYTES*8000//rate))
                    refs[g].extend(block)
                    queues[0].put((block, now))
                    lagged.append((block, now))
                    if len(lagged) > 8:
                        queues[1].put(lagged.popleft())
                    if prev and k == 0:
                        if mode == "append":
                            check(not (store.path / str(old_g)).exists(), "old file visible")
                        else:
                            h = os.pread(fd, 216, old_at)[24:]
                            check(block[7][1] == old_at and
                                  h == articles.header(block[7][3]) != articles.header(old_seq),
                                  "replacement identity")
                        check(store.live[slot] is not prev and store.live[slot][0] != old_g,
                              "stale prefix accepted")
                        held += 1
                        for token in refs[g-slots]:
                            check(store.live[token[0] % slots][0] != token[0], "stale token")
                            stale += 1
                if not buffered:
                    flush(fd)
            while lagged:
                queues[1].put(lagged.popleft())
        finally:
            for q in queues:
                q.put(None)
        verified = [fan.result() for fan in fans]
        drained = clock()
        if buffered:
            for fd in sorted({fd for _, fd in store.live}):
                flush(fd)
        stop = clock()
        end = resource.getrusage(resource.RUSAGE_SELF)

    after = snapshot(pool, device)
    waits = {key: value-waits[key] for key, value in tx_waits().items()}
    check(held == segments-slots and stale == held*bundles*8, "expiry accounting")
    check(stored == total + expected*217, "store accounting")
    audit = store.reopen(articles, refs, bundles*8)
    elapsed = (stop-start)/1e9
    cpu = [round(1e3*s/(8*total/1e9), 4) for s in (
        end.ru_utime-usage.ru_utime, end.ru_stime-usage.ru_stime)]
    assert syncs
    log("RESULT", mode=mode, rep=rep, slots=slots, segments=segments, target=rate,
        payload=total, stored=stored, seconds=elapsed, Mbps=round(8*total*1000/(stop-start), 4),
        drainMbps=round(8*total*1000/(drained-start), 4), cpu_ms_per_Gbit=cpu, fans=verified,
        held=held, rejected=stale, reopen=audit, write_ms=samples(writes), late_ms=samples(lag),
        rotation_ms=samples(rotations), start_ns=start, drain_ns=drained, stop_ns=stop,
        tx_waits=waits, sync_ns=syncs, sum_sync_ms=round(sum(b-a for a, b in syncs)/1e6, 4))
    emit_counters(before, after)


def main():
    mode, pool = sys.argv[1:]
    check(__debug__ and os.geteuid() != 0 and Path.cwd() == ROOT / "data"
          and ROOT.stat().st_uid == 0 and re.fullmatch(r"cz-[0-9a-f-]{36}-f", ROOT.name),
          "use run.sh on a scratch dataset")
    if mode == "expiry":
        subprocess.run([sys.executable, "-I", "-B", "-u", ROOT / "expiry.py"], check=True)
        return
    check(mode in ("sync", "buffered", "focus", "probe", "probe-full", "late", "files", "smoke"), "invalid series")
    if os.environ.get("PRIME") == "1":
        check(mode in ("probe", "probe-full", "late"), "PRIME is for the probes")
        prime()
    if mode == "late":
        late(pool)
        log("PASS", mode=mode, runs=1)
        return
    articles = Articles()
    modes = ["append", "ring", "zvol"]
    runs = 0
    if mode in ("probe", "probe-full"):
        # Fresh extent, one final barrier, no reuse.
        extent = 8 if mode == "probe" else 32
        trial(pool, "zvol", 1, articles, buffered=True, segments=extent, slots=extent)
        runs = 1
    elif mode == "files":
        # The two file layouts alone, to compare quotas (FS_QUOTA).
        for name in modes[:2]:
            trial(pool, name, 1, articles, buffered=True)
            runs += 1
    elif mode == "smoke":
        for name in modes:
            for buffered in (False, True):
                trial(pool, name, 1, articles, buffered=buffered, segments=8, slots=4, bundles=6)
                runs += 1
    else:
        time.sleep(3)
        order = ["zvol"] if mode == "focus" else modes
        for rep in (1, 2, 3):
            for name in order:
                trial(pool, name, rep, articles, buffered=mode != "sync")
                runs += 1
                time.sleep(1)
            order = order[1:] + order[:1]
        if mode != "sync" or os.environ.get("OVERDRIVE") == "1":
            for name in reversed(modes):
                if mode == "sync":
                    trial(pool, name, 4, articles, buffered=False, rate=2000)
                else:
                    trial(pool, name, 4, articles, buffered=True, slots=32)
                runs += 1
                time.sleep(1)
        time.sleep(3)
    if mode in ("smoke", "buffered"):
        for medium in ("ring", "zvol"):
            subprocess.run([sys.executable, "-I", "-B", "-u", ROOT / "generation.py",
                            "control", medium, "init"], check=True, timeout=90)
    log("PASS", mode=mode, runs=runs)


if __name__ == "__main__":
    main()
