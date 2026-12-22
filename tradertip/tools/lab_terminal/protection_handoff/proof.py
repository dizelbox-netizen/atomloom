"""Replay process and journal transitions on one synthetic store per case."""
from pathlib import Path
import json
import os
import re
import runpy
import shutil
import signal
import subprocess
import sys
import tempfile

HERE=Path(__file__).resolve().parent
build=runpy.run_path(str(HERE/'build.py'))
h,q,prev,stage,ensure=(build[k] for k in ('h','q','prev','stage','ensure'))
PHASES={'start':'forward','back':'rollback','return':'forward','again':'rollback'}
KINDS=('agree','later','delay','one','stale','both','price','fee','missing')


def fixture(src):
    q['fixture'](src,'fresh')
    for file,folder in [('window',h['HERE']),('handoff',HERE)]:
        (src/(file+'_test.go')).write_bytes((folder/(file+'_test.go.in')).read_bytes())


def drivers(root,env,versions):
    with tempfile.TemporaryDirectory(dir=root,prefix='fixture-') as tmp:
        fixture(Path(tmp))
        generated=prev['inventory'](Path(tmp))
    for name in ('forward','rollback'):
        src=root/name/'source'
        prior={k:v for k,v in prev['inventory'](src).items() if k not in generated}
        ensure(q['source_id'](prior)==versions[name]['source'],'wrong source')
        binary=root/(name+'.test')
        if not binary.exists() or any(not (src/k).exists() or stage.digest((src/k).read_bytes())!=digest
                                     for k,digest in generated.items()):
            fixture(src)
            prev['build_tests'](src,env,binary)
        ensure(prev['inventory'](src)=={**prior,**generated},'fixture')
        print('Готов тест',name,flush=True)
    return generated


def step(root,work,versions,name,phase,kind,manual,deny=False):
    legacy=name=='legacy'
    method='TestLegacyCheckpoint' if legacy else 'TestOrderHandoff'
    policy='(version 1)(allow default)(deny network*)'
    policy+='(deny file-write*)' if legacy else f'(deny file-write* (require-not (subpath "{work}")))'
    env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=str(work),GORACE='atexit_sleep_ms=0',
             HANDOFF='isolated',PHASE=phase,REPLY=kind,MANUAL=str(int(manual)),EXPECTED='deny' if deny else 'allow',
             TRADERTIP_DECISION_PARAMETERS_CODE_ID=versions[name]['program'])
    p=subprocess.run(['/usr/bin/sandbox-exec','-p',policy,str(root/(name+'.test')),
                      '-test.run=^'+method+'$','-test.v','-test.timeout=60s'],cwd=work,
                     env=env,capture_output=True,text=True,timeout=75)
    log=p.stdout+p.stderr
    if p.returncode or any(w in log for w in ('--- SKIP:', '--- FAIL:', 'DATA RACE','panic:')):
        print([s.strip()[:125] for s in log.splitlines() if 'handoff_test.go:' in s or
               s.startswith(('panic:','sandbox-exec:','--- FAIL:','WARNING: DATA RACE'))][:6],flush=True)
        raise ValueError(f'test {name} {phase} {kind} {manual}')
    ensure(prev['passes'](log)==[method],'unexpected test')
    if legacy:
        return
    lines=[s[8:] for s in log.splitlines() if s.startswith('handoff ')]
    ensure(len(lines)==1,'missing result')
    return json.loads(lines[0])


def scenario(root,versions,kind,manual):
    result={}
    with tempfile.TemporaryDirectory(dir=root,prefix='ledger-') as tmp:
        work=Path(tmp)
        immutable={}
        sessions=set()
        history=b''
        for phase,name in PHASES.items():
            ensure(shutil.disk_usage(root).free>4.16*2**30,'disk reserve')
            out=step(root,work,versions,name,phase,kind,manual)
            if result:
                prior=list(result.values())[-1]['segments'][-1]
                ensure(out['initial']==dict(prior,Attempts=0),'handoff changed between processes')
            files=prev['inventory'](work)
            ensure(all(files[k]==v for k,v in immutable.items()),'mutated archive')
            immutable={k:v for k,v in files.items() if k.startswith('segment-')}
            fills=(work/'engine.json.fills.jsonl').read_bytes()
            ensure(fills.startswith(history),'changed historical fills')
            history=fills
            folder=work/('segment-'+phase)
            matched=0
            for events in folder.rglob('events.jsonl'):
                head=json.loads(events.read_bytes().splitlines()[0])
                ensure(head['Session'] not in sessions and head['CodeID']==versions[name]['program'],'version/session')
                sessions.add(head['Session'])
                matched+=1
            ensure(matched==3,'rotation count')
            deny=any(out['segments'][-1]['Floor'])
            step(root,work,versions,'legacy',phase,kind,manual,deny)
            ensure(files==prev['inventory'](work),'legacy mutated account')
            result[phase]=dict(out,oldReaderRejected=deny)
    ensure(not Path(tmp).exists(),'account left behind')
    return result


