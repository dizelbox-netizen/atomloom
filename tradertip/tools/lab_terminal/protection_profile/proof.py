"""Check diagnostic fidelity and real engine behavior using only private temporary accounts."""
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
helper=runpy.run_path(str(HERE/'archive.py'))
prev=helper['proof']
ensure,stage,reader=prev['ensure'],prev['stage'],prev['reader']
REFERENCE=prev['REFERENCE'].parent.parent/'protection-controls-2026-12-20/checks.json'
CHANGED=['decision_audit.go','decision_audit_rotation.go','decision_observe.go','decision_parameters_audit.go','execution_config_snapshot.go']


def fixture(src):
    prev['previous']['fixture'](src)
    text=(prev['HERE']/'record_test.go.in').read_text()
    anchor='tick(3, price)'
    ensure(text.count(anchor)==1,'changed tick')
    text=text.replace('import (','import (\n "tradertip/internal/tune"\n "tradertip/internal/executionprofile"\n "encoding/json"',1)
    text=text.replace('func TestRecordMixedControls(', 'func TestProfileProtection(')
    text=text.replace(anchor,'''
        // Drop only the profile at the exit opportunity. Do not change
        // quotes, limits, controls, broker replies or any other observation.
        original := e.decisionAudit.parameters
        e.decisionAudit.parameters = func(tune.ParamProvider)(*executionprofile.Snapshot,error) {
            return nil,errors.New("PRIVATE_PROFILE_MARKER")
        }
        during:=executionControlMode(e.Manual())
        tick(3,price)
        e.decisionAudit.parameters=original
    ''')
    text=text[:text.index('segment, err := verifyRuntimeChain(input)')]+'''
        lines:=bytes.Split(bytes.TrimSuffix(input.Profiles,[]byte{10}),[]byte{10})
        if len(lines)!=4 || bytes.Contains(input.Profiles,[]byte("PRIVATE_PROFILE_MARKER")){t.Fatal("incomplete or private profile evidence")}
        prev:=""
        for i,line:=range lines {
            var row decisionParameterAuditRecord
            if json.Unmarshal(line,&row)!=nil || row.Sequence!=uint64(i+1) || row.Previous!=prev {t.Fatal("broken parameter chain")}
            digest,err:=parameterAuditDigest(row)
            if err!=nil || digest!=row.Digest {t.Fatal("digest")}
            prev=digest
            if i==2 {
                assertFailure(t,row,"parameters",during)
                if row.DecisionDigest=="" {t.Fatal("lost decision")}
            } else if row.CaptureFailure!=nil || row.Issue!="" || row.Profile=="" || !validParameterEvidenceSchema(row) {
                t.Fatal("other cycles damaged",i)
            }
        }
        if _,err:=verifyRuntimeChain(input);err==nil {t.Fatal("profile loss cannot verify complete evidence")}
        fmt.Printf("money %s %d %d %d %.8f %s %t\\n",mode,count,wantOrders,qty,b.cash,during,manual)
    }
    '''
    raw=subprocess.run(['gofmt'],input=text,capture_output=True,text=True,check=True).stdout
    (src/'profile_money_test.go').write_text(raw)
    shutil.copyfile(HERE/'diag_test.go.in',src/'profile_diag_test.go')


def original_test(root,binary,code):
    with tempfile.TemporaryDirectory(dir=root,prefix='profile-before-') as tmp:
        policy=f'(version 1)(allow default)(deny network*)(deny file-write* (require-not (subpath "{tmp}")))'
        env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=tmp,GORACE='atexit_sleep_ms=0',TRADERTIP_DECISION_PARAMETERS_CODE_ID=code)
        p=subprocess.run(['/usr/bin/sandbox-exec','-p',policy,str(binary),'-test.run=^TestParameterAuditActualCycleBindsParametersAndFrozenTuning$','-test.v'],
                         cwd=tmp,env=env,text=True,capture_output=True,timeout=90)
        log=p.stdout+p.stderr
        ensure(p.returncode==1 and 'actual cycle evidence not linked <nil>' in log and 'VERIFIED_DECISION_PARAMETERS_BINDING' in log
               and ' 140 ' in log and 'DATA RACE' not in log and 'panic:' not in log,'unrecognized original count failure')
    ensure(not Path(tmp).exists(),'test files')
    return dict(before=139,observed=140)


