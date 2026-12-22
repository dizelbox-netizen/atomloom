"""Observe order and portfolio skew across rotation and rollback. Offline fixtures only."""
from pathlib import Path
from concurrent.futures import ThreadPoolExecutor
import sys,shutil,signal,tempfile,subprocess,json,runpy,os
HERE=Path(__file__).resolve().parent
BASE=HERE.parent/'protection_handoff'
p=runpy.run_path(str(BASE/'proof.py'))
prev,stage,ensure,build,q,PHASES=(p[k] for k in ('prev','stage','ensure','build','q','PHASES'))
PHASES=dict(PHASES)
REF=HERE.parents[2]/'docs/ui-audit/evidence/protection-handoff-2026-12-20'
OLD=json.loads((REF/'checks.json').read_bytes())
WHEN=dict(d=4,s=5,f=7,e=8)
TYPES='sync lag lagTwice lead wait mixed one partial flat conflict mixedConflict lateConflict'.split()


def fixture(src):
    p['fixture'](src)
    ensure(all(stage.digest((src/file).read_bytes())==v for file,v in OLD['tests'].items()),'old driver')
    path=src/'handoff_test.go'
    code=path.read_text()
    def replace(before,after):
        nonlocal code
        ensure(code.count(before)==1,'source context changed')
        code=code.replace(before,after)
    replace('type handoffMarket struct{ advanceWindowBroker }',(HERE/'market.go.in').read_text())
    replace('var points []flowPoint','var points []flowPoint; var samples []skewSample')
    a=code.index('if phase == "back" && step == 1')
    z=code.index('time.Sleep(time.Second)',a)
    code=code[:a]+'b.schedule(t,kind,phases[phase],step,reply)\n'+code[z:]
    replace('r := d.recordingStatus()',"""
        obs:=e.CycleObservation()
        b.event.Blocked=obs.State=="blocked" && obs.Stage=="account"
        b.event.Reconciled=obs.State=="completed"
        if len(b.event.Remote)==0 || obs.PlacementAttempts!=0 {t.Fatal("missing read or unexpected operation")}
        samples=append(samples,*b.event)
        b.event=nil
        r := d.recordingStatus()""")
    replace('raw := read(filepath.Join(dir, "opening.json"))',"""
        if samples[i].Blocked {
            if _,err:=os.Lstat(filepath.Join(dir,"opening.json")); !os.IsNotExist(err) {t.Fatal("opening after rejection")}
            if len(rows)!=2 || rows[1].Stage!="session_end" {t.Fatal("decision despite rejected snapshot",len(rows))}
            if info,err:=os.Stat(filepath.Join(dir,"parameter-profiles.jsonl")); !os.IsNotExist(err) && (err!=nil || info.Size()!=0) {t.Fatal("profile despite rejected snapshot")}
            continue
        }
        raw := read(filepath.Join(dir, "opening.json"))""")
    replace('start, err := decodeEngineCheckpoint',"""
        if !samples[i].Reconciled {t.Fatal("unexpected cycle status")}
        seen:=[2]int{}
        for _,r:=range inputs.Account.Snapshot.Positions {
            ix:=map[string]int{"A":0,"B":1}[r.Ticker]
            if seen[ix]!=0 || inputs.Account.Ledger[r.Ticker].Quantity!=r.Qty || r.Qty!=6-points[i].Shares[ix] {t.Fatal("unmatched position")}
            seen[ix]=r.Qty
        }
        snapshots:=samples[i].Remote
        if len(inputs.Account.Snapshot.Positions)!=2 || seen!=snapshots[len(snapshots)-1] {t.Fatal("used stale portfolio")}
        start, err := decodeEngineCheckpoint""")
    replace('"segments": points','"segments": points, "samples":samples')
    path.write_bytes(subprocess.check_output(['gofmt'],input=code.encode()))


