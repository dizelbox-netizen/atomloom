"""Offline partial-fill and lost-ack tests using separate account processes."""
from decimal import Decimal as D
from pathlib import Path
import json
import runpy
import shutil
import signal
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
base = runpy.run_path(str(HERE.parent/'protection_segments/proof.py'))
prev, co, stage = base['prev'], base['co'], base['stage']
ensure, replace, versions = base['ensure'], base['replace'], base['versions']


def fixture(src, name):
    co['fixture'](src)
    if name == 'reader':
        return
    file = src/'transition_test.go'
    s = file.read_text()
    s = replace(s,'import (','''import (
        "google.golang.org/grpc/codes"
        "google.golang.org/grpc/status"
        "tradertip/internal/broker"
        "tradertip/internal/researchstore"''')
    s = replace(s,'b := &cashSandbox{','underlying := &cashSandbox{')
    s = replace(s,'if phase == "legacy" {','''
        kind,timing,manual:=mode,"",false
        if phase!="arm" {
            parts:=strings.Split(mode,"_")
            if len(parts)!=3 {t.Fatal("scenario")}
            kind,timing,manual=parts[0],parts[1],parts[2]=="manual"
        }
        b:=&stagedBroker{cashSandbox:underlying,kind:kind}
        if phase=="settle" || phase=="again" {
            if json.Unmarshal(read("order.json"),&b.sale)!=nil || b.sale.Order.ID=="" ||
               b.sale.Order.ID!="exchange-"+b.sale.Request.RequestID || b.sale.Order.FilledShares!=5-b.quantity ||
               account.Orders!=2 {t.Fatal("synthetic exchange state")}
            if phase=="settle" && timing=="early" {
                b.advance(b.quantity,b.sale.InitialPrice+.05)
            }
        }
        if phase == "legacy" {''')
    s = replace(s,'if phase == "buy" {\n\t\te.labFormulaTrading', '''
        if timed:=phase=="send" || phase=="settle" || phase=="again"; timed {
            if e.Manual()!=(manual && phase!="send") || e.SyncWorking(ctx)!=nil {t.Fatal("startup working orders")}
        }
        if phase == "buy" {
        e.labFormulaTrading''')
    s = replace(s,'if account.Qty != 0 {','if phase=="arm" || phase=="send" {')
    s = replace(s,'if phase != "arm" {\n\t\t\tcontrols()\n\t\t}', '')
    candles = s[s.index('if path == "peak" && last {'):s.index('if phase == "arm" || phase == "rollback"')]
    body = replace((HERE/'cycle.go.in').read_text(),'// INSERT_CANDLES',candles)
    s = replace(s,'sells := mode == "control"',body+'\nsells := mode == "control"')
    for part in ('exchange','checks'):
        s += '\n' + (HERE/(part+'.go.in')).read_text()
    if name=='rollback':
        # This build predates the explicit account-read gap event. Only the
        # session start and seal should appear if both account reads fail.
        s=replace(s,'if row.LabGap!=nil && row.LabGap.Stage=="account" {gaps++}',
                  'if row.Stage=="session_start" || row.Stage=="session_end" {gaps++}')
        s=replace(s,'if gaps!=2 ||','if len(rows)!=2 || gaps!=2 ||')
    proc = subprocess.run(['gofmt'],input=s,text=True,capture_output=True)
    ensure(proc.returncode==0,proc.stderr[:250])
    file.write_text(proc.stdout)


SCHEDULE = {'wait': ('same','restart','early'), 'split': ('same','restart','early'),
            'status': ('same','restart'), 'lost': ('restart',)}
CASES = [(path, kind, timing, manual)
         for path in ('peak','rebound') for kind in SCHEDULE
         for timing in SCHEDULE[kind] for manual in (False,True)]


