"""Check adjacent native segments from the same process, with no live data."""
from pathlib import Path
import json
import runpy
import signal
import subprocess
import sys
import shutil
import tempfile

HERE=Path(__file__).resolve().parent
p=runpy.run_path(str(HERE/'proof.py'))
stage,co,ensure,prev,replace=p['stage'],p['co'],p['ensure'],p['prev'],p['replace']


def fixture(src):
    p['fixture'](src,'forward')
    file=src/'transition_test.go'
    text=file.read_text()
    text=replace(text,'var parent *decisionAuditParent','var pair []runtimeChainInputs\nvar parent *decisionAuditParent')
    text=replace(text,'b.verifyPart(t, input,','pair=append(pair,input)\nb.verifyPart(t, input,')
    text=replace(text,'account.Cash, account.Qty, account.Orders, account.Now = b.cash, b.quantity, 2, time.Now()',
                 (HERE/'joined_test.go.in').read_text()+'\naccount.Cash, account.Qty, account.Orders, account.Now = b.cash, b.quantity, 2, time.Now()')
    for name,raw in [('transition_test.go',text),('carried_sale_test.go',(HERE/'joined.go.in').read_text())]:
        code=subprocess.run(['gofmt'],input=raw,capture_output=True,text=True)
        ensure(not code.returncode,code.stderr[:220])
        (src/name).write_text(code.stdout)


def prepare(root,env):
    original,program=p['versions']()['forward']
    src=stage.stage(root/'forward')
    for name in co['candidate']['PATCHES']+('protection_controls/controls.patch','protection_profile/profile.patch'):
        subprocess.run(['git','apply','--whitespace=error',str(HERE.parent/name)],cwd=src,check=True)
    ensure(stage.digest((json.dumps(prev['inventory'](src),sort_keys=True,indent=2)+'\n').encode())==original,'candidate source')
    fixture(src)
    prev['build_tests'](src,env,root/'forward.test')


def one(root,case):
    path,kind,timing,manual=case
    ensure(timing=='same' and kind in ('wait','split','status'),'unsupported handoff')
    codes=p['versions']()
    mode=kind+'_same_'+('manual' if manual else 'auto')
    with tempfile.TemporaryDirectory(dir=root,prefix='join-') as tmp:
        run=Path(tmp)
        for name,phase in [('reader','buy'),('forward','arm'),('forward','send')]:
            r=co['run_step'](root,run,name,phase,path,mode if phase=='send' else 'control',codes[name][1])
            if phase!='send':
                ensure(r==('buy 5 1 5 9499.75000000 1' if phase=='buy' else 'arm 6 0 5 9499.75000000 2'),'setup')
        parts=r.split()
        ensure(len(parts)==6 and parts[:3]==['send','1','0'] and parts[4:]==['5',str(manual).lower()],'sale')
    ensure(not run.exists(),'test account remains')
    key=path+'_'+mode
    print('Два журнала проверены',key,flush=True)
    return key,parts[3]


def exercise(root):
    from concurrent.futures import ThreadPoolExecutor
    selected=[item for item in p['CASES'] if item[2]=='same']
    source,code=p['versions']()['forward']
    files=prev['inventory'](root/'forward/source')
    with tempfile.TemporaryDirectory(dir=root,prefix='check-') as tmp:
        fixture(Path(tmp))
        new=prev['inventory'](Path(tmp))
    ensure(not Path(tmp).exists() and len(new)==3 and all(files.pop(k)==v for k,v in new.items()),'unexpected reader')
    ensure(stage.digest((json.dumps(files,sort_keys=True,indent=2)+'\n').encode())==source,'different original sources')
    reference=json.loads((p['base']['evidence']/'protection-pending-2026-12-20/checks.json').read_bytes())
    with ThreadPoolExecutor(2) as pool:
        outcomes=dict(pool.map(lambda case:one(root,case),selected))
    ensure(len(outcomes)==12 and not list(root.glob('join-*')),'incomplete run')
    for key,cash in outcomes.items():
        r=reference['cases'][key]
        ensure(cash==r['cashRub'] and r['localSales']==1 and not r['reviewRequired'],'cash mismatch')
    return dict(stand='offline_adjacent_native_journals',source=source,program=code,tests=new,accounts=outcomes,
                rejectedCopies=18*len(outcomes),race=True,vet=True,readOnly=True,installed=False,
                executionAuthorized=False,validatedOOS=False)


def run(root):
    ensure(shutil.disk_usage(root).free>6*2**30,'space')
    stage.checked(stage.RELEASE/'dashboard-r807-source.tar.gz',stage.SOURCE_ARCHIVE)
    env=co['candidate']['build_environment'](root,dict(prev['reader'].audit.baseline.ENV,CGO_ENABLED='1',
        GOPROXY='off',GOENV='off',GOWORK='off',GOAUTH='off',GOTOOLCHAIN='local'))
    reader=stage.stage(root/'reader')
    co['fixture'](reader)
    prev['build_tests'](reader,env,root/'reader.test')
    prepare(root,env)
    return exercise(root)


if __name__=='__main__':
    if len(sys.argv)!=2:
        sys.exit('usage: joined.py OUTPUT_DIRECTORY')
    for sig in (signal.SIGHUP,signal.SIGTERM):
        signal.signal(sig,co['candidate']['proof']['PREVIOUS']['PREVIOUS']['interrupt'])
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-join.') as tmp:
        result=run(Path(tmp))
    ensure(not Path(tmp).exists(),'temporary files remain')
    prev['write'](Path(sys.argv[1])/'joined.json',result)
    print('Сверены смежные журналы. Временные каталоги удалены.')
