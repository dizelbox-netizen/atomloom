"""Run the lost-response experiment with local sandbox RPC fixtures only."""
from concurrent.futures import ThreadPoolExecutor
from decimal import Decimal as D
from pathlib import Path
import json
import re
import shutil
import subprocess
import sys
import tempfile

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/'protection_resume'))
from build import ENV,EV,ref,prior,prev,stage,ensure,replace,source_id,check,build,tests
DOC=EV/'protection-lost-2026-12-21'


def change(src):
    prior['apply'](src,'protection_lost/recovery.patch')
    folder=src/'internal/broker'
    shutil.copyfile(HERE/'recovery.go.in',folder/'sandbox_sale_recovery.go')
    shutil.copyfile(HERE/'review.go.in',src/'engine_sale_review.go')
    files=['engine_submission_guard.go','web_reconciliation.go','engine_sale_review.go']+['internal/broker/'+file+'.go' for file in
            ('sandbox_sale_recovery','sandbox_day_orders','submission_lookup','tinkoff')]
    ensure(not subprocess.check_output(['gofmt','-l',*files],cwd=src).strip(),'format')


def candidate(base):
    with tempfile.TemporaryDirectory(dir=base,prefix='version-') as folder:
        src=Path(folder)/'source'
        shutil.copytree(base.parent/'forward/source',src)
        change(src)
        source=source_id(prev['inventory'](src))
        program=prev['compile_program'](src,ENV,base/'candidate.dashboard')
        ensure(source!=ref['source'] and program!=ref['program'],'no changes')
        print('Собран кандидат',source,program,flush=True)
        pkg=src/'internal/broker'
        for name in ('venue','faults'):
            target=pkg/('lost_'+name+'_test.go')
            target.write_bytes(subprocess.check_output(['gofmt'],input=(HERE/(name+'.go.in')).read_bytes()))
        for args in (['vet'],['test','-c','-ldflags=-s -w','-o',str(base/'broker.test')]):
            prev['reader'].compile_offline(src,args+['-race','-trimpath','-p','2','-mod=readonly','./internal/broker'],ENV)
    print('Собраны тесты адаптера',flush=True)
    (base/'candidate.json').write_text(json.dumps(dict(program=program,source=source)))


def inspect_candidate(base):
    pins=json.loads((base/'candidate.json').read_bytes())
    ensure(stage.digest((base/'candidate.dashboard').read_bytes())==pins['program'],'wrong program')
    return pins


def integration(base):
    inspect_candidate(base)
    with tempfile.TemporaryDirectory(dir=base,prefix='integration-') as folder:
        src=Path(folder)/'source'
        shutil.copytree(base/'stand',src)
        change(src)
        (src/'internal/broker/lost_venue.go').write_bytes(subprocess.check_output(
            ['gofmt'],input=(HERE/'venue.go.in').read_bytes()))
        (src/'lost_test.go').write_bytes(subprocess.check_output(
            ['gofmt'],input=(HERE/'account.go.in').read_bytes()))
        f=src/'transition_test.go'
        s=f.read_text()
        for mark,value in [
            ('type stagedBroker struct {','type stagedBroker struct {\n reviewMode bool'),
            ('x := broker.SubmissionObservation{RequestID: req.RequestID,', '''if b.reviewMode && b.lookup!="missing" && b.lookup!="old" && b.lookup!="foreign" && b.lookup!="different" {
                    return b.venueForReview(req,"immediate").Client.LookupSubmission(ctx,req)
                }
                x := broker.SubmissionObservation{RequestID: req.RequestID,'''),
            ('"google.golang.org/grpc/codes"', '"github.com/google/uuid"\n"google.golang.org/grpc/codes"'),
            ('b.sale.Order.ID != "exchange-"+b.sale.Request.RequestID','!strings.HasPrefix(b.sale.Order.ID,"venue-")'),
            ('ID: "exchange-" + req.RequestID, Ticker:', 'ID:"venue-"+uuid.NewString(), Ticker:'),
            ('case "lost":\n\t\tb.advance(5, b.bid)','case "lost","rescued":\n\t\tb.advance(5, b.bid)'),
            ('local == 5 && b.kind != "wait"', 'local == 5 && b.kind != "wait" && b.kind!="rescued"'),
            ('if b.kind == "split" || b.kind == "status" {','if b.kind == "split" || b.kind == "status" || b.kind=="rescued" {'),
            ('a.FilledShares != 2*fills','a.FilledShares != 5*fills'),
            ('save("unresolved")','b.checkSaleReview(t,e,financial)\nsave("unresolved")'),
            ('return b.workflowTestBroker.AccountSnapshot()', '''s,err:=b.workflowTestBroker.AccountSnapshot()
                switch b.lookup {
                case "remaining":s.Positions=[]broker.Position{{Ticker:"SBER",Qty:1,AvgPrice:100}}
                case "foreign_snapshot":s.AccountID="other"
                case "stale_snapshot":s.RetrievedAt=s.RetrievedAt.Add(-time.Minute)
                }
                return s,err''')]:
            s=replace(s,mark,value)
        f.write_bytes(subprocess.check_output(['gofmt'],input=s.encode()))
        tests(src,base/'engine.test')
    print('Собрана проверка движка и адаптера',flush=True)


