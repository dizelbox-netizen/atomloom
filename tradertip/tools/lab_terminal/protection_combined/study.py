"""Exercise one broker operation backed by multiple executions, on a sealed r807 test tree."""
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
spec=importlib.util.spec_from_file_location('prior_parts',HERE.parent/'protection_parts/study.py')
parts=importlib.util.module_from_spec(spec)
spec.loader.exec_module(parts)
old,late,stage,inventory,ensure=parts.old,parts.late,parts.stage,parts.inventory,parts.ensure
DOC=old.EV/'protection-combined-2026-12-21'
PARENT=json.loads((parts.DOC/'parts.json').read_bytes())
PROTOCOL='1be72ffbedcb3362e7790b3bc7c65e9590d1ac7a79b4f6f8986a7681c249dbf8'


def edit(path,changes):
    text=path.read_text()
    for before,after in changes:
        text=old.replace(text,before,after)
    path.write_bytes(subprocess.check_output(['gofmt'],input=text.encode()))


def install(src,name,output):
    (src/output).write_bytes(subprocess.check_output(['gofmt'],input=(HERE/(name+'.go.in')).read_bytes()))


def extra(src):
    parts.extra(src)
    if not (src/'transition_test.go').exists():
        ensure(old.source_id(inventory(src))==PARENT['source'],'parent source changed')
    install(src,'combined','internal/broker/sandbox_combined.go')
    install(src,'inspect','engine_combined_review.go')
    # Both methods share the native request lookup, repeated lookup by exchange
    # number, order validation and pagination. Preserve the old one-fill gate.
    entry='func (t *Tinkoff) ReadSandboxSettlement(parent context.Context, r OrderRequest, posted time.Time, first SubmissionObservation, opening float64) (SandboxSettlement, error) {'
    edit(src/'internal/broker/sandbox_settlement.go',[
        (entry,entry+'''
            return t.readSandboxSettlement(parent,r,posted,first,opening,nil)
        }
        func (t *Tinkoff) readSandboxSettlement(parent context.Context,r OrderRequest,posted time.Time,first SubmissionObservation,opening float64,combined *SandboxCombined)(SandboxSettlement,error){'''),
        ('''len(s.Stages) != 1 ||
		s.Stages[0] == nil || s.Stages[0].Price == nil || s.Stages[0].Quantity != sent.Quantity ||''',
         '''(combined==nil && (len(s.Stages)!=1 || s.Stages[0]==nil || s.Stages[0].Price==nil || s.Stages[0].Quantity!=sent.Quantity)) ||
         (combined!=nil && (len(s.Stages)<2 || len(s.Stages)>4096)) ||'''),
        ('if sale == nil || fee == nil ||', '''if combined!=nil {
            value,problem:=verifyCombinedSale(ctx,r,posted,first,opening,s,info.Lot,sale,fee,docs,through,ev.FinishedAt)
            if problem!=nil{return blank,bad}
            *combined=value
            return value.settlement,nil
        }
        if sale == nil || fee == nil ||''')])
    edit(src/'engine_late_review.go',[
        ('reader, ok := e.br.(sandboxSettlementReader)\n\tif !ok || !e.sandboxFormulaMode()', '''reader,ok:=e.br.(sandboxSettlementReader)
            if !ok{return stop}
            return e.inspectSaleUsing(parent,in,reader)
        }
        func (e *Engine) inspectSaleUsing(parent context.Context,in runtimeChainInputs,reader sandboxSettlementReader) lateSaleReview {
            stop:=lateSaleReview{sandboxSaleReview:sandboxSaleReview{Status:"unresolved",ReadOnly:true,RequiresReconciliation:true}}
            if reader==nil || !e.sandboxFormulaMode()'''),
        ('snap.Cash != result.Cash || snap.Equity != snap.Cash','snap.Cash != result.Cash || snap.AvailableCash != snap.Cash || snap.Equity != snap.Cash')])


compile_tests=parts.original_compile


def fixtures(src,target):
    install(src,'venue','internal/broker/combined_venue.go')
    install(src,'combined_test','combined_test.go')
    compile_tests(src,target)


def templates():
    result=parts.templates()
    result.update({'combined/'+p.name:stage.digest(p.read_bytes()) for p in HERE.glob('*.go.in')})
    return result


late.templates=templates


def compile_all(base):
    original=old.tests
    build=parts.original_compile
    try:
        late.extra=extra
        late.compile_tests=parts.fixtures
        parts.original_compile=fixtures
        late.compile_late(base)
    finally:
        old.tests=original
        parts.original_compile=build
        late.extra=parts.original_extra
        late.compile_tests=parts.original_compile


def invoke(base,pin,folder,phase,path,mode):
    if phase in ('buy','arm','send'):
        return parts.invoke(base,pin,folder,phase,path,mode)
    out,_=old.prior['invoke'](base/'late.test',folder,pin,['TestCombinedSale'],phase,path,mode)
    return out


