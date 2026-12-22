"""Run the original and patched engines against the same offline broker protocol."""
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
import json
import re
import runpy
import shutil
import signal
import subprocess
import sys
import tempfile

HERE=Path(__file__).resolve().parent
q=runpy.run_path(str(HERE/'trial.py'))
compare=runpy.run_path(str(HERE/'compare.py'))['compare']
p=q['pending']
co,prev,stage,ensure=p['co'],p['prev'],p['stage'],p['ensure']
PATCH='504e3665fdb48639e90fa057f83daa742e9cf8c24b9ea8a30ec7085b0c84e99d'
ORDER_SUITE=['order_observation','order_assurance','cancel*','fee*','submission_recovery',
             'exit_preflight','mandatory_exit','position_observation','orders','operation','startup_read_reconciliation']


def versions():
    base=p['versions']()
    return dict(reader=base['reader'],plain=base['reader'],before=base['forward'],
                fresh=('3e017e3271cdc8755a71bfbec255b4c066e6fc0e6be2d02fb3013542d78834e6',
                       '8905d741a4ac60c59c837c746cb5d974960c6d776b38c51675049b3621b218cd'),
                recover=('ca9282d84c625185801bf3dfb5e89f9ee158141c60faa7801255e786ee35d605',
                         '97ccda0548385dd365749c65a30cd225affd6789d97e998c5b90e600c86fce56'))


def formatted(name):
    return subprocess.check_output(['gofmt'],input=(HERE/(name+'_test.go.in')).read_bytes())


def fixture(src,name):
    if name in ('plain','fresh'):
        (src/'witness_test.go').write_bytes(formatted('startup'))
        if name=='fresh':
            (src/'recovery_more_test.go').write_bytes(formatted('recovery'))
    elif name=='reader':
        p['fixture'](src,name)
    else:
        q['fixture'](src)


def source_id(files):
    return stage.digest((json.dumps(files,sort_keys=True,indent=2)+'\n').encode())


def identities(root):
    manifests={}
    stage.checked(HERE/'progress.patch',PATCH)
    for name,(source,program) in versions().items():
        with tempfile.TemporaryDirectory(dir=root,prefix='fixture-') as temp:
            fixture(Path(temp),name)
            tests=prev['inventory'](Path(temp))
        ensure(not Path(temp).exists(),'fixture remains')
        if root is not None:
            files=prev['inventory'](root/name/'source')
            ensure(all(files.pop(k)==v for k,v in tests.items()),'changed fixture')
            ensure(source_id(files)==source,'source mismatch')
            binary={'plain':'reader','before':'forward'}.get(name,name)
            ensure(stage.digest((root/(binary+'.dashboard')).read_bytes())==program,'program mismatch')
        manifests[name]=dict(source=source,program=program,tests=tests)
    return manifests


def regression(root,name):
    src=root/name/'source'
    code=versions()[name][1]
    files={f for part in ORDER_SUITE for f in src.glob('engine_'+part+'_test.go')}
    names=sorted(test for file in files for test in re.findall(r'^func (Test\w+)\(',file.read_text(),re.M))
    ensure(len(set(names))==len(names)==202,'native suite changed')
    with tempfile.TemporaryDirectory(dir=root,prefix='suite-') as folder:
        log=prev['run_test'](root/(name+'.test'),Path(folder),'^('+'|'.join(names)+')$',code,write=True)
        passed=prev['passes'](log)
        ensure(len(passed)==377 and set(names)=={t for t in passed if '/' not in t},'native test coverage')
    guard=prev['regress'](root,root/(name+'.test'),src,code)
    ensure(guard==dict(functions=68,checks=193),'protection tests')
    print('Проверена версия',name,flush=True)
    return dict(orders=dict(functions=len(names),checks=len(passed)),protection=guard)


def witnesses(root,name):
    pattern='^TestStartupListWitness$' if name=='plain' else '^(TestStartupListWitness|TestListedProgressRestart|TestListedProgressShape)$'
    with tempfile.TemporaryDirectory(dir=root,prefix='raw-') as folder:
        log=prev['run_test'](root/(name+'.test'),Path(folder),pattern,versions()[name][1],write=True)
        ensure(len(prev['passes'](log))==(12 if name=='plain' else 36),'startup tests')
        return [line for line in log.splitlines() if line.startswith('witness ')]


