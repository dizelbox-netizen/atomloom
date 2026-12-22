"""Offline single-fill settlement checks. All accounts live inside clean_build.py."""
from concurrent.futures import ThreadPoolExecutor
from decimal import Decimal as D
from pathlib import Path
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/'protection_lost'))
import check as old
from check import ensure,replace,prev,stage,prior

DOC=old.EV/'protection-late-2026-12-21'
REF=json.loads((old.DOC/'lost.json').read_bytes())
LATE='TestLateSettlement'
inventory=prev['inventory']


def install(src,name,dest):
    (src/dest).write_bytes(subprocess.check_output(['gofmt'],input=(HERE/(name+'.go.in')).read_bytes()))


def extra(src):
    install(src,'operations','internal/broker/sandbox_settlement.go')
    install(src,'review','engine_late_review.go')


def fixtures(src,target):
    extra(src)
    install(src,'fixture','internal/broker/late_fixture.go')
    install(src,'late_test','late_test.go')
    def edit(name,changes):
        f=src/name
        s=f.read_text()
        for a,b in changes:
            s=replace(s,a,b)
        f.write_bytes(subprocess.check_output(['gofmt'],input=s.encode()))
    edit('lost_test.go',[
      ('"reflect"','"reflect"\n"strings"'),
      ('b.SubmitOrder(r)\n\t\treturn b.sale.Order','''b.SubmitOrder(r)
        data:=broker.RecordSaleOperations(r.Shares,b.bid,strings.HasSuffix(os.Getenv("MODE"),"_next"))
        if os.WriteFile("operations.bin",data,0600)!=nil {b.t.Fatal("archive")}
        return b.sale.Order'''),
      ('raw, e := proto.MarshalOptions','venue.State.InstrumentUid="asset"\nraw,e:=proto.MarshalOptions')])
    edit('transition_test.go',[
      ('strings.Split(mode, "_")','strings.Split(strings.TrimSuffix(mode,"_next"), "_")'),
      ('b.verifyPart(t, input, part.start, part.session, part.action, manual, parent)','''b.verifyPart(t, input, part.start, part.session, part.action, manual, parent)
        if part.action=="submitted" {
        data,err:=json.Marshal(input)
        if err!=nil || os.WriteFile("submitted.json",data,0600)!=nil || os.WriteFile("send.fills",input.Fills,0600)!=nil {t.Fatal("dispatch archive")}
        }''')])
    # Failpoints are compiled only into the isolated test harness.
    edit('engine_ledger.go',[
      ('"math"','"math"\n"os"'),
      ('// Capture the pre-fill cost basis','''if os.Getenv("PHASE")=="after_fill"{os.Exit(86)}
      // Capture the pre-fill cost basis'''),
      ('if e.saveStateSerial() != nil || !e.flushClosedOutboxSerial() {','''if e.saveStateSerial()!=nil{return}
      if os.Getenv("PHASE")=="after_checkpoint"{os.Exit(86)}
      if !e.flushClosedOutboxSerial(){''')])
    compile_tests(src,target.parent/'late.test')


compile_tests=old.tests


def compile_late(base):
    out=base/'late.json'
    out.unlink(missing_ok=True)
    (base/'late.test').unlink(missing_ok=True)
    (base/'late.dashboard').unlink(missing_ok=True)
    ensure(old.inspect_candidate(base)=={k:REF[k] for k in ('program','source')},'baseline')
    with tempfile.TemporaryDirectory(dir=base) as folder:
        src=Path(folder)/'source'
        shutil.copytree(base.parent/'forward/source',src)
        old.change(src)
        extra(src)
        source=old.source_id(inventory(src))
        program=prev['compile_program'](src,old.ENV,base/'late.dashboard')
        print('Собрана версия',source,program,flush=True)
    try:
        old.tests=fixtures
        old.integration(base)
    finally:
        old.tests=compile_tests
    out.write_text(json.dumps(dict(source=source,program=program,
        tests=stage.digest((base/'late.test').read_bytes()),templates=templates())))


