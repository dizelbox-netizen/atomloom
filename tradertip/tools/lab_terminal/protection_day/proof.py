"""Retain the actual protobuf request and reply of an offline day-order fixture."""
from pathlib import Path
import sys,subprocess,json,tempfile,runpy,shutil,os,signal,gzip
HERE=Path(__file__).resolve().parent
fee=runpy.run_path(str(HERE.parent/'protection_fee/proof.py'))
stage,prev,q,ensure=(fee[k] for k in ('stage','prev','q','ensure'))
EV=stage.ROOT/'docs/ui-audit/evidence'
OLD=json.loads((EV/'protection-fee-2026-12-20/checks.json').read_bytes())
PACKAGES=('broker','reconciliation')


def generate(src):
    native=(src/'internal/broker/sandbox_day_orders.go').read_text()
    request=native[native.index('filters :='):native.index('res, err := brokerRead')]
    decode=native[native.index('encode := proto.MarshalOptions'):native.rindex('}')]
    f=(HERE/'restore.go.in').read_text()
    ensure(f.count('// REQUEST_FROM_RELEASE')==f.count('// DECODE_FROM_RELEASE')==1,'template')
    f=f.replace('// REQUEST_FROM_RELEASE',request).replace('// DECODE_FROM_RELEASE',decode)
    data={'broker/day_restore.go':f,'broker/day_restore_test.go':(HERE/'capture_test.go.in').read_text()}
    return {k:subprocess.check_output(['gofmt'],input=v.encode()) for k,v in data.items()}


def build(root,env,package,name):
    ensure(shutil.disk_usage(root).free>4.32*2**30,'disk reserve')
    compile=prev['reader'].compile_offline
    src=root/'base/source'
    unit='./internal/'+package
    exe=root/(package+'.'+name)
    compile(src,['vet','-p','2','-mod=readonly',unit],env)
    compile(src,['test','-c','-race','-trimpath','-ldflags=-s -w','-p','2','-mod=readonly','-o',str(exe),unit],env)
    return exe


def execute(binary,tmp,pattern):
    policy=f'(version 1)(allow default)(deny network*)(deny file-write* (require-not (subpath "{tmp}")))'
    env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=str(tmp),GORACE='atexit_sleep_ms=0')
    p=subprocess.run(['/usr/bin/sandbox-exec','-p',policy,str(binary),'-test.run='+pattern,'-test.v','-test.timeout=2m'],
                      cwd=tmp,env=env,text=True,capture_output=True,timeout=140)
    log=p.stdout+p.stderr
    if p.returncode or any(w in log for w in ('--- FAIL:', '--- SKIP:', 'DATA RACE','panic:')):
        print([s.strip()[:140] for s in log.splitlines() if 'day_restore_test.go:' in s or 'partial_fee_review_test.go:' in s or
               s.startswith(('panic:','sandbox-exec:','--- FAIL:','WARNING: DATA RACE'))][:7],flush=True)
        raise ValueError('offline test failure')
    return log

def fee_inputs():
    original={}
    for name,path in fee['MODULES'].items():
        original['reconciliation/'+name]=stage.checked(fee['HERE']/path,OLD['modules']['internal/reconciliation/'+name])
    s=original['reconciliation/partial_fee_review_test.go'].decode()
    s=s.replace('func TestPartialFeeReview(', 'func TestRetainedFeeReview(')
    s=s.replace('import (','import (\n "google.golang.org/protobuf/proto"\n "tradertip/internal/researchstore"')
    i=s.index('for _, kind := range')
    j=s.index('t.Run(path+',i)
    s=s[:i]+'for _, kind:=range []string{"ok","appended","changedPin","otherRequest","otherPair","cancelled","reprice","differentStage","noStages","differentFee"}{\n'+s[j:]
    i=s.index('fee := val(observed)')
    j=s.index('if !r.ReadOnly',i)
    s=s[:i]+'ctx:=context.Background()\n'+(HERE/'inspect_test_fragment.go.in').read_text()+'\n'+s[j:]
    s=s.replace('day.ResponseSHA256','researchstore.Hash(accepted.Response)').replace('feeReview %s','retainedFee %s')
    original['reconciliation/retained_review.go']=(HERE/'inspect.go.in').read_bytes()
    original['reconciliation/retained_review_test.go']=subprocess.check_output(['gofmt'],input=s.encode())
    return original


def environment(root):
    return q['co']['candidate']['build_environment'](root,dict(prev['reader'].audit.baseline.ENV,
           CGO_ENABLED='1',GOENV='off',GOAUTH='off',GOWORK='off',GOPROXY='off',GOTOOLCHAIN='local'))


def modules(src):
    return {'internal/'+k:data for k,data in {**generate(src),**fee_inputs()}.items()}


def install(src,inputs):
    for k,data in inputs.items():
        with (src/k).open('xb') as f:
            f.write(data)