def account(base,pin,case):
    path,flag,revision=case
    mode='lost_restart_'+flag+'_'+revision
    key='_'.join(case)
    bid=D('100.70') if path=='peak' else D('99.83')
    partial=D('9499.75')+bid*2*D('.9995')
    gross=bid*2+(bid+D('.05'))*3
    fee=gross*D('.0005')
    adjusted=fee+(D('.01') if revision=='up' else D('-.01'))
    net=gross-D('500.25')-fee
    new_net=gross-D('500.25')-adjusted
    amounts=[format(n,'.8f') for n in (gross,fee,adjusted,net,new_net)]
    with tempfile.TemporaryDirectory(dir=base,prefix='combined-') as folder:
        root=Path(folder)
        src=root/'original'
        src.mkdir()
        expected=['buy 5 1 5 9499.75000000 1','arm 6 0 5 9499.75000000 2',
                  f'send 1 3 {partial:.8f} 4 {str(flag=="manual").lower()}']
        for phase,line in zip(('buy','arm','send'),expected,strict=True):
            out=invoke(base,pin,src,phase,path,mode)
            ensure(re.findall(r'(?m)^transition (.+)$',out)==[line],'transition '+phase)
            ensure(re.findall(r'(?m)^dispatch (.+)$',out)==(['1 2 1 0'] if phase=='send' else []),'posting')
        original=inventory(src)
        work=root/'working'
        shutil.copytree(src,work)
        for phase in ('audit','apply','restart','restart'):
            before=inventory(work)
            out=invoke(base,pin,work,phase,path,mode)
            after=inventory(work)
            ensure(inventory(src)==original and all(after.get(k)==v for k,v in original.items()
                   if k!='engine.json.holds.jsonl'),'original changed')
            ensure(after['engine.json.holds.jsonl']!=before['engine.json.holds.jsonl'],'startup hold')
            if phase=='audit':
                lines=re.findall(r'(?m)^combined (.+)$',out)
                ensure(lines==[' '.join(amounts)+' 98 17'],'review results '+str(lines))
                ensure(set(original)==set(after),'unexpected audit writes')
                continue
            ensure(re.findall(r'(?m)^combined-books (.+)$',out)==[phase+' 2'],'book count')
            for name in ('original_view','adjusted_view'):
                prefix=name+'/engine.json'
                trades=[k for k in after if k.startswith(name+'/trades/') and k.endswith('.json')]
                ensure(len(trades)==1,'closed trade count')
                for k in (prefix+'.fills.jsonl',prefix+'.fee-observations.jsonl',trades[0]):
                    ensure(k in after and (phase=='apply' or before[k]==after[k]),'repeated accounting')
    ensure(not root.exists(),'leftover account')
    print('Сверена общая комиссия',key,flush=True)
    return key,dict(zip(('gross','fee','revisedFee','net','revisedNet'),amounts),
            posts=1,saleOperations=1,executions=2,feeDebits=1,shares=5,ledgerRecordsPerCopy=1,
            closesPerCopy=1,views=2,restarts=2,invalidBroker=98,invalidEngine=17,confirmedTiedTimes=True,
            partialRejected=True,feeAllocatedToLegs=False,revisionAppliedToOriginal=False,
            originalIntact=True,held=True,revisionObservations=1)


def run(base):
    pins=late.pins(base)
    cases=[(p,f,r) for p in ('peak','rebound') for f in ('auto','manual') for r in ('up','down')]
    with ThreadPoolExecutor(2) as pool:
        rows=dict(pool.map(lambda c:account(base,pins['program'],c),cases))
    ensure(len(rows)==8 and not list(base.glob('combined-*')),'coverage')
    ref=parts.run(base)
    for k in ('accounts','regressions','extended','singleSaleChecks'):
        ensure(ref[k]==PARENT[k],'regression '+k)
    return dict(**pins,accounts=rows,baseline=PARENT['program'],protocol=PROTOCOL,regressions=ref['regressions'],
                extended=ref['extended'],singleSaleChecks=ref['singleSaleChecks'],separateFees=len(ref['accounts']),
                vet=True,race=True,network=False,installed=False,executionAuthorized=False,validatedOOS=False)


if __name__=='__main__':
    args=sys.argv[1:]
    ensure(__debug__ and stage.digest((DOC/'PROTOCOL.md').read_bytes())==PROTOCOL,'protocol changed')
    ensure(args in ([],['build'],['sample'],['verify'],['save'],['regress']),'arguments')
    if not args:
        old.build()
        old.candidate(old.check())
    base=old.check()
    if not args or args==['build']:
        compile_all(base)
    if args==['sample']:
        account(base,late.pins(base)['program'],('peak','auto','up'))
    elif args==['regress']:
        parts.run(base)
    elif args!=['build']:
        body=(json.dumps(run(base),sort_keys=True,indent=2)+'\n').encode()
        path=DOC/'combined.json'
        if args==['save']:
            with path.open('xb') as f:
                f.write(body)
        else:
            ensure(path.read_bytes()==body,'different combined result')
        print('Сверены общие комиссии на восьми счетах и прежние проверки.')