def adapter(base):
    with tempfile.TemporaryDirectory(dir=base) as tmp:
        out=subprocess.run(['/usr/bin/sandbox-exec','-p','(version 1)(allow default)(deny network*)(deny file-write*)',
            str(base/'broker.test'),'-test.run=^TestLostSale$','-test.v','-test.timeout=2m'],
            cwd=tmp,env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',GORACE='atexit_sleep_ms=0',TMPDIR=tmp),
            capture_output=True,text=True,timeout=135)
        logs=out.stdout+out.stderr
        if out.returncode or 'DATA RACE' in logs or '--- SKIP' in logs:
            print([s.strip()[:125] for s in logs.splitlines() if re.match(
                r'^\s*(?:lost_\w+.go:\d+:|--- FAIL:|panic:|sandbox-exec:|WARNING: DATA RACE)',s)][:16],flush=True)
            raise ValueError('broker tests failed')
        passed=re.findall(r'(?m)^\s*--- PASS: TestLostSale/(\w+) ',logs)
        ensure(len(passed)==len(set(passed))==46 and '--- PASS: TestLostSale ' in logs,'scope '+str(len(passed)))
        print('Сценариев адаптера',len(passed),flush=True)
        return sorted(passed)


def account(base,program,case):
    path,lost,manual=case
    flag='manual' if manual else 'auto'
    mode=('lost_restart_' if lost else 'rescued_confirm_')+flag
    key=path+'_'+mode
    bid=D('100.70' if path=='peak' else '99.83')
    gross=bid*5
    fee=gross*D('.0005')
    net=gross-500-D('.25')-fee
    cash=format(10000+net,'.8f')
    label=str(manual).lower()
    expected={'buy':'buy 5 1 5 9499.75000000 1','arm':'arm 6 0 5 9499.75000000 2',
              'send':f'send 1 0 {cash} 4 {label}','settle':f'settle 0 0 {cash} 5 {label}',
              'again':f'again 0 0 {cash} 6 {label}'}
    with tempfile.TemporaryDirectory(dir=base,prefix='sale-') as folder:
        w=Path(folder)
        sealed={}
        for step,receipt in expected.items():
            before=prev['inventory'](w)
            old=step=='buy'
            out,_=prior['invoke'](base/('original.test' if old else 'engine.test'),w,
                stage.BINARY if old else program,[prior['NAME']],step,path,
                'control' if step in ('buy','arm') else mode)
            ensure(re.findall(r'(?m)^transition (.+)$',out)==[receipt],'transition '+key+' '+step)
            after=prev['inventory'](w)
            ensure(all(after.get(k)==v for k,v in sealed.items()),'modified sealed records')
            new={k:v for k,v in after.items() if k.startswith('segment-'+step+'/')}
            ensure(sum(k.endswith('/events.jsonl') for k in new)==(2 if step=='send' else 1),'journal count')
            sealed.update(new)
            dispatch=re.findall(r'(?m)^dispatch (.+)$',out)
            calls=f'1 2 1 {int(not lost)}'
            ensure(dispatch==([calls] if step=='send' else []),'dispatch reads')
            preview=re.findall(r'(?m)^preview (.+)$',out)
            reviewed=lost and step in ('settle','again')
            ensure(preview==([f'5 {gross:.8f} {fee:.8f} {net:.8f} 15'] if reviewed else []),'unexpected preview')
            if step=='send':
                ensure((after['engine.json.fills.jsonl']==before['engine.json.fills.jsonl'])==lost,
                       'wrong local effect')
            if step in ('settle','again'):
                for k in ('order.json','venue.bin','engine.json.fills.jsonl','engine.json.submissions.jsonl',
                          'engine.json.entry-preflights.jsonl','engine.json.runtime-settings.json'):
                    ensure(before[k]==after[k],'financial replay or update during inspection')
                ensure(any(k.endswith('/opening.json') for k in new)!=lost,'unresolved opening')
    ensure(not w.exists(),'account remains')
    print('Проверен',key,flush=True)
    return key,dict(posts=1,brokerShares=0,localShares=5 if lost else 0,booked=int(not lost),
                    held=lost,restarts=2,reviews=2 if lost else 0,invalidReviews=30 if lost else 0,
                    cashRub=cash,grossRub=format(gross,'.8f'),feeRub=format(fee,'.8f'),
                    estimatedNetRub=format(net,'.8f'),realizedRub=None if lost else format(net,'.8f'))


