"""Reconcile executions in separate processes on private copies of a sandbox fixture."""
from concurrent.futures import ThreadPoolExecutor
from decimal import Decimal as D
from pathlib import Path
import importlib.util
import json
import re
import shutil
import subprocess
import sys
import tempfile

HERE=Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location('prior_late',HERE.parent/'protection_late/study.py')
late=importlib.util.module_from_spec(spec)
spec.loader.exec_module(late)
old,stage,ensure,inventory=late.old,late.stage,late.ensure,late.inventory
DOC=old.EV/'protection-parts-2026-12-21'
REF=json.loads((late.DOC/'late.json').read_bytes())
original_extra,original_compile,original_templates=late.extra,late.compile_tests,late.templates


def install(src,name,dest):
    (src/dest).write_bytes(subprocess.check_output(['gofmt'],input=(HERE/(name+'.go.in')).read_bytes()))


def extra(src):
    original_extra(src)
    if not (src/'transition_test.go').exists():
        ensure(old.source_id(inventory(src))==REF['source'],'changed single-sale baseline')
    install(src,'parts','internal/broker/sandbox_parts.go')
    install(src,'inspect','engine_parts_review.go')


def fixtures(src,target):
    install(src,'venue','internal/broker/parts_tape.go')
    install(src,'parts_test','parts_test.go')
    def edit(name,changes):
        f=src/name
        s=f.read_text()
        for a,b in changes:
            s=old.replace(s,a,b)
        f.write_bytes(subprocess.check_output(['gofmt'],input=s.encode()))
    edit('transition_test.go',[
        ('type stagedBroker struct {','type stagedBroker struct {\n tape *broker.PartsTape'),
        ('strings.TrimSuffix(mode, "_next")','strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(mode,"_next"),"_up"),"_down")'),
        ('b.advance(5, b.bid)','''if strings.HasSuffix(os.Getenv("MODE"),"_up") || strings.HasSuffix(os.Getenv("MODE"),"_down"){
            b.advance(2,b.bid)
        }else{b.advance(5,b.bid)}''')])
    edit('lost_test.go',[
        ('broker.RecordSaleOperations(r.Shares,','broker.RecordSaleOperations(b.sale.Order.FilledShares,'),
        ('return venue\n','if b.tape!=nil {venue.State=proto.Clone(b.tape.State).(*pb.OrderState)}\nreturn venue\n')])
    edit('internal/broker/lost_venue.go',[
        ('o.FilledShares != req.Shares ||','o.FilledShares != req.Shares && !(fault=="no_day" && o.FilledShares==2 && req.Shares==5 && lot==1) ||'),
        ('return nil, status.Error(codes.DeadlineExceeded, "simulated lost acknowledgement")','''if o.FilledShares!=req.Shares {
        v.State.LotsExecuted=int64(o.FilledShares)
        v.State.Stages[0].Quantity=v.State.LotsExecuted
        v.State.ExecutionReportStatus=pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_PARTIALLYFILL
        }
        return nil, status.Error(codes.DeadlineExceeded,"simulated lost acknowledgement")''')])
    original_compile(src,target)


def templates():
    result=original_templates()
    result.update({'parts/'+p.name:stage.digest(p.read_bytes()) for p in HERE.glob('*.go.in')})
    return result


late.templates=templates


def compile_parts(base):
    # The established runner stages the old lost-response path and both
    # previous test suites in TT_BUILD_DIR. Add the split path only here.
    try:
        late.extra=extra
        late.compile_tests=fixtures
        late.compile_late(base)
    finally:
        late.extra=original_extra
        late.compile_tests=original_compile


def invoke(base,pin,w,phase,path,mode):
    buy=phase=='buy'
    init=phase in ('buy','arm','send')
    out,_=old.prior['invoke'](base/('original.test' if buy else 'late.test'),w,
        stage.BINARY if buy else pin,[old.prior['NAME'] if init else 'TestSandboxParts'],phase,path,
        'control' if phase in ('buy','arm') else mode)
    return out


