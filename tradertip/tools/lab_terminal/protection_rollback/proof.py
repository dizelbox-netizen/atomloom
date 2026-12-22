"""Exercise native r807, candidate and compatible rollback in independent processes."""
from decimal import Decimal
import json
import os
from pathlib import Path
import re
import runpy
import shutil
import signal
import subprocess
import sys
import tempfile

HERE=Path(__file__).resolve().parent
candidate=runpy.run_path(str(HERE.parent/'protection_restart/candidate.py'))
reader,stage=candidate['reader'],candidate['stage']
ensure,write=candidate['ensure'],candidate['write']
REFERENCE=HERE.parents[2]/'docs/ui-audit/evidence/protection-restart-2026-12-20/candidate.json'
CHANGED=['engine_lab_profit_lock.go','engine_runtime_settings.go','engine_state.go']


def inventory(folder):
    return {p.relative_to(folder).as_posix():stage.digest(p.read_bytes()) for p in folder.rglob('*') if p.is_file()}


def compile_dashboard(src,env):
    worker=subprocess.check_output(['go','list','-trimpath','-mod=readonly','-export','-f','{{.BuildID}}',
                                    './internal/minutetrial'],cwd=src,env=env,timeout=480)
    ensure(stage.digest(worker.strip())==stage.WORKER,'minute calculator changed')
    binary=src.parent/'dashboard'
    reader.compile_offline(src,['build','-trimpath','-mod=readonly','-buildvcs=false','-ldflags',
                                '-X tradertip/internal/minutetrial.replayBuildSHA256='+stage.WORKER,
                                '-o',str(binary),'.'],env)
    digest=stage.digest(binary.read_bytes())
    probe=subprocess.check_output(['/usr/bin/sandbox-exec','-p','(version 1)(allow default)(deny network*)(deny file-write*)',
                                   str(binary),'--worker-implementation'],text=True,timeout=12,cwd=src.parent,
                                  env=dict(PATH='/usr/bin:/bin',TMPDIR=str(src.parent),GOMAXPROCS='2'))
    binary.unlink()
    ensure(probe.strip()==stage.WORKER,'minute calculator probe failed')
    return digest


def fixture(src):
    body=(HERE.parent/'protection_settlement/native_test.go.in').read_text()
    start, end=body.index('// The broker owns'),body.index('func cashEvidenceFixture')
    imports=('context','encoding/json','fmt','path/filepath','testing','time',
             'tradertip/internal/broker','tradertip/internal/candlevolume','tradertip/internal/labqueue',
             'tradertip/internal/researchstore','tradertip/internal/strategyformula')
    shared='package main\nimport (\n'+''.join('\t"'+m+'"\n' for m in imports)+')\n'+body[start:end]
    (src/'transition_fixture_test.go').write_text(shared)
    shutil.copyfile(HERE/'transition_test.go.in',src/'transition_test.go')


PHASES=(('buy','reader'),('arm','forward'),('legacy','reader'),('rollback','rollback'),('return','forward'))
PATHS=('peak','rebound')
MODES=('control','reset','off','manual','hold','blocked')


def run_step(root, runtime, binary, phase, path, mode, code):
    policy='(version 1)(allow default)(deny network*)'
    policy+='(deny file-write*)' if phase=='legacy' else f'(deny file-write* (require-not (subpath "{runtime}")))'
    env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=str(runtime),GORACE='atexit_sleep_ms=0',
             TEST_TRANSITION='isolated',TRADERTIP_DECISION_PARAMETERS_CODE_ID=code,
             PHASE=phase,PATH_CASE=path,MODE=mode)
    proc=subprocess.run(['/usr/bin/sandbox-exec','-p',policy,str(root/(binary+'.test')),
                         '-test.run=^TestProtectionTransition$','-test.v','-test.timeout=5m'],
                        cwd=runtime,env=env,text=True,capture_output=True,timeout=315)
    log=proc.stdout+proc.stderr
    if binary=='fallback':
        ensure(phase=='rollback' and path=='rebound' and mode=='control' and proc.returncode==1
               and log.count('audit: unknown native runtime refusal')==1 and 'DATA RACE' not in log
               and 'panic:' not in log and '--- SKIP:' not in log
               and re.findall(r'--- FAIL: (Test\S+) ',log)==['TestProtectionTransition'],'unexpected negative control')
        return 'rejected deferred entry'
    if proc.returncode or '--- FAIL:' in log or 'DATA RACE' in log:
        print([line.strip()[:180] for line in log.splitlines() if 'transition_test.go:' in line or
               line.startswith(('panic:','sandbox-exec:','WARNING: DATA RACE'))][:5],flush=True)
        raise ValueError(f'transition failed {path} {mode} {phase}')
    rows=re.findall('^transition (.+)$',log,re.M)
    ensure(len(rows)==1 and candidate['proof']['passes'](log)==['TestProtectionTransition']
           and '--- SKIP:' not in log,'incomplete test')
    return rows[0]