def templates():
    return {p.name:stage.digest(p.read_bytes()) for p in sorted(HERE.glob('*.go.in'))}


def pins(base):
    data=json.loads((base/'late.json').read_bytes())
    ensure(data.pop('templates')==templates() and data.pop('tests')==stage.digest((base/'late.test').read_bytes()) and
        data['program']==stage.digest((base/'late.dashboard').read_bytes()),'different build')
    return data


def setup(base,pin,w,path,mode,control):
    label=str('manual' in mode).lower()
    cash=control['cashRub']
    expected={'buy':'buy 5 1 5 9499.75000000 1','arm':'arm 6 0 5 9499.75000000 2',
              'send':f'send 1 0 {cash} 4 {label}','settle':f'settle 0 0 {cash} 5 {label}',
              'again':f'again 0 0 {cash} 6 {label}'}
    sealed={}
    for phase,receipt in expected.items():
        buy=phase=='buy'
        out,_=prior['invoke'](base/('original.test' if buy else 'late.test'),w,
            stage.BINARY if buy else pin,[prior['NAME']],phase,path,'control' if phase in ('buy','arm') else mode)
        ensure(re.findall(r'(?m)^transition (.+)$',out)==[receipt],'account transition '+phase)
        ensure(re.findall(r'(?m)^dispatch (.+)$',out)==(['1 2 1 0'] if phase=='send' else []),'posts')
        current=inventory(w)
        ensure(all(current.get(k)==v for k,v in sealed.items()),'changed archived records')
        sealed.update({k:v for k,v in current.items() if k.startswith('segment-')})
        if phase=='send':
            for k in ('operations.bin','order.json','venue.bin','submitted.json','send.fills','engine.json.fills.jsonl',
                      'engine.json.entry-preflights.jsonl','engine.json.submissions.jsonl','engine.json.runtime-settings.json'):
                sealed[k]=current[k]


def sample(base):
    pin=pins(base)['program']
    for path,mode in [('peak','lost_restart_auto'),('rebound','lost_restart_manual_next')]:
        with tempfile.TemporaryDirectory(dir=base) as folder:
            w=Path(folder)
            control=REF['accounts'][path+'_'+mode.removesuffix('_next')]
            setup(base,pin,w,path,mode,control)
            for phase in ('inspect','apply','restart'):
                out,_=prior['invoke'](base/'late.test',w,pin,[LATE],phase,path,mode)
                print(phase,re.findall(r'(?m)^(?:late|checked) .+$',out),flush=True)


# The protected original never serves as the working directory. A failed
# attempt may leave a complete or partial staging tree, always ineligible.
def interrupted(base,w,pin,path,mode,phase):
    env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',GORACE='atexit_sleep_ms=0',TMPDIR=str(w),
             TEST_TRANSITION='isolated',TT_BOUNDARY='isolated',TRADERTIP_DECISION_PARAMETERS_CODE_ID=pin,
             PHASE=phase,PATH_CASE=path,MODE=mode)
    policy=f'(version 1)(allow default)(deny network*)(deny file-write* (require-not (subpath "{w}")))'
    p=subprocess.run(['/usr/bin/sandbox-exec','-p',policy,str(base/'late.test'),'-test.run=^'+LATE+'$',
        '-test.timeout=2m'],cwd=w,env=env,capture_output=True,timeout=135)
    ensure(p.returncode==86 and b'DATA RACE' not in p.stdout+p.stderr,'missed interruption '+phase)