def scenario(root, inputs):
    path, kind, timing, manual = inputs
    key = '_'.join((path,kind,timing,'manual' if manual else 'auto'))
    price = D('100.70' if path=='peak' else '99.83')
    first = {'wait':0,'split':2,'status':2,'lost':5}[kind]
    acknowledged = kind!='lost'
    tail = price+D('.05')
    cash = lambda v: format(D('9499.75')+v*D('.9995'), '.8f')
    total = first*price + (5-first)*tail
    sent = 5 if timing=='same' else first
    count = 4+int(timing=='same')
    expected = [
        ('reader','buy','buy 5 1 5 9499.75000000 1'),
        ('forward','arm','arm 6 0 5 9499.75000000 2'),
        ('forward','send',f'send 1 {5-sent} {cash(total if sent==5 else first*price)} {count} {str(manual).lower()}'),
        ('rollback','settle',f'settle 0 0 {cash(total)} {count+1} {str(manual).lower()}'),
        ('forward','again',f'again 0 0 {cash(total)} {count+2} {str(manual).lower()}'),
    ]
    codes = versions()
    with tempfile.TemporaryDirectory(dir=root,prefix='pending-') as tmp:
        work = Path(tmp)
        sealed = {}
        for name,phase,receipt in expected:
            old = prev['inventory'](work)
            mode='control' if phase in ('buy','arm') else key.split('_',1)[1]
            answer = co['run_step'](root,work,name,phase,path,mode,codes[name][1])
            ensure(answer==receipt, key+' '+phase+' mismatch')
            current = prev['inventory'](work)
            ensure(all(current.get(k)==v for k,v in sealed.items()),'closed audit changed')
            records={k:v for k,v in current.items() if k.startswith('segment-'+phase+'/')}
            events=[Path(k).parent for k in records if k.endswith('/events.jsonl')]
            ensure(len(events)==(count-2 if phase=='send' else 1),'journal count')
            for folder in events:
                if acknowledged or phase not in ('settle','again'):
                    ensure(all(str(folder/f) in records for f in ('opening.json','parameter-profiles.jsonl')),'missing evidence')
                else:
                    ensure(str(folder/'opening.json') not in records,'unsupported opening')
            sealed.update(records)
            keep=[]
            if phase in ('send','settle','again'):
                keep.extend(['engine.json.runtime-settings.json','engine.json.entry-preflights.jsonl'])
            if phase in ('settle','again'):
                keep.append('engine.json.submissions.jsonl')
                if phase=='again' or timing=='same' or not acknowledged:
                    keep.extend(['engine.json.fills.jsonl','order.json'])
            ensure(all(old[k]==current[k] for k in keep),'replay changed immutable financial records')
        ensure(sum(k.endswith('/events.jsonl') for k in sealed)==count+2,'missing journal')
    ensure(not work.exists(),'account remains')
    return key, dict(sellRequests=1, firstShares=first, remainingShares=5-first, cashRub=cash(total),
                     brokerShares=0, commissionRub=format((500+total)*D('.0005'),'.8f'),
                     localSales=int(acknowledged), localShares=0 if acknowledged else 5,
                     realizedRub=format(D(cash(total))-10000,'.8f') if acknowledged else None,
                     reviewRequired=not acknowledged, manualAtClose=manual,
                     sessions=count+2, delayedStatus=kind=='status')


def manifest(root, aliases):
    checked = {}
    for name,(source,code) in versions().items():
        alias = aliases.get(name,name)
        src = root/alias/'source'
        files = prev['inventory'](src)
        with tempfile.TemporaryDirectory(dir=root,prefix='recipe-') as tmp:
            fixture(Path(tmp),name)
            tests=prev['inventory'](Path(tmp))
        ensure(not Path(tmp).exists() and set(tests)=={'transition_test.go','transition_fixture_test.go'},'fixture scope')
        ensure(all(files.pop(f)==v for f,v in tests.items()),'fixture changed')
        ensure(stage.digest((json.dumps(files,sort_keys=True,indent=2)+'\n').encode())==source, 'different source')
        ensure(stage.digest((root/(alias+'.dashboard')).read_bytes())==code,'different dashboard')
        checked[name]=dict(source=source,program=code,fixtures=tests)
    return checked


