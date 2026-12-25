import os,subprocess as sp,sys,time,signal,contextlib
from pathlib import Path
from email.utils import formatdate
b=Path.cwd()
assert os.geteuid()!=0
# Synthetic wire fixtures, matching the mixed byte total. No source corpus staged here.
(b/'wire').mkdir(exist_ok=True)
for i in range(100):
    n=792985 if i==63 else 791568+(i<67)
    body=(bytes([65+i%26])*126+b'\r\n')*(n//128-1)+b'x'*(n%128+126)+b'\r\n'
    assert len(body)==n
    head=f'Path: source.invalid!not-for-mail\r\nFrom: test <test@test.invalid>\r\nSubject: transit control {i}\r\nNewsgroups: bench.test\r\nDate: {formatdate(usegmt=True)}\r\nMessage-ID: <{i}@test.invalid>\r\nLines: {n//128}\r\n\r\n'
    (b/'wire'/f'{i:03}.wire').write_bytes(head.encode()+body)
os.environ.update(BIN=str(b),DBIN=str(b/'EC'),DBUF='128k',DIABLO_BENCH_ARTICLE_4M='1',PUGLEAF_E2E_HOST='newsdeef.eu',PUGLEAF_E2E_ADDR='127.0.0.1:11119',PUGLEAF_TEST_DEADLINE='120s',BENCH_SERVER=str(b/'pug'),DIRECT='1',SENDFILE='3',MIXED='1',WARM='400',TOTAL='10000',VERIFY_K='64',CASES='0',OV='0',REPLICAS='2',CONNS='11',OUT='11',SLOTS='16',MIB='1',DURATION='4',PURE='1',SHARED='1',SPLIT='0',OH_CAPACITY='1',OH_FUNCTIONAL='1',RELAY_CG='/sys/fs/cgroup',DRIVER_CG='/sys/fs/cgroup')
import struct,json
screen=os.getenv("DO_SCREEN")=="1"
os.environ.update(DIABLO_BENCH_REFILL="32k",OH_OPT="hvucerajfymlb")
if screen:
    os.environ.update(DURATION="60",TOTAL="100000")
factor=10 if screen else 1
# The unequal shard periods catch use of the other pack, skipped rows, and
# restarting at a round boundary. Expected sizes come from the writer here.
sizes=[[],[]]
packs=b/'pack'
packs.mkdir(exist_ok=True)
for side,records in enumerate([37,43]):
    with (packs/f'{side}.pack').open('wb') as out:
        for i in range(records):
            n=186000+side*113+i*1193+(3600000 if i==0 else 950000 if i==8 else 0)
            body=(bytes([65+i%26])*126+b'\r\n')*(n//128-1)+b'x'*(n%128+126)+b'\r\n'
            assert len(body)==n
            sizes[side].append(n)
            head=f'Path: source.invalid!not-for-mail\r\nFrom: test <test@test.invalid>\r\nSubject: pack {i}\r\nNewsgroups: bench.test\r\nDate: {formatdate(usegmt=True)}\r\nMessage-ID: <pack-{side}-{i}@test.invalid>\r\nLines: {n//128}\r\n\r\n'
            raw=head.encode()+body
            out.write(struct.pack('>I',len(raw))+raw+b'.\r\n')
def expected(side,packed,rounds):
    assert packed
    return sum(sizes[side][i%len(sizes[side])] for i in range(9999*rounds*factor))+rounds*2048*factor
def negative():
    bad=b/'bad'
    bad.mkdir()
    with (packs/'0.pack').open('rb') as src:
        head=src.read(4)
        one=head+src.read(int.from_bytes(head,'big')+3)
    for data,why in [(one[:-1],"invalid corpus record size"), (one[:-1]+b'!',"missing corpus trailer"), (one+b'!',"short corpus record")]:
        (bad/'0.pack').write_bytes(data)
        q=sp.run([b/'compact','-test.run','^TestWindows65536$','-test.count=1'],cwd=bad,env=dict(os.environ,OH_CORPUS=str(bad),SHARD='0',APP='D',TMPDIR=str(bad)),timeout=15,stdout=sp.PIPE,stderr=sp.STDOUT)
        assert q.returncode!=0 and why.encode() in q.stdout, q.stdout[-320:]
        print("REJECT",why)
if sys.argv[1]=='D':negative()
for trial in sys.argv[1:]:
    app=trial[0]
    packed=trial.endswith("pack")
    small=int(app=="D")
    coalesce=int("base" not in trial)
    quantum=128 if screen else 32
    os.environ.update(OH_COALESCE=str(coalesce),OH_QUANTUM=str(quantum),OH_PEEK_K="384" if app=="D" else "0")
    os.environ.update(OH_SMALL_STATUS=str(small),OH_LINES64="1" if app=="D" else "0")
    peers=int(trial[1])
    opened=peers*50
    lanes=11 if app=='P' else 16
    outputs=11 if app=="P" else opened
    tx=0
    os.environ.update(OH_PEERS=str(peers),OH_LANES=str(lanes),OH_JOIN=str(int(app=="D")),OH_TAIL="1",OH_TX_K="0",CONNS=str(opened),OUT=str(outputs),SLOTS=("16" if app=="P" else "24"),DIABLO_BENCH_REFILL="16k",OH_OPT="hvucerajfymlbtz")
    os.environ["OH_CORPUS"]=str(packs) if packed else ""
    run=b/trial
    run.mkdir()
    sock=run/'h.sock'
    os.environ.update(APP=app,LAYOUT=app,PAIR=str(run),HIST_SOCKET=str(sock))
    procs=[]
    def spawn(name,cmd,**env):
        with (run/name).open('wb') as out:
            p=sp.Popen(cmd,cwd=run,env=dict(os.environ,**env),stdout=out,stderr=sp.STDOUT,start_new_session=True)
            procs.append(p)
            return p
    try:
        h=spawn('service',[b/'history','screen' if screen else 'capsmoke'])
        deadline=time.monotonic()+(375 if screen else 220)
        while not sock.exists():
            assert time.monotonic()<deadline and h.poll() is None
            time.sleep(.02)
        for i in ['0','1']:
            (run/i).mkdir()
            spawn('driver'+i,[b/'compact','-test.run','^TestWindows65536$','-test.v',('-test.timeout=300s' if screen else '-test.timeout=210s'),'-test.count=1'],SHARD=i,TMPDIR=str(run/i),DIABLO_BENCH_SPLICE='1',DIABLO_BENCH_SPAN_DIR=str(run/i),PUG_SPAN='peek',PUG_READER='4',PUG_BLOCK='800',PUG_SPAN_LOG=str(run/i/'span'))
        peaks=[0,0,0]
        nextsample=0
        while any(p.poll() is None for p in procs):
            if time.monotonic()>=nextsample:
                nextsample=time.monotonic()+.5
                tasks=processes=maxfd=0
                sessions={p.pid for p in procs}
                records={}
                for stat in Path('/proc').glob('[0-9]*/stat'):
                    try:
                        fields=stat.read_text().rsplit(')',1)[1].split()
                        records[int(stat.parent.name)]=(int(fields[1]),int(fields[17]))
                    except (OSError,ValueError,IndexError):
                        pass
                # Include daemonized children of the per-trial subreaper.
                while True:
                    children={pid for pid,(parent,_) in records.items() if parent in sessions}
                    if children<=sessions: break
                    sessions.update(children)
                for pid in sessions:
                    if pid in records:
                        tasks+=records[pid][1]
                        processes+=1
                        try:
                            maxfd=max(maxfd,len(list(Path(f'/proc/{pid}/fd').iterdir())))
                        except OSError:
                            pass
                peaks=[max(x,y) for x,y in zip(peaks,[tasks,processes,maxfd])]
            assert all(p.poll() in (None,0) for p in procs),[p.poll() for p in procs]
            assert time.monotonic()<deadline
            time.sleep(.1)
        print("GUEST_SAMPLE",trial,*peaks)
        assert all(p.returncode==0 for p in procs)
        assert 'HISTORY_OK' in (run/'service').read_text()
        for i in ["0","1"]:
            paths=[x for x in (run/i).glob("dspan.*" if app=="D" else "span") if not x.name.endswith(".tmp")]
            assert len(paths)==(opened if app=="D" else 1),paths
            if app=="D":
                multi=sum(int(x.read_text().splitlines()[1].split()[1]) for x in paths)
                pstats=[[int(v) for v in x.read_text().splitlines()[4].split()[1:]] for x in paths]
                assert all(len(q)==6 and q[0]==small and q[1]>0 and q[2]==(min(8192,q[1]) if small else q[1]) for q in pstats)
                print("PIPES_OK",trial,i,*[sum(values) for values in zip(*pstats)])
                print("MULTI",i,multi)
                assert multi>0
                merged=sum(int(x.read_text().splitlines()[2].split()[1]) for x in paths)
                print("COUPLED",trial,i,merged)
                assert (merged>0)==(os.getenv("OH_JOIN")=="1")
            for path in paths:
                fields=path.read_text().splitlines()[0].split()
                if path == paths[0]: print(app,i,path.name,*fields)
                assert fields[0]=="SPAN" and int(fields[1])>0 and int(fields[2])>0
            log=(run/("driver"+i)).read_text()
            assert "WHOLE " in log and "PASS" in log
            report=json.loads(next(l[6:] for l in log.splitlines() if l.startswith("WHOLE ")))
            if i=='0':rounds=report['rounds']
            assert (1<=rounds<=32 if screen else 3<=rounds<=8) and report['rounds']==rounds and log.count("ROW {")==rounds
            assert report["verified"]==expected(int(i),packed,rounds) and report["text"]==rounds*factor
            for j,line in enumerate(x for x in log.splitlines() if x.startswith("ROW {")):
                row=json.loads(line[4:])
                assert row['round']==j+1 and row['verified']==expected(int(i),packed,j+1)-expected(int(i),packed,j)
                assert row['samples']>=2 and 'anon' in row and 'file' in row
                assert row['streams']==outputs and row['n']==opened
                assert row['providers']==peers and row['quantum']==quantum and row['lanes']==lanes
                count=row['count']
                edge=count*95//100//lanes*lanes
                assigned=[]
                for turn in range(0,count,lanes):
                    for idx in range(min(lanes,count-turn)):
                        sockets=range(idx,opened,lanes)
                        assigned.append(sockets[(idx*5+turn//(lanes*quantum))%len(sockets)])
                assert row['pairedTails']==sum(n!=edge and assigned[n]==assigned[n-lanes] for n in range(lanes,count))
                hits=[0]*opened
                octets=[0]*peers
                lengths=sizes[int(i)]
                for n,conn in enumerate(assigned):
                    hits[conn]+=1
                    seq=j*count+n
                    octets[(73*conn%opened)//50]+=2048 if seq%10000==9999 else lengths[(seq-seq//10000)%len(lengths)]
                assert row['minPerConn']==min(hits)>0 and sum(octets)==row['verified']
                for k,amount in enumerate(octets):
                    wins=sum(hits[c] for c in range(opened) if (73*c%opened)//50==k)
                    prefix="peer"+str(k)
                    assert [row[prefix+t] for t in ('Used','Wins','Dupes','Bytes')]==[50,wins,4*wins,amount]
                print("POOL_OK",trial,i,row['round'],opened,lanes,min(hits),octets)
                assert (row['txBuffer']>0)==(tx>0) and row['sendfileCalls']>=row['count']
                assert all(row[k]>0 for k in ('checkNS','ackNS','decideNS','creditNS','articleNS'))
                print("PHASE_OK",trial,i,row["round"],row['n'],row['streams'],row['pairedTails'],row['txBuffer'],row['sendfileCalls'],row['sendAgain'])
                print("SAMPLE_OK",trial,i,j+1,row['samples'])
                assert row['sourceChecks']==50000*factor and row['sourceDupes']==40000*factor and row['accepted']==10000*factor
            assert report['count']==10000*rounds*factor
            assert ("PACK shard=" if packed else "SEALED 101") in log
            print("BYTE_OK",trial,i,report["verified"])
        summary=(run/"service").read_text()
        assert f'offers={100000*rounds*factor} commits={20000*rounds*factor} dupes={80000*rounds*factor} pending=0 aborted=0 retired={18000*rounds*factor} live={1408000*factor*factor+2000*rounds*factor}' in summary
        assert summary.count('EXPIRE round=')==rounds and summary.count('WINDOW round=')==rounds
        assert f'READBACK records={20000*rounds*factor} bad=0' in summary
        for line in summary.splitlines():
            if line.startswith("WINDOW round="):
                window=dict(x.split('=') for x in line.split()[1:])
                assert (int(window["elapsed_ns"])>=(60000000000 if screen else 4000000000) and int(window["round"])>=(1 if screen else 3))==(int(window["round"])==rounds)
        stats,=[x for x in summary.splitlines() if x.startswith('BURST ')]
        batch=dict(p.split('=') for p in stats.split()[1:])
        widths=[int(n) for n in batch['widths'].split(',')]
        assert len(widths)==8 and sum(widths)==int(batch['calls'])
        assert sum((i+1)*v for i,v in enumerate(widths))==int(batch['items'])==100000*rounds*factor
        assert int(batch['multi'])==sum(widths[1:])>0 and int(batch['single'])==widths[0]
        print('CAPACITY_CHECK',trial,rounds)
        resp,=[v for v in summary.splitlines() if v.startswith("RESPONSES ")]
        assert resp.startswith(f"RESPONSES coalesce={coalesce} paired=")
        paired=int(resp.rsplit('=',1)[1])
        assert (0<paired<=rounds*factor*20000 if coalesce else paired==0)
        print("REPLY_OK",trial,paired,quantum)
        print("SMOKE PASS",trial)
    finally:
        for p in procs:
            if p.poll() is None:
                with contextlib.suppress(ProcessLookupError):os.killpg(p.pid,signal.SIGTERM)
        for p in procs:
            try:p.wait(2)
            except sp.TimeoutExpired:
                with contextlib.suppress(ProcessLookupError):os.killpg(p.pid,signal.SIGKILL)
                p.wait()
        for name in ['service','driver0','driver1','0/f/launch','1/f/launch']:
            f=run/name
            if f.is_file():
                lines=f.read_text(errors='replace').splitlines()
                print(app,name,'\n'.join(x[:850] for x in lines[-18:])[:5100])