PUBLISH=r"""
import os,sys
from pathlib import Path
def sync(path):
    fd=os.open(path,os.O_RDONLY)
    try: os.fsync(fd)
    finally: os.close(fd)
root=Path.cwd()
staging=root/'staging'
target=root/'accepted'
if target.exists() or not staging.is_dir() or root!=Path(os.environ['TMPDIR']):sys.exit(3)
for d,_,files in os.walk(staging,topdown=False):
    for f in files:sync(Path(d)/f)
    sync(d)
if sys.argv[1]=='before_publish':os._exit(87)
os.rename(staging,target)
sync(root)
os._exit(88)
"""


def publish(folder,phase):
    policy=f'(version 1)(allow default)(deny network*)(deny file-write* (require-not (subpath "{folder}")))'
    p=subprocess.run(['/usr/bin/sandbox-exec','-p',policy,sys.executable,'-IB','-c',PUBLISH,phase],
                     cwd=folder,env=dict(PATH='/usr/bin:/bin',TMPDIR=str(folder)),timeout=45)
    ensure(p.returncode==(87 if phase=='before_publish' else 88),'publication interruption')


def account(base,pin,case):
    path,flag,delay=case
    key=path+'_lost_restart_'+flag
    control=REF['accounts'][key]
    mode='lost_restart_'+flag+('_next' if delay=='next' else '')
    label=path+'_'+flag+'_'+delay
    with tempfile.TemporaryDirectory(dir=base,prefix='late-account-') as folder:
        root=Path(folder)
        src=root/'original'
        src.mkdir()
        setup(base,pin,src,path,mode,control)
        sealed=inventory(src)
        def run(w,phase):
            out,_=prior['invoke'](base/'late.test',w,pin,[LATE],phase,path,mode)
            return out
        copy=root/'review'
        shutil.copytree(src,copy)
        holds='engine.json.holds.jsonl'
        def startup_hold(before,after):
            # RestoreState reasserts every incomplete intent before the review.
            past=(before/holds).read_bytes()
            now=(after/holds).read_bytes()
            ensure(now.startswith(past) and now[len(past):].count(b'\n')==1,'startup hold count')
            extra=json.loads(now[len(past):])
            previous=json.loads(past.splitlines()[-1])
            intent=json.loads((before/'engine.json.submissions.jsonl').read_bytes().splitlines()[-1])
            ensure(extra.get('uncertain_order') is True and extra['ticker']==intent['ticker'] and
                   extra['cause']=='uncertain broker submission '+intent['id']+'; reconcile orders and positions'
                   and extra['reason']==previous['reason'] and extra['sequence']==previous['sequence']+1
                   and extra['version']==1 and extra['previous']==stage.digest(past),'unexpected startup restriction')
        out=run(copy,'inspect')
        expected='5 {grossRub} {feeRub} {estimatedNetRub} '.format(**control)+str(delay=='next').lower()+' 51 14'
        ensure(re.findall(r'(?m)^late (.+)$',out)==[expected],'review '+label)
        reviewed=inventory(copy)
        startup_hold(src,copy)
        ensure(reviewed==dict(sealed,**{holds:reviewed[holds]}),'unexpected review change')
        shutil.rmtree(copy)
        staging=root/'staging'
        published=root/'accepted'
        fills='engine.json.fills.jsonl'
        stable={k:v for k,v in sealed.items() if k not in (fills,'engine.json',holds) and not k.startswith('trades/')}
        def unchanged():
            ensure(inventory(src)==sealed,'original account changed')
        def attempt(phase):
            unchanged()
            if published.exists():
                ensure(not staging.exists(),'unexpected publication')
                return False
            if staging.exists():
                shutil.rmtree(staging)
            shutil.copytree(src,staging)
            ensure(inventory(staging)==sealed,'incomplete source copy')
            if phase in ('before','after_fill','after_checkpoint'):
                interrupted(base,staging,pin,path,mode,phase)
                startup_hold(src,staging)
                now=inventory(staging)
                ensure(all(now.get(k)==v for k,v in stable.items()),'interruption modified unrelated material')
                ensure((now[fills]!=sealed[fills])==(phase!='before'),'fill boundary')
                ensure((now['engine.json']!=sealed['engine.json'])==(phase=='after_checkpoint'),'checkpoint boundary')
            else:
                ensure('checked applied' in run(staging,'apply'),'accounting')
                startup_hold(src,staging)
                ready=inventory(staging)
                ensure(all(ready.get(k)==v for k,v in stable.items()),'overwrote immutable data')
                unchanged()
                publish(root,phase)
                ensure(inventory(published if published.exists() else staging)==ready,'incomplete publication')
            unchanged()
            return True
        for phase in ('before','after_fill','after_checkpoint','before_publish','after_publish'):
            ensure(attempt(phase) and published.exists()==(phase=='after_publish'),'unexpected branch '+phase)
        final=inventory(published)
        for _ in range(2):
            ensure(not attempt('after_publish'),'duplicate publication')
            shutil.copytree(published,copy)
            ensure('checked durable' in run(copy,'restart'),'non-durable result')
            startup_hold(published,copy)
            loaded=inventory(copy)
            ensure(loaded[fills]==final[fills] and all(loaded.get(k)==v for k,v in final.items()
                   if k.startswith('trades/')),'duplicate on restart')
            shutil.rmtree(copy)
            ensure(inventory(published)==final,'changed published package')
        unchanged()
    ensure(not root.exists(),'temporary account remains')
    print('Проверен',label,flush=True)
    return label,dict(posts=1,sourceLocalShares=5,sourceBrokerShares=0,originalUnchanged=True,held=True,
             pages=2,nextDay=delay=='next',invalidBroker=51,invalidEngine=14,
             interruptions=5,restartsAfterPublication=2,acceptedCopies=1,copyShares=0,saleFills=1,
             closedTrades=1,tradeTimeMatched=True,lossTimeMatched=D(control['estimatedNetRub'])<0,
             grossRub=control['grossRub'],saleFeeRub=control['feeRub'],netRub=control['estimatedNetRub'],
             cashRub=control['cashRub'])