def check_sources(src,inputs):
    files=prev['inventory'](src)
    extra={k:stage.digest(data) for k,data in inputs.items()}
    ensure(all(files.pop(k)==d for k,d in extra.items()) and q['source_id'](files)==stage.SOURCE,'unverified tree')
    return extra


def confirm(rows):
    orig=rows['baseline']
    ensure(len(orig['broker'])==13 and sorted(orig['reconciliation'])==sorted(OLD['baseline']),'native suite')
    broker=['TestRetainedDay']
    fee_cases=['TestRetainedFeeReview']
    for path in ('peak','rebound'):
        prefix='TestRetainedDay/'+path
        broker.append(prefix)
        broker.extend(prefix+'/'+c for c in ('request reply filter unknown account ticker lot instrument client number limit '
                  'qty yesterday early truncated duplicate foreign alias unfilled noFee wrongSide wrongType stages wrongPrice missing cancelled').split())
        fee_cases.extend('TestRetainedFeeReview/'+path+'_'+c for c in
                         'ok appended changedPin otherRequest otherPair cancelled reprice differentStage noStages differentFee'.split())
    ensure(rows['tests']['broker']==sorted(orig['broker']+broker) and
           rows['tests']['reconciliation']==sorted(orig['reconciliation']+OLD['tests']+fee_cases),'coverage')
    ensure(rows['results']==OLD['results'] and fee['join'](rows['results'])==OLD['cases'],'fee comparison')
    ensure(rows['readOnly'] and not rows['installed'] and not rows['mayClearHolds'] and not rows['executionAuthorized'],'scope')


def verify(root):
    src=root/'base/source'
    hashes=check_sources(src,modules(src))
    baseline={}
    patterns={'broker':'^TestSandboxDayOrders','reconciliation':'^Test'}
    with tempfile.TemporaryDirectory(dir=root,prefix='orig-') as tmp:
        for package in PACKAGES:
            baseline[package]=sorted(prev['passes'](execute(root/(package+'.orig'),Path(tmp),patterns[package])))
    ensure(not Path(tmp).exists(),'baseline cleanup')
    def run():
        data={}
        with tempfile.TemporaryDirectory(dir=root,prefix='record-') as tmp:
            work=Path(tmp)
            test=execute(root/'broker.probe',work,'^Test(RetainedDay|SandboxDayOrders)')
            inputs={f.name:f.read_bytes() for f in work.glob('*.pair.json')}
            ensure(set(inputs)=={'peak.pair.json','rebound.pair.json'},'missing pair')
            log=execute(root/'reconciliation.probe',work,patterns['reconciliation'])
            ensure(inputs=={f.name:f.read_bytes() for f in work.glob('*.pair.json')},'rewritten pair')
            tests={k:sorted(prev['passes'](l)) for k,l in [('broker',test),('reconciliation',log)]}
            for line in log.splitlines():
                if line.startswith('retainedFee '):
                    _,path,recorded,observed,difference,notional,cash=line.split()
                    ensure(path not in data,'repeated review')
                    data[path]=dict(recorded=recorded,observed=observed,difference=difference,notional=notional,cash=cash)
        ensure(not Path(tmp).exists(),'fixture cleanup')
        report=dict(source=stage.SOURCE,archive=stage.SOURCE_ARCHIVE,modules=hashes,tests=tests,baseline=baseline,
                    results=data,pairs={k:stage.digest(v) for k,v in sorted(inputs.items())},
                    readOnly=True,mayClearHolds=False,executionAuthorized=False,installed=False,race=True,vet=True)
        confirm(report)
        return report,inputs
    report,pairs=run()
    ensure(run()==(report,pairs),'repeated capture differs')
    ensure(check_sources(src,modules(src))==hashes,'mutated sources')
    return report,pairs


def save(dest,report,pairs):
    prev['write'](dest/'checks.json',report)
    for name,data in pairs.items():
        with (dest/name).open('xb') as f:
            f.write(data)


def main(dest):
    for sig in (signal.SIGHUP,signal.SIGTERM):
        signal.signal(sig,q['co']['candidate']['proof']['PREVIOUS']['PREVIOUS']['interrupt'])
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-day-') as tmp:
        root=Path(tmp)
        ensure(shutil.disk_usage(root).free>6*2**30,'disk reserve')
        env=environment(root)
        src=stage.stage(root/'base')
        ensure(q['source_id'](prev['inventory'](src))==stage.SOURCE,'original')
        for pkg in PACKAGES:
            build(root,env,pkg,'orig')
        install(src,modules(src))
        for pkg in PACKAGES:
            build(root,env,pkg,'probe')
        report,pairs=verify(root)
    ensure(not Path(tmp).exists(),'build cleanup')
    save(dest,report,pairs)


if __name__=='__main__':
    main(Path(sys.argv[1]))
