"""Re-read sealed native sessions from unmodified producers on isolated copies."""
import json
from pathlib import Path
import re
import runpy
import shutil
import signal
import subprocess
import sys
import tempfile

HERE=Path(__file__).resolve().parent
previous=runpy.run_path(str(HERE.parent/'protection_rollback/proof.py'))
stage,reader=previous['stage'],previous['reader']
ensure,write,inventory=previous['ensure'],previous['write'],previous['inventory']
passes=previous['candidate']['proof']['passes']
REFERENCE=HERE.parents[2]/'docs/ui-audit/evidence/protection-rollback-2026-12-20/transition.json'
MODES='plain before manual release reject cancel unavailable refuse_release cancel_release after repeated panic protected_hold uncertain'.split()
FILES=dict(audit='audit/events.jsonl',profiles='audit/parameter-profiles.jsonl',opening='audit/opening.json',
           fills='engine.json.fills.jsonl',submissions='engine.json.submissions.jsonl',
           preflights='engine.json.entry-preflights.jsonl',checkpoint='engine.json')
CHANGED=['runtime_chain.go','runtime_chain_accounting.go','runtime_controls.go']


def cli(binary,folder,code,fail=False):
    args=['--runtime-chain-check','--code-sha256',code]
    pins={}
    for k,file in FILES.items():
        path=folder/file
        pins[k]=stage.digest(path.read_bytes())
        args+=['--'+k,str(path),'--expected-'+k+'-sha256',pins[k]]
    proc=subprocess.run(['/usr/bin/sandbox-exec','-p','(version 1)(allow default)(deny network*)(deny file-write*)',
                         str(binary),*args],cwd=folder,capture_output=True,text=True,timeout=45,
                        env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=str(folder)))
    if fail:
        ensure(proc.returncode==1 and not proc.stdout and
               proc.stderr.strip()=='runtime event has foreign cycle or clock','unexpected CLI negative control')
        return
    ensure(not proc.returncode and not proc.stderr,'CLI failed')
    r=json.loads(proc.stdout)
    ensure(r['readOnly'] and r['codeID']==code and r['inputs']==pins and len(r['cycles'])==4
           and r['recordedExecutionLinked'] and r['closingAccountMatched'] and r['checkpointFillCursorMatched']
           and not any(r[k] for k in ('executionAuthorized','fullProfileReady','validatedOOS','liveApproved')),
           'incomplete financial chain')
    return r


def compile_program(src,env,path):
    reader.compile_offline(src,['build','-trimpath','-mod=readonly','-buildvcs=false','-ldflags',
                                '-X tradertip/internal/minutetrial.replayBuildSHA256='+stage.WORKER,
                                '-o',str(path),'.'],env)
    probe=subprocess.check_output(['/usr/bin/sandbox-exec','-p','(version 1)(allow default)(deny network*)(deny file-write*)',
                                   str(path),'--worker-implementation'],text=True,timeout=15,cwd=src.parent,
                                  env=dict(PATH='/usr/bin:/bin',TMPDIR=str(src.parent),GOMAXPROCS='2'))
    ensure(probe.strip()==stage.WORKER,'minute calculation changed')
    return stage.digest(path.read_bytes())


def build_tests(src,env,path):
    reader.compile_offline(src,['vet','-p','2','-mod=readonly','.'],env)
    reader.compile_offline(src,['test','-c','-race','-trimpath','-ldflags=-s -w','-p','2','-mod=readonly',
                                '-o',str(path),'.'],env)