def account(base,pin,case):
    path,flag,revision=case
    mode='lost_restart_'+flag+'_'+revision
    name=path+'_'+flag+'_'+revision
    bid=D('100.70' if path=='peak' else '99.83')
    first=bid*2
    left=D('9499.75')+first*D('.9995')
    gross=first+(bid+D('.05'))*3
    fee=gross*D('.0005')
    adjusted=fee+(D('.01') if revision=='up' else D('-.01'))
    net=gross-D('500.25')-fee
    new_net=gross-D('500.25')-adjusted
    amounts=[format(n,'.8f') for n in (left,gross,fee,adjusted,net,new_net)]
    with tempfile.TemporaryDirectory(dir=base,prefix='parts-account-') as tmp:
        root=Path(tmp)
        src=root/'immutable'
        src.mkdir()
        expected=['buy 5 1 5 9499.75000000 1','arm 6 0 5 9499.75000000 2',
                  f'send 1 3 {left:.8f} 4 {str(flag=="manual").lower()}']
        for phase,receipt in zip(('buy','arm','send'),expected):
            out=invoke(base,pin,src,phase,path,mode)
            ensure(re.findall(r'(?m)^transition (.+)$',out)==[receipt],'transition '+phase)
            ensure(re.findall(r'(?m)^dispatch (.+)$',out)==(['1 2 1 0'] if phase=='send' else []),'posting')
        original=inventory(src)
        w=root/'working'
        shutil.copytree(src,w)
        for phase in ('audit','first','last','repeat'):
            before=inventory(w)
            out=invoke(base,pin,w,phase,path,mode)
            after=inventory(w)
            ensure(inventory(src)==original,'source account changed')
            ensure(all(after.get(k)==v for k,v in original.items() if k!='engine.json.holds.jsonl'),'review wrote original')
            ensure(after['engine.json.holds.jsonl']!=before['engine.json.holds.jsonl'],'startup did not reaffirm hold')
            if phase=='audit':
                lines=re.findall(r'(?m)^series (.+)$',out)
                ensure(lines==['2 3 0 '+' '.join(amounts)+' 78 10'],'unexpected figures '+str(lines))
                ensure(set(after)==set(original),'unexpected audit writes')
                continue
            ensure(re.findall(r'(?m)^books (.+)$',out)==[phase+' 2'],'ledger')
            for book in ('first_view','fee_view'):
                f=book+'/engine.json.fills.jsonl'
                suffix=[k for k in after if k.startswith(book+'/trades/') and k.endswith('.json')]
                ensure(len(suffix)==int(phase!='first'),'closed record count')
                if phase=='repeat':
                    fee_log=book+'/engine.json.fee-observations.jsonl'
                    ensure(before[f]==after[f] and before[suffix[0]]==after[suffix[0]] and
                           before[fee_log]==after[fee_log],'duplicate')
                else:
                    ensure(before.get(f)!=after[f],'missing fill')
    ensure(not root.exists(),'leftover data')
    print('Проверен',name,flush=True)
    return name,dict(zip(('partialCash','gross','fee','revisedFee','net','revisedNet'),amounts),
        posts=1,executions=2,remaining=[3,0],revisionDay=1,invalidBroker=78,invalidEngine=10,
        originalIntact=True,held=True,independentCopies=2,closesPerCopy=1,rerunAdded=0,
        feeRevisionObservations=1,revisionAppliedToOriginal=False)


def run(base):
    pins=late.pins(base)
    cases=[(p,f,r) for p in ('peak','rebound') for f in ('auto','manual') for r in ('up','down')]
    with ThreadPoolExecutor(2) as pool:
        rows=dict(pool.map(lambda c:account(base,pins['program'],c),cases))
    ensure(len(rows)==8 and not list(base.glob('parts-account-*')),'missing accounts')
    late.sample(base)
    checks=old.regression(base,'late',['engine_submission*_test.go','web_reconciliation_test.go','engine_fee*_test.go'])
    seen=set()
    for names in (old.prior['FOCUS'],old.prior['PRIOR']):
        with tempfile.TemporaryDirectory(dir=base) as folder:
            _,passed=old.prior['invoke'](base/'late.test',Path(folder),pins['program'],names)
            ensure(not seen.intersection(passed),'duplicate regression')
            seen.update(passed)
    ensure(len(seen)==728,'incomplete suite')
    return dict(**pins,baseline=REF['program'],accounts=rows,regressions=checks,extended=len(seen),
                singleSaleChecks=2,network=False,installed=False,executionAuthorized=False,validatedOOS=False,vet=True,race=True)


if __name__=='__main__':
    args=sys.argv[1:]
    if not args:
        old.build()
        old.candidate(old.check())
    base=old.check()
    if not args or args==['test']:
        compile_parts(base)
    if args==['sample'] or args==['probe']:
        case=('peak','auto','up') if args==['sample'] else ('rebound','manual','down')
        account(base,late.pins(base)['program'],case)
    elif not args or args in (['save'],['verify']):
        data=(json.dumps(run(base),sort_keys=True,indent=2)+'\n').encode()
        f=DOC/'parts.json'
        if args==['save']:
            with f.open('xb') as out:
                out.write(data)
        elif not args:
            ensure(data==f.read_bytes(),'changed result')
        print('Сверены восемь счетов с двумя исполнениями и изменением комиссии.')
    elif args!=['test']:
        raise ValueError('unknown argument')