def run(base):
    ids=pins(base)
    cases=[(p,f,d) for p in ('peak','rebound') for f in ('auto','manual') for d in ('same','next')]
    with ThreadPoolExecutor(2) as pool:
        rows=dict(pool.map(lambda c:account(base,ids['program'],c),cases))
    ensure(len(rows)==len(cases) and not list(base.glob('late-account-*')),'case count')
    checks=old.regression(base,'late',['engine_submission*_test.go','web_reconciliation_test.go'])
    seen=set()
    for names in (prior['FOCUS'],prior['PRIOR']):
        with tempfile.TemporaryDirectory(dir=base) as tmp:
            _,passed=prior['invoke'](base/'late.test',Path(tmp),ids['program'],names)
            ensure(not seen.intersection(passed),'duplicate regression')
            seen.update(passed)
    ensure(len(seen)==728,'extended regressions')
    return dict(**ids,baseline=REF['program'],accounts=rows,regressions=checks,extended=len(seen),
        installed=False,network=False,executionAuthorized=False,validatedOOS=False,race=True,vet=True)


if __name__=='__main__':
    args=sys.argv[1:]
    if not args:
        old.build()
        old.candidate(old.check())
    base=old.check()
    if not args or args==['test']:
        compile_late(base)
    if args==['sample']:
        sample(base)
    elif args==['probe']:
        account(base,pins(base)['program'],('rebound','manual','next'))
    elif not args or args in (['verify'],['save']):
        content=(json.dumps(run(base),indent=2,sort_keys=True)+'\n').encode()
        f=DOC/'late.json'
        if args==['save']:
            with f.open('xb') as out:
                out.write(content)
        elif not args:
            ensure(f.read_bytes()==content,'outcome mismatch')
        print('Восемь счетов, сорок остановок и шестнадцать повторных запусков проверены.',flush=True)
    elif args!=['test']:
        raise ValueError('unknown mode')