def run_test(binary,runtime,pattern,code,*,write=False):
    policy='(version 1)(allow default)(deny network*)'
    policy+=f'(deny file-write* (require-not (subpath "{runtime}")))' if write else '(deny file-write*)'
    env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=str(runtime),GORACE='atexit_sleep_ms=0',
             MIXED_TEST='isolated',TRADERTIP_DECISION_PARAMETERS_CODE_ID=code)
    p=subprocess.run(['/usr/bin/sandbox-exec','-p',policy,str(binary),'-test.run='+pattern,'-test.v','-test.timeout=4m'],
                     cwd=runtime,env=env,text=True,capture_output=True,timeout=255)
    log=p.stdout+p.stderr
    if p.returncode or any(w in log for w in ('--- FAIL:', '--- SKIP:', 'DATA RACE','panic:')):
        print([s.strip()[:166] for s in log.splitlines() if any(t in s for t in ('control_record_test.go:', 'control_check_test.go:', '--- FAIL:','--- SKIP:','panic:','WARNING: DATA RACE'))][:14])
        raise ValueError('tests failed '+binary.name)
    return log


def regress(root,binary,source,code):
    names=(HERE.parent/'protection_restart/extra.list').read_text().split()
    names+=['TestControlAudit[A-Za-z0-9_]+','TestManualControl[A-Za-z0-9_]+','TestRuntimeChain[A-Za-z0-9_]+',
            'TestLabProfitLock','TestLabProtectionSettings','TestLabRebuySettingsAndMissingJournal',
            'TestRecoveryInterruptedSubmissionBlocksDuplicateReduction']
    with tempfile.TemporaryDirectory(dir=root,prefix='native-') as tmp:
        shutil.copyfile(source/'main.go',Path(tmp)/'main.go')
        log=run_test(binary,Path(tmp),'^('+'|'.join(names)+')$',code,write=True)
    ok=passes(log)
    methods=[s for s in ok if '/' not in s]
    ensure(len(methods)==68 and all(any(re.fullmatch(n,s) for n in names) for s in methods),'regression method set')
    return dict(functions=len(methods),checks=len(ok))


def compare(log,read,binary,folder,code,plain):
    native=re.findall(r'(?m)^mixed native (\w+) (\d+) (\d+) (\d+) ([\d.]+) (true|false)$',log)
    checked=re.findall(r'(?m)^mixed read (\w+) (\d+) (\d+) (\d+) (\d+) (\d+) (\d+) (true|false)$',read)
    ensure([x[0] for x in native]==[x[0] for x in checked]==MODES,'missing controls')
    result={}
    for row,binding in zip(native,checked,strict=True):
        mode,total,orders,qty,cash,manual=row
        _,fills,applied,rejected,cancelled,unavailable,manualProfiles,close=binding
        wire=cli(binary,folder/mode,code)
        ensure(orders==fills and int(fills)==wire['orderFills']==wire['requests'] and
               int(total)==int(applied)+int(rejected)+int(cancelled) and manual==close,'lost evidence')
        if mode=='plain':
            ensure(plain==wire and 'controls' not in wire,'changed plain session')
        else:
            ensure(wire['controls']==dict(applied=int(applied),rejected=int(rejected),cancelled=int(cancelled),
                   unavailable=int(unavailable),manualProfiles=int(manualProfiles),manualAtClose=close=='true'),
                   'unexpected command result')
        result[mode]=dict(orders=int(orders),shares=int(qty),cashRub=cash,controls=wire.get('controls'))
    return result