def environment(root):
    base=dict(prev['reader'].audit.baseline.ENV,CGO_ENABLED='1',GOENV='off',GOAUTH='off',GOWORK='off',GOPROXY='off',GOTOOLCHAIN='local')
    return dict(base,GOCACHE=str(root/'cache'),TMPDIR=str(root/'tmp'),GOTMPDIR=str(root/'go-tmp'),
                TEMP=str(root/'tmp'),TMP=str(root/'tmp'),TT_BUILD_DIR=str(root))


def drivers(root,versions):
    ensure(versions==OLD['versions'],'program identity')
    with tempfile.TemporaryDirectory(dir=root,prefix='fixture-') as tmp:
        fixture(Path(tmp))
        generated=prev['inventory'](Path(tmp))
    for name in ('rollback','forward'):
        src=root/name/'source'
        originals={k:v for k,v in prev['inventory'](src).items() if k not in generated}
        ensure(q['source_id'](originals)==versions[name]['source'],'source drift')
        binary=root/(name+'.test')
        if not binary.exists() or prev['inventory'](src)!={**originals,**generated}:
            fixture(src)
            prev['build_tests'](src,environment(root),binary)
        ensure(prev['inventory'](src)=={**originals,**generated},'unexpected additions')
        print('Готова проверка',name,flush=True)
    return generated

# Reference state machine. For each case prescribe the exact order of calls
# (A/B are order lookups, P is a new account snapshot) and outstanding holds.
OLD_Q=[4,4]
FRESH=[3,2]
FINAL=[3,4]
ZERO=[0,0]
PENDING=[2,2]
BOTH=[1,1]
ONLY_A=[1,0]
ONLY_B=[0,1]
# trace, snapshots, shares accepted, unresolved position mismatches, stop cycle
TRIALS={
 'sync':('ABP',[FRESH],FINAL,ZERO,False),
 'lag':('ABPP',[OLD_Q,FRESH],FINAL,ZERO,False),
 'lagTwice':('ABPP',[OLD_Q,OLD_Q],FINAL,BOTH,True),
 'lead':('ABPABP',[FRESH,FRESH],FINAL,ZERO,False),
 'wait':('ABPAB',[FRESH],PENDING,ZERO,True),
 'mixed':('ABPAP',[[3,4],FRESH],FINAL,ZERO,False),
 'one':('ABPAP',[[3,4],FRESH],[2,4],ZERO,True),
 'partial':('ABPAB',[FRESH],[2,4],ZERO,True),
 'flat':('ABPA',[[0,2]],[2,4],ZERO,True),
 'conflict':('ABP',[[1,2]],FINAL,ONLY_A,True),
 'mixedConflict':('ABP',[[3,1]],[2,4],ONLY_B,True),
 'lateConflict':('ABPAP',[[3,4],[3,1]],FINAL,ONLY_B,True),
}


def expected(path,kind,manual):
    at=WHEN[path]
    def accounting(values,latched,attempt=True):
        hold=[int(n==2 or latched[i]) for i,n in enumerate(values)]
        return dict(Shares=values,Floor=[3+i if n==2 else 0 for i,n in enumerate(values)],
                    Deltas=[1 if n==2 else 2 for n in values],Hold=hold,
                    Manual=manual,Attempts=sum(hold) if attempt else 0)
    def sample(trace,remote,blocked):
        return dict(Trace=trace,Detail=[trace.count(c) for c in 'AB'],Remote=remote,
                    Blocked=blocked,Reconciled=not blocked)
    wanted={}
    values,held=PENDING,ZERO
    for n,phase in enumerate(PHASES):
        case=dict(initial=accounting(values,held,False),segments=[],samples=[])
        for step in range(3):
            now=n*3+step
            if now<at:
                snap=sample('ABP',[OLD_Q],False)
            elif now==at:
                trace,remote,values,held,blocked=TRIALS[kind]
                snap=sample(trace,remote,blocked)
            else:
                trace=''.join(c for i,c in enumerate('AB') if values[i]==2)+'P'
                snap=sample(trace,[FRESH],False)
                values=FINAL
            case['segments'].append(accounting(values,held))
            case['samples'].append(snap)
        wanted[phase]=dict(case,oldReaderRejected=2 in values)
    return wanted