def regression(base,name,files):
    names=[]
    for pattern in files:
        paths=sorted((base/'stand').glob(pattern))
        ensure(paths,'missing test source')
        for f in paths:
            names+=re.findall(r'^func (Test[A-Za-z0-9_]+)\(t \*testing.T\)',f.read_text(),re.M)
    ensure(len(names)==len(set(names)) and len(names)>25,'test selection')
    with tempfile.TemporaryDirectory(dir=base,prefix='checks-') as temp:
        policy=f'(version 1)(allow default)(deny network*)(deny file-write* (require-not (subpath "{temp}")))'
        proc=subprocess.run(['/usr/bin/sandbox-exec','-p',policy,str(base/(name+'.test')),
            '-test.run=^('+'|'.join(names)+')$','-test.v','-test.timeout=5m'],
            cwd=temp,env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',GORACE='atexit_sleep_ms=0',TMPDIR=temp),
            capture_output=True,text=True,timeout=320)
        output=proc.stdout+proc.stderr
        passes=re.findall(r'(?m)^\s*--- PASS: (\S+) ',output)
        problems=re.findall(r'(?m)^\s*--- (?:SKIP|FAIL): (\S+) ',output)
        if proc.returncode or 'DATA RACE' in output or problems:
            raise ValueError('regressions '+name+' '+str([s.split('/')[0] for s in problems][:5]))
        ensure(set(names)=={s for s in passes if '/' not in s},'incomplete selection')
        print('Проверки',name,len(names),len(passes),flush=True)
        return dict(functions=len(names),checks=len(passes))


def regress(base):
    broker=['internal/broker/'+s+'_test.go' for s in ('submission_lookup','submission_context','submission',
            'sandbox_day_orders','order_contract','guard_revocation')]
    engine=['engine_submission*_test.go','web_reconciliation_test.go']
    return dict(broker=regression(base,'broker',broker),engine=regression(base,'engine',engine))


def extended(base):
    program=inspect_candidate(base)['program']
    seen=set()
    for names in (prior['FOCUS'],prior['PRIOR']):
        with tempfile.TemporaryDirectory(dir=base,prefix='regression-') as folder:
            _,passed=prior['invoke'](base/'engine.test',Path(folder),program,names)
            ensure(not seen.intersection(passed),'duplicate regression')
            seen.update(passed)
        ensure(not Path(folder).exists(),'regression folder remains')
    ensure(len(seen)==728,'extended regressions')
    print('Пройдены 728 дополнительных проверок',flush=True)


def run(base):
    pins=inspect_candidate(base)
    faults=adapter(base)
    checks=regress(base)
    cases=[(path,lost,manual) for path in ('peak','rebound') for lost in (False,True) for manual in (False,True)]
    with ThreadPoolExecutor(2) as pool:
        accounts=dict(pool.map(lambda case:account(base,pins['program'],case),cases))
    ensure(len(accounts)==8 and not list(base.glob('sale-*')),'incomplete run')
    for key,value in accounts.items():
        k=key.replace('rescued_confirm','lost_restart')
        ensure(value['cashRub']==ref['unresolved'][k]['cashRub'],'unexpected change in cash')
    return dict(**pins,baseline=ref['program'],accounts=accounts,adapter=faults,regressions=checks,
                installed=False,network=False,executionAuthorized=False,validatedOOS=False,race=True,vet=True)


if __name__=='__main__':
    args=sys.argv[1:]
    if args in ([],['--save']):
        build()
    base=check()
    if args==['probe']:
        candidate(base)
    elif args==['test']:
        adapter(base)
        integration(base)
    elif args==['sample']:
        program=inspect_candidate(base)['program']
        with ThreadPoolExecutor(2) as pool:
            print(dict(pool.map(lambda v:account(base,program,('peak',v,False)),(False,True))))
    elif args==['verify']:
        regress(base)
    elif args in ([],['--save'],['save']):
        if args!=['save']:
            candidate(base)
            integration(base)
            extended(base)
        content=(json.dumps(run(base),indent=2,sort_keys=True)+'\n').encode()
        f=DOC/'lost.json'
        if args:
            with f.open('xb') as out:
                out.write(content)
        else:
            ensure(f.read_bytes()==content,'different outcome')
        print('Сверены варианты потери ответа и два перезапуска для восьми счетов.')
    else:
        raise ValueError('unknown mode')