def series(root, codes):
    results={}
    with tempfile.TemporaryDirectory(dir=root,prefix='negative-') as tmp:
        for (phase,binary),expected in zip((PHASES[0],PHASES[1],('rollback','fallback')),
                 ('buy 5 1 5 9499.75000000 1','arm 6 0 5 9499.75000000 2','rejected deferred entry'),strict=True):
            ensure(run_step(root,Path(tmp),binary,phase,'rebound','control',codes[binary])==expected,'negative control')
    ensure(not Path(tmp).exists(),'negative control files remain')
    print('Повторён сбой сверки при возврате без исправления записи отказа.',flush=True)
    for path in PATHS:
        for mode in MODES:
            key=path+'_'+mode
            closed=mode=='control'
            price=Decimal('100.70' if path=='peak' else '99.83')
            net=5*(price-100)-5*(price+100)*Decimal('.0005')
            balance=format(10000+net,'.8f') if closed else '9499.75000000'
            qty=0 if closed else 5
            count=3+int(mode=='manual')
            expected=[
                'buy 5 1 5 9499.75000000 1',
                'arm 6 0 5 9499.75000000 2',
                'legacy rejected',
                f'rollback 6 {int(closed)} {qty} {balance} {count}',
                f'return 6 0 {qty} {balance} {count+1}',
            ]
            steps=list(PHASES)
            if mode=='manual':
                steps.insert(2,('manual','forward'))
                expected.insert(2,'manual committed')
            with tempfile.TemporaryDirectory(dir=root,prefix='account-') as tmp:
                runtime=Path(tmp)
                sealed={}
                for (phase,binary),target in zip(steps,expected,strict=True):
                    before=inventory(runtime)
                    actual=run_step(root,runtime,binary,phase,path,mode,codes[binary])
                    ensure(actual==target,key+' '+phase+' failed')
                    after=inventory(runtime)
                    ensure(all(after.get(k)==v for k,v in sealed.items()),'sealed audit modified')
                    if phase=='legacy':
                        ensure(before==after,'legacy reader modified state')
                    else:
                        prefix='segment-'+phase+'/'
                        segment={k:v for k,v in after.items() if k.startswith(prefix)}
                        ensure(len(segment)>=(1 if phase=='manual' else 3),'missing native audit')
                        sealed.update(segment)
                    if phase in ('manual','rollback','return'):
                        settings='engine.json.runtime-settings.json'
                        ensure(before[settings]==after[settings],'rewritten settings')
                ensure(len({k.split('/')[0] for k in sealed})==count+1,'missing session')
            ensure(not runtime.exists(),'test files remain')
            results[key]=dict(orders=1+int(closed),finalCashRub=balance,shares=qty,
                              realizedRub=format(net,'.8f') if closed else None)
            print('Проверено',key,flush=True)
    return results


def regression(root):
    tests=(HERE.parent/'protection_restart/extra.list').read_text().split()
    tests+=['TestControlAudit[A-Za-z0-9_]+','TestManualControl[A-Za-z0-9_]+','TestLabProfitLock',
            'TestLabProtectionSettings','TestLabRebuySettingsAndMissingJournal',
            'TestRecoveryInterruptedSubmissionBlocksDuplicateReduction']
    pattern='^('+'|'.join(tests)+')$'
    with tempfile.TemporaryDirectory(dir=root,prefix='regression-') as tmp:
        shutil.copyfile(root/'rollback/source/main.go',Path(tmp)/'main.go')
        log=candidate['proof']['outcomes'](Path(tmp),root/'rollback.test',pattern)
    passed=candidate['proof']['passes'](log)
    functions=[s for s in passed if '/' not in s]
    ensure(len(functions)==53 and len(passed)==158 and all(re.fullmatch(pattern,s) for s in functions)
           and '--- FAIL:' not in log,'rollback regression suite')
    return dict(functions=functions,checks=len(passed))