def check(case,path,kind,manual):
    wanted=expected(path,kind,manual)
    ensure(case.keys()==wanted.keys(),'phase coverage')
    for phase,part in case.items():
        for field,value in part.items():
            ensure(value==wanted[phase][field],f'{path} {kind} {manual} {phase} {field} mismatch {value}')
        ensure(part.keys()==wanted[phase].keys(),'incomplete data')


def tally(cases):
    ensure(set(TRIALS)==set(TYPES),'missing path')
    targets={f'{path}_{kind}_{mode}' for path in WHEN for kind in TYPES for mode in ('auto','manual')}
    ensure(set(cases)==targets,'coverage')
    for label,case in cases.items():
        path,kind,mode=label.split('_')
        check(case,path,kind,mode=='manual')
    parts=[v for c in cases.values() for v in c.values()]
    snapshots=[r for v in parts for r in v['samples']]
    segments=[r for v in parts for r in v['segments']]
    last=[v['again']['segments'][-1] for v in cases.values()]
    return dict(accounts=len(cases),processes=len(parts),journals=len(segments),rotations=len(parts)*2,
                rejectedSnapshots=sum(r['Blocked'] for r in snapshots),
                reconciled=sum(r['Reconciled'] for r in snapshots),
                withSecondRead=sum(len(r['Remote'])==2 for r in snapshots),
                additionalDetail=sum(sum(max(v-1,0) for v in r['Detail']) for r in snapshots),
                stoppedAttempts=sum(r['Attempts'] for r in segments),
                rejectedByOldReader=sum(r['oldReaderRejected'] for r in parts),
                remainingHolds=sum(sum(r['Hold']) for r in last),
                pending=sum(sum(int(v>0) for v in r['Floor']) for r in last),
                recordedShares=sum(sum(r['Shares']) for r in last))

def verify(root,versions):
    generated=drivers(root,versions)
    regression={name:p['regress'](root,name,versions[name]['program']) for name in ('forward','rollback')}
    def branch(item):
        path,kind,mode=item
        label=path+'_'+kind+'_'+mode
        case=p['scenario'](root,versions,path+'_'+kind,mode=='manual')
        check(case,path,kind,mode=='manual')
        return label,case
    cases={}
    with ThreadPoolExecutor(max_workers=2) as workers:
        for path in WHEN:
            cohort=[(path,kind,mode) for kind in TYPES for mode in ('auto','manual')]
            cases.update(workers.map(branch,cohort))
            print('Переход',path,'проверен. Счетов',len(cases),flush=True)
    for name,identity in versions.items():
        stage.checked(root/(name+'.dashboard'),identity['program'])
        fixtures=generated if name!='legacy' else {'handoff_test.go':stage.digest((BASE/'legacy_test.go.in').read_bytes())}
        files=prev['inventory'](root/name/'source')
        ensure(all(files.pop(k)==v for k,v in fixtures.items()) and q['source_id'](files)==identity['source'],'source drift')
    return dict(versions=versions,tests=generated,regression=regression,totals=tally(cases),cases=cases,
                installed=False,race=True,vet=True,executionAuthorized=False)


def save(dest,result):
    import gzip
    raw=json.dumps(result['cases'],sort_keys=True,separators=(',',':')).encode()
    with (dest/'examples.json.gz').open('xb') as out:
        out.write(gzip.compress(raw,mtime=0))
    summary={k:v for k,v in result.items() if k!='cases'}
    summary['casesSHA256']=stage.digest(raw)
    prev['write'](dest/'checks.json',summary)


def main(dest):
    for sig in (signal.SIGHUP,signal.SIGTERM):
        signal.signal(sig,q['co']['candidate']['proof']['PREVIOUS']['PREVIOUS']['interrupt'])
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-skew-') as directory:
        root=Path(directory)
        for f in ('cache','tmp','go-tmp'):
            (root/f).mkdir(mode=0o700)
        versions=build['build'](root,environment(root))
        result=verify(root,versions)
    ensure(not root.exists(),'cleanup')
    save(dest,result)


if __name__=='__main__':
    main(Path(sys.argv[1]))