def run(root, aliases=None):
    from concurrent.futures import ThreadPoolExecutor
    aliases=aliases or {}
    identity=manifest(root,aliases)
    regression={}
    for name in ('forward','rollback'):
        src=root/aliases.get(name,name)/'source'
        regression[name]=prev['regress'](root,root/(name+'.test'),src,identity[name]['program'])
        ensure(regression[name]==dict(functions=68,checks=193),'regression checks')
        print('Проверена версия',name,regression[name],flush=True)
    def execute(case):
        ensure(shutil.disk_usage(root).free>4*2**30,'disk reserve')
        key,row=scenario(root,case)
        print('Проверено',key,flush=True)
        return key,row
    with ThreadPoolExecutor(2) as pool:
        cases=dict(pool.map(execute,CASES))
    ensure(len(cases)==len(CASES)==36 and manifest(root,aliases)==identity,'set changed')
    ensure(not list(root.glob('pending-*')),'temporary accounts remain')
    n=len(cases)
    verified=sum(row['localSales'] for row in cases.values())
    unresolved=n-verified
    sessions=sum(row['sessions'] for row in cases.values())
    delivered=sum(v['localSales'] for v in cases.values() if v['firstShares']==2)
    ensure((verified,unresolved,delivered)==(32,4,20),'financial coverage')
    return dict(archive=stage.SOURCE_ARCHIVE,worker=stage.WORKER,versions=identity,regression=regression,
                cases=cases, accounts=n, sessions=sessions, localClosed=verified, pendingReview=unresolved,
                splitFills=delivered, checksOnModifiedCopies=4*(sessions-2*n-2*unresolved),
                readOnlyLookups=unresolved*2*2*5, race=True, vet=True, skipped=0, installed=False,
                executionAuthorized=False, validatedOOS=False)


def build(root):
    ensure(shutil.disk_usage(root).free>6*2**30,'disk reserve')
    stage.checked(stage.RELEASE/'dashboard-r807-source.tar.gz',stage.SOURCE_ARCHIVE)
    env=co['candidate']['build_environment'](root,dict(prev['reader'].audit.baseline.ENV,
        CGO_ENABLED='1',GOENV='off',GOAUTH='off',GOWORK='off',GOPROXY='off',GOTOOLCHAIN='local'))
    controls='protection_controls/controls.patch'
    patches=dict(reader=(),forward=co['candidate']['PATCHES']+(controls,'protection_profile/profile.patch'),
                 rollback=('protection_settlement/rebuy.patch','protection_restart/activation.patch',controls))
    for name,(source,code) in versions().items():
        ensure(shutil.disk_usage(root).free>4*2**30,'disk reserve')
        src=stage.stage(root/name)
        for rel in patches[name]:
            subprocess.run(['git','apply','--whitespace=error',str(HERE.parent/rel)],cwd=src,check=True)
        original=prev['inventory'](src)
        ensure(stage.digest((json.dumps(original,sort_keys=True,indent=2)+'\n').encode())==source,'source')
        ensure(prev['compile_program'](src,env,root/(name+'.dashboard'))==code,'program')
        fixture(src,name)
        prev['build_tests'](src,env,root/(name+'.test'))
        print('Собрана версия',name,flush=True)
    return run(root)


if __name__=='__main__':
    if len(sys.argv)!=2:
        sys.exit('usage: proof.py OUTPUT_DIRECTORY')
    for sig in (signal.SIGHUP,signal.SIGTERM):
        signal.signal(sig,co['candidate']['proof']['PREVIOUS']['PREVIOUS']['interrupt'])
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-pending.') as tmp:
        result=build(Path(tmp))
    ensure(not Path(tmp).exists(),'build directory remains')
    prev['write'](Path(sys.argv[1])/'checks.json',result)
    print('Счетов',result['accounts'],'временные файлы удалены.')