def trial(root,name,ref,env):
    src=stage.stage(root/name)
    work=src.parent
    pins=json.loads(previous['REFERENCE'].read_bytes())['patches']
    for patch in ref['patches']:
        data=stage.checked(HERE.parent/patch,pins[patch])
        subprocess.run(['git','apply','--whitespace=error','-'],input=data,cwd=src,check=True)
    original=inventory(src)
    ensure(stage.digest((json.dumps(original,sort_keys=True,indent=2)+'\n').encode())==ref['source'],'source drift')
    dashboard=work/'dashboard'
    code=compile_program(src,env,dashboard)
    ensure(code==ref['binary'],'producer does not match reference')
    previous['fixture'](src)
    shutil.copyfile(HERE/'record_test.go.in',src/'control_record_test.go')
    binary=work/'control.test'
    build_tests(src,env,binary)
    print('Собрана исходная версия',name,flush=True)
    folder=work/'accounts'
    folder.mkdir(mode=0o700)
    log=run_test(binary,folder,'^TestRecordMixedControls$',code,write=True)
    ensure(len(passes(log))==15,'incomplete producer')
    captured=inventory(folder)
    plain=cli(dashboard,folder/'plain',code)
    cli(dashboard,folder/'manual',code,fail=True)
    print('Подтверждены 13 отказов и исходный контроль',name,flush=True)
    binary.unlink()
    dashboard.unlink()
    subprocess.run(['git','apply','--whitespace=error',str(HERE/'controls.patch')],cwd=src,check=True)
    shutil.copyfile(HERE/'check_test.go.in',src/'control_check_test.go')
    actual=inventory(src)
    extra=['transition_test.go','transition_fixture_test.go','control_record_test.go','control_check_test.go']
    files={k:v for k,v in actual.items() if k not in extra}
    ensure(set(original)<=set(files) and sorted(k for k in files if original.get(k)!=files[k])==CHANGED,'patch scope')
    digest=compile_program(src,env,dashboard)
    ensure(digest!=code,'unchanged reader')
    build_tests(src,env,binary)
    output=run_test(binary,folder,'^Test(ReadMixedControls|MixedControlRefusals)$',code)
    ok=passes(output)
    failures=[s.split('/')[1] for s in ok if s.startswith('TestMixedControlRefusals/')]
    ensure(len(ok)==41 and len(failures)==25,'negative tests missing')
    cases=compare(log,output,dashboard,folder,code,plain)
    ensure(captured==inventory(folder) and inventory(src)==actual,'account or source changed')
    originalTests=regress(work,binary,src,code)
    ensure(originalTests['checks']==193,'native suite changed')
    print('Проверены 14 журналов, 25 искажений и штатный набор',name,flush=True)
    return dict(producer=code,reader=digest,source=stage.digest((json.dumps(files,sort_keys=True,indent=2)+'\n').encode()),
                unmodifiedInputs=True,native=originalTests,refusedBefore=13,cases=cases,refusals=failures)


def run():
    ref=json.loads(REFERENCE.read_bytes())
    stage.checked(stage.RELEASE/'dashboard-r807-source.tar.gz',stage.SOURCE_ARCHIVE)
    results={}
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-mixed.') as tmp:
        root=Path(tmp)
        ensure(shutil.disk_usage(root).free>6*2**30,'space')
        env=previous['candidate']['build_environment'](root,dict(reader.audit.baseline.ENV,CGO_ENABLED='1'))
        for name in ('forward','reader','rollback'):
            results[name]=trial(root,name,ref['versions'][name],env)
    ensure(not root.exists(),'temporary files remain')
    return summarize(results)


def summarize(results):
    ensure(list(results)==['forward','reader','rollback'],'incomplete builds')
    ref=json.loads(REFERENCE.read_bytes())
    ensure(all(r['producer']==ref['versions'][k]['binary'] and r['unmodifiedInputs']
               for k,r in results.items()),'different producer')
    ensure(all(v['cases']==results['forward']['cases'] and v['refusals']==results['forward']['refusals']
               for v in results.values()),'versions disagree')
    return dict(stand='native_synthetic_control_sessions',versions=results,changed=CHANGED,
                patch=stage.digest((HERE/'controls.patch').read_bytes()),archive=stage.SOURCE_ARCHIVE,
                race=True,vet=True,skipped=0,installed=False,executionAuthorized=False,validatedOOS=False)


if __name__=='__main__':
    for sig in (signal.SIGHUP,signal.SIGTERM):
        signal.signal(sig,previous['candidate']['proof']['PREVIOUS']['PREVIOUS']['interrupt'])
    write(Path(sys.argv[1])/'checks.json',run())
    print('Три сборки проверены, временные каталоги удалены.')
