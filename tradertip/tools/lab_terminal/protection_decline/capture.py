"""Stream one completed minute at a time to the pinned r807 policy code."""
from pathlib import Path
import gzip, json, os, time, shutil, signal, subprocess, sys, tempfile

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/'protection_opportunity'))
import opportunity as op
from opportunity import check, series, at, D, M, ensure
EV=op.DOC.parent
DOC=EV/'protection-decline-2026-12-20'
from tools.lab_terminal.storage import stage
from tools.clean_build import build_environment

def interrupt(sig, frame):
    raise SystemExit(128+sig)
PROTOCOL='885d5ba125d6af8bd04b28e9090dd10acd8bca361e9f10a16a72437d8130f76c'
FIXED='62035cc5c18eb92857607cd3897ba50ba2b4bd6497b3e001af5a4bf565b8b91a'
WEAK='4bd9a80e7b278b01d3a807e8ebb7d21432e9146f84c1d5b76251c917fa57eb4a'


def inputs():
    stage.checked(DOC/'PROTOCOL.md',PROTOCOL)
    stage.checked(HERE.parent/'proactive_week/persistent.go.in',FIXED)
    stage.checked(HERE.parent/'protection_weak/study.py',WEAK)
    trades=check.audit.read('trades.json')['cases']
    bars,clocks=series(op.DOC)
    ensure(len(bars)==len(trades)==20 and sum(map(len,bars))==3931,'cohort')
    return trades,bars,clocks


def frames():
    trades,bars,clocks=inputs()
    for method in ('last','bid'):
        for scope in ('full','overlap'):
            for t,seq,c in zip(trades,bars,clocks,strict=True):
                indices=list(range(len(seq))) if scope=='full' else c['overlap']
                ensure(indices and indices==sorted(set(indices)) and t['index']==c['index'],'indices')
                rows=[]
                for i in indices:
                    end,high,close,_=seq[i]
                    rows.append(dict(New=i==indices[0],Opened=t['opened'],At=end,Qty=t['qty'],
                                     Paid=float(t['paid']),Tick=float(t['tick']),High=float(high),
                                     Close=float(close),FromBid=method=='bid'))
                yield method,scope,t['index'],indices,rows


def build(root):
    ensure(shutil.disk_usage(root).free>6*2**30,'disk reserve')
    src=stage.stage(root/'r807')
    files={p.relative_to(src).as_posix():stage.digest(p.read_bytes()) for p in src.rglob('*') if p.is_file()}
    ensure(stage.digest((json.dumps(files,sort_keys=True,indent=2)+'\n').encode())==stage.SOURCE,'source mismatch')
    env=build_environment(root,dict(check.audit.baseline.ENV,CGO_ENABLED='1',
        GOENV='off',GOAUTH='off',GOWORK='off',GOPROXY='off',GOTOOLCHAIN='local'))
    worker=src/'cmd'/'decline'
    worker.mkdir()
    (worker/'main.go').write_bytes((HERE/'stream.go.in').read_bytes())
    (src/'internal/proactive/rescue/persistent.go').write_bytes(stage.checked(HERE.parent/'proactive_week/persistent.go.in',FIXED))
    def compile(*args):
        end=time.monotonic()+600
        with subprocess.Popen(['go',*args],cwd=src,env=env,start_new_session=True) as p:
            try:
                while p.poll() is None:
                    ensure(time.monotonic()<end and shutil.disk_usage(root).free>4.16*2**30,'time or disk reserve')
                    time.sleep(.25)
            except BaseException:
                try:
                    os.killpg(p.pid,signal.SIGTERM)
                except ProcessLookupError:
                    pass
                raise
            ensure(p.returncode==0,'build failed')
    compile('vet','-p','2','-mod=readonly','./cmd/decline')
    program=root/'decline'
    compile('build','-p','2','-race','-trimpath','-buildvcs=false','-mod=readonly','-o',str(program),'./cmd/decline')
    tests={}
    for package in ('rescue','profitlock'):
        test=root/(package+'.test')
        compile('test','-p','2','-c','-race','-trimpath','-mod=readonly','-o',str(test),'./internal/proactive/'+package)
        p=subprocess.run(['/usr/bin/sandbox-exec','-p','(version 1)(allow default)(deny network*)(deny file-write*)',
            str(test),'-test.run=^Test','-test.v'],cwd=root,capture_output=True,text=True,timeout=90,
            env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=str(root),GORACE='atexit_sleep_ms=0'))
        ensure(p.returncode==0 and not any(x in p.stderr+p.stdout for x in ('--- SKIP','--- FAIL','DATA RACE')),'test failure')
        tests[package]=p.stdout.count('--- PASS: Test')
        ensure(tests[package]>0,'missing tests')
    return program,tests


def run(program,points):
    body=b''.join(json.dumps(row,separators=(',',':')).encode()+b'\n' for row in points)
    p=subprocess.run(['/usr/bin/sandbox-exec','-p','(version 1)(allow default)(deny network*)(deny file-write*)',str(program)],
        input=body,capture_output=True,timeout=70,cwd=program.parent,
        env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=str(program.parent),GORACE='atexit_sleep_ms=0'))
    ensure(p.returncode==0 and not p.stderr,'offline run failed')
    rows=list(map(json.loads,p.stdout.splitlines()))
    ensure(len(rows)==len(points),'unmatched samples')
    return rows


def capture(dest):
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-early-signals-') as folder:
        root=Path(folder)
        program,tests=build(root)
        groups=list(frames())
        flat=[r for *_,batch in groups for r in batch]
        rows=run(program,flat)
        ensure(rows==run(program,flat),'nondeterministic signal')
        # Truncate every input at two different points and change group order.
        for denom in (2,3):
            pos=0
            batches=[]
            for *_,batch in groups:
                n=max(len(batch)//denom,1)
                batches.append((batch[:n],rows[pos:pos+n]))
                pos+=len(batch)
            observed=run(program,[b for seq,_ in reversed(batches) for b in seq])
            ensure(observed==[b for _,expected in reversed(batches) for b in expected],'lookahead or position leak')
        record=dict(source=stage.SOURCE,protocol=PROTOCOL,tests=tests,program=stage.digest(program.read_bytes()),points=rows)
    ensure(not Path(folder).exists(),'cache not removed')
    raw=json.dumps(record,separators=(',',':'),sort_keys=True).encode()
    with (dest/'trace.json.gz').open('xb') as f:
        f.write(gzip.compress(raw,mtime=0))
    print('Минут для двух способов расчёта и двух наборов наблюдений',len(rows),'тесты',tests,'каталог удалён.')


if __name__=='__main__':
    for sig in (signal.SIGHUP,signal.SIGTERM):
        signal.signal(sig,interrupt)
    capture(Path(sys.argv[1]))