def tests(root,src,binary,code):
    reg=prev['regress'](root,binary,src,code)
    ensure(reg==dict(functions=68,checks=193),'regression set')
    names='^Test((Configuration|ParameterAudit|DecisionObservation|DecisionAuditRotation)[A-Za-z0-9_]+|DecisionParametersRejectsEveryForeignStaticScalar|ProfileLost|ProfileNoUpgrade|ProfileProtection)$'
    with tempfile.TemporaryDirectory(dir=root,prefix='profile-sim-') as tmp:
        run=Path(tmp)
        output=prev['run_test'](binary,run,names,code,write=True)
        accepted=prev['passes'](output)
        native=[s for s in accepted if not s.startswith(('TestProfileLost','TestProfileNoUpgrade','TestProfileProtection'))]
        methods=sorted(s for s in native if '/' not in s)
        scalars=sorted(v.split('/')[1] for v in native if v.startswith('TestDecisionParametersRejectsEveryForeignStaticScalar/'))
        ensure(len(methods)==37 and 'TestConfigurationContractsCoverEveryCurrentField' in methods and
               len(set(scalars))==140 and 'SandboxLabProfitLock' in scalars,'contract tests')
        failures=sorted(s.split('/')[1] for s in accepted if s.startswith('TestProfileLost/'))
        rejected=sorted(s.split('/')[1] for s in accepted if s.startswith('TestProfileNoUpgrade/'))
        ensure(len(failures)==30 and len(rejected)==7,'missing failure cases')
        money=re.findall(r'(?m)^money (\w+) (\d+) (\d+) (\d+) ([\d.]+) (manual|auto) (true|false)$',output)
        ensure([m[0] for m in money]==prev['MODES'],'missing financial cases')
        reference=json.loads(REFERENCE.read_bytes())['versions']['forward']['cases']
        cases={}
        for mode,n,orders,qty,cash,atInput,close in money:
            ref=reference[mode]
            controls=ref['controls'] or {}
            ensure(int(n)==sum(controls.get(k,0) for k in ('applied','rejected','cancelled')),'control count')
            ensure(controls.get('manualAtClose',False)==(close=='true') and
                   (atInput=='manual')==(close=='true' and mode!='after'),'mode mismatch')
            ensure((int(orders),int(qty),cash)==(ref['orders'],ref['shares'],ref['cashRub']),'changed execution')
            cases[mode]=dict(orders=int(orders),shares=int(qty),cashRub=cash,modeAtInput=atInput,manualAtClose=close=='true')
        ensure(len(accepted)==len(native)+54,'unexpected test set')
    ensure(not run.exists(),'synthetic accounts remain')
    return dict(regression=reg,methods=methods,nativeChecks=len(native),rejectedScalars=scalars,failedCaptures=failures,refusedUpgrades=rejected,
                cases=cases,totalWithSubtests=len(accepted)+reg['checks'])


def exercise(root,src,env,original=None):
    reference=json.loads(REFERENCE.read_bytes())['versions']['forward']
    old=reference['reader']
    if original is None:
        ensure(shutil.disk_usage(root).free>6*2**30,'space')
        src=stage.stage(root/'candidate')
        for name in prev['previous']['candidate']['PATCHES']+('protection_controls/controls.patch',):
            subprocess.run(['git','apply','--whitespace=error',str(HERE.parent/name)],cwd=src,check=True)
        ensure(prev['compile_program'](src,env,root/'base')==old,'unrecognized baseline')
        prev['build_tests'](src,env,root/'baseline.test')
        original=prev['inventory'](src)
        subprocess.run(['git','apply','--whitespace=error',str(HERE/'profile.patch')],cwd=src,check=True)
        code=prev['compile_program'](src,env,root/'new')
        fixture(src)
        subprocess.run(['git','apply','--whitespace=error',str(HERE/'contract_test.patch')],cwd=src,check=True)
        prev['build_tests'](src,env,root/'validated.test')
    else:
        ensure(stage.digest((root/'base').read_bytes())==old,'baseline program')
        code=stage.digest((root/'new').read_bytes())
    ensure(code!=old,'unchanged program')
    files=prev['inventory'](src)
    extra={'profile_diag_test.go','profile_money_test.go','transition_fixture_test.go','transition_test.go'}
    program={k:v for k,v in files.items() if k not in extra}
    test='decision_parameters_audit_test.go'
    ensure(program[test]!=original[test],'missing test update')
    subprocess.run(['git','apply','--reverse','--check','--whitespace=error',str(HERE/'contract_test.patch')],cwd=src,check=True)
    program[test]=original[test]  # program was built before adding test-only files
    source=lambda inventory:stage.digest((json.dumps(inventory,sort_keys=True,indent=2)+'\n').encode())
    ensure(source(original)==reference['source'],'baseline sources')
    ensure(set(program)==set(original) and sorted(k for k in program if program[k]!=original[k])==CHANGED,'unexpected patch')
    previous=original_test(root,root/'baseline.test',old)
    result=tests(root,src,root/'validated.test',code)
    ensure(prev['inventory'](src)==files,'source tree changed')
    return dict(archive=stage.SOURCE_ARCHIVE,baseline=old,source=source(program),program=code,changed=CHANGED,
                originalTest=previous,contractPatch=stage.digest((HERE/'contract_test.patch').read_bytes()),
                patch=stage.digest((HERE/'profile.patch').read_bytes()),race=True,vet=True,skipped=0,
                installed=False,executionAuthorized=False,validatedOOS=False,**result)


if __name__=='__main__':
    for sig in (signal.SIGHUP,signal.SIGTERM):
        signal.signal(sig,prev['previous']['candidate']['proof']['PREVIOUS']['PREVIOUS']['interrupt'])
    stage.checked(stage.RELEASE/'dashboard-r807-source.tar.gz',stage.SOURCE_ARCHIVE)
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-profile.') as tmp:
        root=Path(tmp)
        env=helper['build_environment'](root,dict(reader.audit.baseline.ENV,CGO_ENABLED='1'))
        result=exercise(root,None,env)
    ensure(not root.exists(),'temporary files remain')
    prev['write'](Path(sys.argv[1])/'checks.json',result)
    print('Проверки профиля и торговли',result['totalWithSubtests'],'временные файлы удалены.')