def predicted(kind,manual):
    result={}
    bad=kind in ('stale','both','price','fee','missing')
    def expected(cumulative,hold,attempt=True):
        return dict(Shares=cumulative,Floor=[3+i if n==2 else 0 for i,n in enumerate(cumulative)],
                    Deltas=[1+int(n>2) for n in cumulative],Hold=hold,Manual=manual,
                    Attempts=sum(hold) if attempt else 0)
    values=[2,2]
    holds=[1,1]
    for phase in PHASES:
        case=dict(initial=expected(values,holds,False),segments=[])
        for step in range(3):
            if phase=='back' and step==1:
                values=[3 if kind=='agree' else 5 if kind=='later' else 2,2 if kind in ('delay','both') else 4]
                holds=[int(i==2) for i in values]
            if phase=='return' and step==2:
                values=[5 if kind=='later' else 3,4]
                holds=[int(bad),int(kind=='both')]
            case['segments'].append(expected(values,holds))
        result[phase]=dict(case,oldReaderRejected=2 in values)
    return result


def tally(cases):
    expected={k+'_'+m:predicted(k,m=='manual') for k in KINDS for m in ('auto','manual')}
    ensure(cases.keys()==expected.keys(),'group coverage')
    for name,data in cases.items():
        for stage_name,value in data.items():
            ensure(value==expected[name][stage_name],'unexpected '+name+' '+stage_name+' '+str(value)[:530])
        ensure(set(data)==set(PHASES),'partial process sequence')
    parts=[p for data in cases.values() for p in data.values()]
    segments=[s for part in parts for s in part['segments']]
    last=[case['again']['segments'][-1] for case in cases.values()]
    return dict(accounts=len(cases),processes=len(parts),journals=len(segments),rotations=2*len(parts),
                oldReaderRejected=sum(v['oldReaderRejected'] for v in parts),
                blockedAttempts=sum(s['Attempts'] for s in segments),
                remainingHolds=sum(sum(s['Hold']) for s in last),
                pending=sum(sum(int(n>0) for n in s['Floor']) for s in last),
                recordedShares=sum(sum(s['Shares']) for s in last))


def regress(root,name,code):
    src=root/name/'source'
    files={f for part in q['ORDER_SUITE'] for f in src.glob('engine_'+part+'_test.go')}
    methods=sorted(test for f in files for test in re.findall(r'^func (Test\w+)\(',f.read_text(),re.M))
    ensure(len(set(methods))==len(methods)==202,'native coverage')
    methods+=['TestStartupListWitness','TestListedProgressRestart','TestListedProgressShape','TestAdvanceWindow']
    extra=re.findall(r'^func (TestDecisionAuditRotation\w+)\(',(src/'decision_audit_rotation_test.go').read_text(),re.M)
    ensure(len(extra)==3,'rotation tests')
    with tempfile.TemporaryDirectory(dir=root,prefix='regress-') as tmp:
        log=prev['run_test'](root/(name+'.test'),Path(tmp),'^('+'|'.join(methods+extra)+')$',code,write=True)
        passed=prev['passes'](log)
        ensure({s for s in passed if '/' not in s}==set(methods+extra),'regression coverage')
        checks=len([s for s in passed if s.split('/')[0] in methods])
        ensure(checks==452,'native regression count')
        windows=[json.loads(s[7:]) for s in log.splitlines() if s.startswith('window ')]
        h['check'](windows,True)
    ensure(not Path(tmp).exists(),'regression remains')
    print('Проверки заявок и смены журналов',name,len(passed),flush=True)
    return dict(methods=len(methods+extra),checks=checks,rotation=len(passed)-checks)


def verify(root,env,versions):
    from concurrent.futures import ThreadPoolExecutor
    generated=drivers(root,env,versions)
    regression={name:regress(root,name,versions[name]['program']) for name in ('forward','rollback')}
    def branch(item):
        k,m=item
        label=k+'_'+m
        case=scenario(root,versions,k,m=='manual')
        ensure(case==predicted(k,m=='manual'),'unexpected result for '+label+' '+str(case)[:950])
        print('Сверено',label,flush=True)
        return label,case
    with ThreadPoolExecutor(max_workers=2) as workers:
        cases=dict(workers.map(branch,[(k,m) for k in KINDS for m in ('auto','manual')]))
    for name,v in versions.items():
        stage.checked(root/(name+'.dashboard'),v['program'])
        tests=generated if name!='legacy' else {'handoff_test.go':stage.digest((HERE/'legacy_test.go.in').read_bytes())}
        files=prev['inventory'](root/name/'source')
        ensure(all(files.pop(k)==val for k,val in tests.items()) and q['source_id'](files)==v['source'],'unexpected mutation')
    return dict(versions=versions,tests=generated,regression=regression,totals=tally(cases),cases=cases,
                installed=False,race=True,vet=True,executionAuthorized=False)


def main(dest):
    if shutil.disk_usage('/private/tmp').free < 6*2**30:
        raise ValueError('disk reserve')
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-handoff-') as folder:
        root=Path(folder)
        env=q['co']['candidate']['build_environment'](root,dict(prev['reader'].audit.baseline.ENV,
            CGO_ENABLED='1',GOENV='off',GOAUTH='off',GOWORK='off',GOPROXY='off',GOTOOLCHAIN='local'))
        versions=build['build'](root,env)
        result=verify(root,env,versions)
    ensure(not Path(folder).exists(),'build directory retained')
    prev['write'](dest/'checks.json',result)


if __name__=='__main__':
    if len(sys.argv)!=2:
        sys.exit('usage: proof.py OUTPUT_DIRECTORY')
    for sig in (signal.SIGHUP, signal.SIGTERM):
        signal.signal(sig,q['co']['candidate']['proof']['PREVIOUS']['PREVIOUS']['interrupt'])
    main(Path(sys.argv[1]))