def full(root):
    ensure(shutil.disk_usage(root).free>6*2**30,'disk reserve')
    env=candidate['build_environment'](root,dict(reader.audit.baseline.ENV,CGO_ENABLED='1'))
    reference=json.loads(REFERENCE.read_bytes())
    stage.checked(stage.RELEASE/'dashboard-r807-source.tar.gz',stage.SOURCE_ARCHIVE)
    ensure(reference['archive']==stage.SOURCE_ARCHIVE and reference['worker']==stage.WORKER
           and reference['originalBinary']==stage.BINARY,'unexpected reference')
    changes=candidate['PATCHES']
    ensure(len(changes)==6 and changes[3]=='protection_settlement/rebuy.patch'
           and changes[5]=='protection_restart/activation.patch','patch sequence')
    variants={'reader':(), 'forward':changes, 'fallback':changes[5:], 'rollback':(changes[3],changes[5])}
    identities={}
    for name,patches in variants.items():
        src=stage.stage(root/name)
        original=json.loads((src.parent/'dashboard-r807-source-files.json').read_bytes())
        for rel in patches:
            patch=stage.checked(HERE.parent/rel,reference['patches'][rel])
            subprocess.run(['git','apply','--whitespace=error','-'],cwd=src,input=patch,check=True)
        files=inventory(src)
        source=stage.digest((json.dumps(files,sort_keys=True,indent=2)+'\n').encode())
        changed=sorted(k for k,v in files.items() if original.get(k)!=v)
        expected={'reader':[],'forward':reference['changed'],'fallback':CHANGED,
                  'rollback':sorted(CHANGED+['engine_cycle.go','runtime_chain.go'])}
        ensure(set(original)<=set(files) and changed==expected[name],name+' unexpected changes')
        digest=compile_dashboard(src,env)
        if name=='reader':
            ensure(source==stage.SOURCE and digest==stage.BINARY,'r807 build differs')
        if name=='forward':
            ensure(source==reference['source'] and digest==reference['binary'],'candidate build differs')
        identities[name]=dict(source=source,binary=digest,changed=changed,patches=patches)
        print('Сверены исходники и собрана программа',name,flush=True)
        # Only after identifying the uninstrumented dashboard do we add Go test files.
        fixture(src)
        tests=inventory(src)
        ensure(set(tests)-set(files)=={'transition_fixture_test.go','transition_test.go'},'fixture scope')
        reader.compile_offline(src,['vet','-p','2','-mod=readonly','.'],env)
        reader.compile_offline(src,['test','-c','-race','-trimpath','-ldflags=-s -w','-p','2',
                                    '-mod=readonly','-o',str(root/(name+'.test')),'.'],env)
        ensure(inventory(src)==tests and all(files[k]==tests[k] for k in files),'build changed inputs')
    codes={name:v['binary'] for name,v in identities.items()}
    ensure(len(set(codes.values()))==4,'duplicate dashboard')
    checked=regression(root)
    print('Проверок версии для возврата',checked['checks'],flush=True)
    cases=series(root,codes)
    return dict(stand='synthetic_sandbox_process_transition',archive=stage.SOURCE_ARCHIVE,worker=stage.WORKER,
                versions=identities,negativeControl='unknown native runtime refusal',
                scenarios=cases,legacyReadOnlyRejections=len(cases),financialSessions=4*len(cases),
                controlSessions=len(PATHS),vet=True,race=True,skipped=0,
                installed=False,executionAuthorized=False,validatedOOS=False)


if __name__=='__main__':
    if len(sys.argv)!=2:
        sys.exit('usage: proof.py OUTPUT_DIRECTORY')
    for sig in (signal.SIGHUP,signal.SIGTERM):
        signal.signal(sig,candidate['proof']['PREVIOUS']['PREVIOUS']['interrupt'])
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-transition.') as work:
        result=full(Path(work))
    ensure(not Path(work).exists(),'build directory remains')
    write(Path(sys.argv[1])/'transition.json',result)
    print('Сценариев',len(result['scenarios']),'временный каталог удалён.')
