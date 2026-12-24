#!/usr/bin/env python3
"""Shows openzfs/zfs #14548 with a real program: the Diablo news server, 7.0-REL.

usage (as the user news): diablo-zfs-race.py NEWDIR BINDIR [SECONDS]
  NEWDIR  a directory that does not exist yet, on the file system to test
  BINDIR  the dbin directory of a Diablo build

One diablo process per incoming connection appends each article to a spool
file with write(). 32 dnewslink processes send every article on to 4 of 32
receivers; 7.0-REL maps the article read-only from the same, growing file.
This program is both ends: it sends articles whose text follows from their
number, and compares what the receivers get, byte for byte.  Everything runs
on 127.0.0.1.  Exit status: 0 nothing damaged, 1 damaged articles, 2 an error.
"""
import multiprocessing as mp
import os
import re
import signal
import socket
import subprocess
import sys
import threading
import time

PORT = int(os.environ.get('PORT', 22100))     # and the 32 ports after it
SENDERS, LINKS, COPIES = 16, 32, 4
RATE = 18e6                                   # bytes/s in, all senders
SIZES = (20, 40, 70, 110, 160)                # body lines of 78 bytes
LINE = b''.join(bytes([97 + i % 26]) for i in range(76)) + b'\r\n'
DATE = time.strftime('%a, %d %b %Y %H:%M:%S GMT', time.gmtime()).encode()


def article(k, n):
    mid = b'<race.%d.%d@source.invalid>' % (k, n)
    return mid, (b'Path: source.invalid!not-for-mail\r\nFrom: Test <test@source.invalid>\r\n'
                 b'Newsgroups: lab.test\r\nSubject: test\r\nDate: ' + DATE +
                 b'\r\nMessage-ID: ' + mid + b'\r\n\r\n' + LINE * SIZES[(n * 7 + k) % 5] + b'.\r\n')


def receiver(listener, results):
    """One news server that takes everything; compares each article."""
    lock = threading.Lock()

    def serve(s):
        f = s.makefile('rb', 1 << 20)
        s.sendall(b'200 receiver\r\n')
        while line := f.readline():
            word = line.split()
            cmd = word[0].upper()
            if cmd == b'MODE':
                s.sendall(b'203 ok\r\n')
            elif cmd == b'CHECK':
                s.sendall(b'238 ' + word[1] + b'\r\n')
            elif cmd == b'TAKETHIS':
                k, n = map(int, re.match(rb'<race\.(\d+)\.(\d+)@', word[1]).groups())
                want = article(k, n)[1].partition(b'\r\n')[2]     # diablo adds to the Path line
                got = f.readline()
                ok = False
                if got.startswith(b'Path: ') and got.endswith(b'\r\n'):
                    rest = f.read(len(want))
                    ok = rest == want
                    got += rest
                while not ok and not got.endswith(b'\r\n.\r\n'):
                    more = f.readline()
                    if not more:
                        return
                    got += more
                s.sendall(b'239 ' + word[1] + b'\r\n')
                with lock:
                    results.put(None if ok else (word[1].decode(), len(got), got.count(b'\0'),
                                                 got.find(b'\0')))
            elif cmd == b'QUIT':
                s.sendall(b'205 bye\r\n')
                return
            else:
                s.sendall(b'500 what\r\n')

    while True:
        s, _ = listener.accept()
        threading.Thread(target=serve, args=(s,), daemon=True).start()


def sender(k, seconds, out):
    s = socket.create_connection(('127.0.0.1', PORT), 20)
    s.settimeout(60)
    f = s.makefile('rb')
    f.readline()
    s.sendall(b'MODE STREAM\r\n')
    if not f.readline().startswith(b'203'):
        raise SystemExit('diablo does not stream')
    n = taken = size = 0
    start = time.monotonic()
    while time.monotonic() < start + seconds:
        time.sleep(max(0, start + size * SENDERS / RATE - time.monotonic()))
        batch = [article(k, n + i) for i in range(16)]
        s.sendall(b''.join(b'TAKETHIS ' + m + b'\r\n' + a for m, a in batch))
        for _, a in batch:
            taken += f.readline().startswith(b'239')
            size += len(a)
        n += 16
    s.sendall(b'QUIT\r\n')
    out.put((taken, size))


