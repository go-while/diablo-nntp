# Adapted from diablo-codex-bench's guest fixture. Called in a private trial only.
import ctypes, os, signal, socket, subprocess as sp, sys, time, contextlib
from pathlib import Path
assert os.geteuid()!=0 and os.environ['APP']=='D'
assert ctypes.CDLL(None).prctl(36,1,0,0,0)==0
if os.getenv('LAYOUT') == 'V':
    # Plane calibration only. This waiting helper forwards zero bytes.
    assert os.environ['CONNS']==os.environ['OUT'] and os.environ['DIRECT']=='1'
    (Path(os.environ['RELAY_CG'])/'cgroup.procs').write_text(str(os.getpid()))
    print(int(sys.argv[1]),flush=True)
    sys.stdin.buffer.read()
    sys.exit(0)
B=Path(os.getenv('DBIN',os.environ['BIN']))
local='127.0.0.1'
def env(d): return dict(os.environ,DIABLO_CONFIG_PATH=str(d/'diablo.config'))
def put(d,f,s): (d/f).write_text(s)
def run(d,cmd,*args,**kw):
    with (d/'launch').open('ab') as log:
        sp.run([B/'wrap',B/cmd,*args],cwd=d,env=env(d),timeout=7,check=True,stdout=log,stderr=log,**kw)
def listen():
    s=socket.socket()
    s.bind((local,0)); s.listen(64); s.settimeout(15)
    return s
def launch(d,cmd):
    with listen() as s:
        port=s.getsockname()[1]
        fd=s.fileno()
        run(d,cmd,'-p',cmd+'.invalid','-h',cmd+'.invalid','-P',f'{local}:{port}',
            '-b',str(fd),*(['server'] if cmd=='diablo' else []),pass_fds=(fd,))
    for _ in range(500):
        if (d/('dhosts.cache' if cmd=='diablo' else 'log/dreaderd.pid')).exists():return port
        time.sleep(.01)
    raise RuntimeError(cmd+' startup')
def cleanup():
    me=os.getpid()
    for i in range(150):
        try:
            while os.waitpid(-1,os.WNOHANG)[0]:pass
        except ChildProcessError:return
        for pid in Path(f'/proc/{me}/task/{me}/children').read_text().split():
            with contextlib.suppress(ProcessLookupError):
                os.kill(int(pid),signal.SIGTERM if i<60 else signal.SIGKILL)
        time.sleep(.01)
    raise RuntimeError('unreaped test children')
def site(d,dirs,conf):
    for sub in ('log','run','dqueue',*dirs): (d/sub).mkdir(parents=True)
    put(d,'diablo.config',f'version 2.0\npath_home {d}\npath_generallog %s/general.log\n'+conf)
def link(d,label,port,opts):
    with (d/'launch').open('ab') as log:
        return sp.Popen([B/'wrap',B/'dnewslink','-b',label,'-h',local,'-P',str(port),'-r','-o',label,
            '-c','1000000','-t','25','-w','1',*opts],env=env(d),cwd=d,stdout=log,stderr=log)

d=Path(os.environ['TMPDIR'])/'f'
no=int(os.environ['OUT'])
site(d,['spool/news','feeds'],'active off\nremember 7\nhsize 4m\nfeederrtstats none\nwireformat on\nfeederbuffersize '+os.getenv('DBUF','1m')+'\nfeederarttypes off\nfeedermaxartsize 11m\nfeedermaxacceptage 0\n')
put(d,'dspool.ctl','spool 00\n minfree 1m\nend\nmetaspool trad\n spool 00\nend\nexpire * trad\n')
pure = os.getenv('PURE')=='1'
if pure:
    assert no==int(os.environ['CONNS']) and os.environ['DIRECT']=='1'
    os.environ['DIABLO_BENCH_PORT']=str(int(sys.argv[1]))
labels=[] if pure else [f'out{i}' for i in range(no)]
feeds='label GLOBAL\nend\nlabel peer\n inhost 127.0.0.2\n alias source.invalid\n addgroup *\nend\n'
for i,l in enumerate(labels):
    feeds+=f'label {l}\n hostname 127.0.0.1\n alias {l}.invalid\n addgroup *\n realtime notify\n'
    if no>1: feeds+=f' hashfeed {i+1}/{no}\n'
    feeds+='end\n'
put(d,'dnewsfeeds',feeds)
try:
    port=launch(d,'diablo')
    procs=[link(d,l,int(sys.argv[1]),['-I'] if os.environ['DIRECT']=='1' else []) for l in labels]
    print(port,flush=True)
    sys.stdin.buffer.read()
    assert all(p.poll() is None for p in procs), 'link stopped'
finally:
    cleanup()