def compatibility(root):
    with tempfile.TemporaryDirectory(dir=root,prefix='downgrade-') as folder:
        path=Path(folder)
        work=path/'account'
        work.mkdir()
        code=stage.digest((root/'recover.dashboard').read_bytes())
        q['prepare'](root,work,'peak','auto',code,'recover')
        shutil.copyfile(work/'engine.json',path/'before.json')
        for phase,file in [('settle','during'),('again','after')]:
            ensure(co['run_step'](root,work,'recover',phase,'peak','missing_restart_auto',code)==phase,'compat branch')
            shutil.copyfile(work/'engine.json',path/(file+'.json'))
        doc=json.loads((path/'during.json').read_bytes())
        # Only this negative control omits the added field. Never load or run
        # the engine on this altered copy.
        pending=doc['pending']
        ensure(len(pending)==1 and pending[0]['statusReadPending'],'held')
        progress=pending[0].pop('listedProgress')
        ensure(progress['filled']==3 and pending[0]['filled']==2,'unexpected pending')
        (path/'control.json').write_text(json.dumps(doc,ensure_ascii=False))
        result=prev['run_test'](root/'compat.test',path,'^TestReadDuringProgress$',p['versions']()['forward'][1])
        ensure(prev['passes'](result)==['TestReadDuringProgress'],'compat')
    return stage.digest(formatted('compat'))

def summary(manifests,regress,raw,compat,rows):
    return dict(archive=stage.SOURCE_ARCHIVE,worker=stage.WORKER,patch=PATCH,
                versions=manifests,regression=regress,raw=raw,compatTest=compat,
                totals=compare(rows),cases=rows,installed=False,executionAuthorized=False,
                validatedOOS=False,race=True,vet=True)


def run(root):
    manifests=identities(root)
    raw={name:witnesses(root,name) for name in ('plain','fresh')}
    regress={name:regression(root,name) for name in ('before','recover')}
    compat=compatibility(root)
    def branch(params):
        name,path,mode=params
        rows=q['branch'](root,name,versions()[name][1],path,mode,q['OWNER']+q['EXTERNAL'])
        print('Проверено',name,path,mode,len(rows),flush=True)
        return name,rows
    groups=[(name,path,mode) for path in ('peak','rebound') for mode in ('auto','manual') for name in ('before','recover')]
    records={'before':{},'fixed':{}}
    with ThreadPoolExecutor(2) as pool:
        for name,rows in pool.map(branch,groups):
            records['before' if name=='before' else 'fixed'].update(rows)
    ensure(identities(root)==manifests,'source changed during tests')
    return summary(manifests,regress,raw,compat,records)


def build(root):
    ensure(shutil.disk_usage(root).free>6*2**30,'disk reserve')
    stage.checked(stage.RELEASE/'dashboard-r807-source.tar.gz',stage.SOURCE_ARCHIVE)
    stage.checked(HERE/'progress.patch',PATCH)
    env=co['candidate']['build_environment'](root,dict(prev['reader'].audit.baseline.ENV,
        CGO_ENABLED='1',GOENV='off',GOAUTH='off',GOWORK='off',GOPROXY='off',GOTOOLCHAIN='local'))
    prior=co['candidate']['PATCHES']+('protection_controls/controls.patch','protection_profile/profile.patch')
    for name,(identity,code) in versions().items():
        ensure(shutil.disk_usage(root).free>4.25*2**30,'disk reserve')
        src=stage.stage(root/name)
        patches=prior if name in ('before','recover') else ()
        if name in ('recover','fresh'):
            patches+=('protection_cancel/progress.patch',)
        for rel in patches:
            subprocess.run(['git','apply','--whitespace=error',str(HERE.parent/rel)],cwd=src,check=True)
        ensure(source_id(prev['inventory'](src))==identity,'unexpected patched release')
        if name!='plain':
            program='forward' if name=='before' else name
            ensure(prev['compile_program'](src,env,root/(program+'.dashboard'))==code,'binary mismatch')
        fixture(src,name)
        prev['build_tests'](src,env,root/(name+'.test'))
        if name=='before':
            file=src/'progress_compat_test.go'
            file.write_bytes(formatted('compat'))
            try:
                prev['build_tests'](src,env,root/'compat.test')
            finally:
                file.unlink()
        print('Собраны проверки',name,flush=True)
    return run(root)


if __name__=='__main__':
    if len(sys.argv)!=2:
        sys.exit('usage: proof.py OUTPUT_DIRECTORY')
    for sig in (signal.SIGHUP,signal.SIGTERM):
        signal.signal(sig,co['candidate']['proof']['PREVIOUS']['PREVIOUS']['interrupt'])
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-cancellation-') as folder:
        result=build(Path(folder))
    ensure(not Path(folder).exists(),'temporary files remain')
    prev['write'](Path(sys.argv[1])/'checks.json',result)
    print('Сверены 68 пар. Временные файлы удалены.')