def write_config(d):
    for x in ('spool/news', 'feeds', 'log', 'run', 'dqueue'):
        os.makedirs(f'{d}/{x}')
    with open(f'{d}/diablo.config', 'w') as f:
        f.write(f'version 2.0\npath_home {d}\npath_generallog %s/general.log\nactive off\n'
                'remember 7\nfeedermaxacceptage 0\nfeedermaxartsize 2m\nmaxconnect 64\nhsize 4m\n'
                'feederrtstats none\nfeederlogfrequency 0\nwireformat on\nfeederarttypes off\n'
                'feederbuffersize 1m\n')
    with open(f'{d}/dspool.ctl', 'w') as f:
        f.write('spool 00\n minfree 2g\nend\nmetaspool trad\n spool 00\nend\nexpire * trad\n')
    with open(f'{d}/dnewsfeeds', 'w') as f:
        f.write('label GLOBAL\nend\nlabel inputs\n inhost 127.0.0.1\n alias source.invalid\nend\n')
        m = LINKS // COPIES
        for i in range(LINKS):
            f.write(f'label out{i}\n hostname 127.0.0.1\n alias receiver{i}.invalid\n'
                    f' addgroup lab.test\n realtime notify\n hashfeed {i % m + 1}/{m}\nend\n')


def main():
    if len(sys.argv) not in (3, 4):
        print(__doc__)
        return 2
    d, bins = map(os.path.abspath, sys.argv[1:3])
    seconds = int(sys.argv[3]) if len(sys.argv) == 4 else 60
    write_config(d)
    os.chdir(d)
    env = dict(os.environ, DIABLO_CONFIG_PATH=f'{d}/diablo.config')
    results, out = mp.SimpleQueue(), mp.Queue()
    count = [0, 0]                            # copies, damaged
    examples = []

    def collect():
        while True:
            r = results.get()
            count[0] += 1
            if r:
                count[1] += 1
                examples.append(r)

    procs = [mp.Process(target=receiver, daemon=True,
                        args=(socket.create_server(('127.0.0.1', PORT + 1 + i), backlog=64), results))
             for i in range(LINKS)]
    senders = [mp.Process(target=sender, args=(k, seconds, out)) for k in range(SENDERS)]
    for p in procs:
        p.start()
    threading.Thread(target=collect, daemon=True).start()
    subprocess.run([f'{bins}/diablo', '-p', 'lab.invalid', '-h', 'lab.invalid',
                    '-P', f'127.0.0.1:{PORT}', 'server'], env=env, check=True, timeout=20)
    time.sleep(1)
    with open('log/diablo.pid') as f:
        master = int(f.read())
    links = []
    try:
        for i in range(LINKS):
            links.append(subprocess.Popen(
                [f'{bins}/dnewslink', '-b', f'out{i}', '-h', '127.0.0.1', '-P', str(PORT + 1 + i),
                 '-r', '-o', f'out{i}', '-c', '1000000', '-t', '60', '-w', '1'],
                env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL))
        time.sleep(1)
        for p in senders:
            p.start()
        sent = [out.get(timeout=seconds + 90) for _ in senders]
        taken = sum(s[0] for s in sent)
        limit = time.monotonic() + 120
        while count[0] < taken * COPIES and time.monotonic() < limit:
            time.sleep(0.5)
    finally:
        for p in links:
            p.terminate()
        for p in links:
            p.wait()
        os.kill(master, signal.SIGTERM)
        for p in procs:
            p.terminate()
    print(f'{taken} articles stored ({sum(s[1] for s in sent) / 1e9:.1f} GB), {count[0]} of '
          f'{taken * COPIES} copies received, {count[1]} damaged '
          f'({len(set(e[0] for e in examples))} articles)')
    for mid, size, zeros, first in examples[:4]:
        print(f'  {mid}: {size} bytes, {zeros} of them zero, the first at {first}')
    if count[0] < taken * COPIES:
        print('  not every copy arrived')
        return 1 if count[1] else 2
    return 1 if count[1] else 0


if __name__ == '__main__':
    sys.exit(main())
