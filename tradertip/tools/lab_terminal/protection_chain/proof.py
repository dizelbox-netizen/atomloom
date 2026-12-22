"""Match one synthetic round trip to its posted requests, day RPC, operations and journal."""
from concurrent.futures import ThreadPoolExecutor
from itertools import product
import gzip,base64
from datetime import datetime as dt
from decimal import Decimal as D

from pathlib import Path
import json,runpy,sys,shutil,tempfile,subprocess,signal
HERE=Path(__file__).resolve().parent
p=runpy.run_path(str(HERE.parent/'protection_skew/proof.py'))
q,prev,stage,ensure=(p[k] for k in ('q','prev','stage','ensure'))
trial=q['q']
day=runpy.run_path(str(HERE.parent/'protection_day/proof.py'))
EV=stage.ROOT/'docs/ui-audit/evidence'
CODE=p['OLD']['versions']['forward']['program']
ROOTS=('reader','forward')


def cc(root,env,name,src,pkg='.'):
    prev['reader'].compile_offline(src,['test','-p','2','-vet=off','-c','-race','-trimpath','-ldflags=-s -w',
        '-mod=readonly','-o',str(root/(name+'.test')),pkg],env)


def prepare(root):
    src=stage.stage(root/'reader')
    other,identity=p['build']['prepare'](root,'forward')
    ensure(q['source_id'](prev['inventory'](src))==stage.SOURCE and identity==p['OLD']['versions']['forward']['source'],'source')
    q['fixture'](src,'reader')
    trial['fixture'](other)
    return src,other


def instrument(src,name):
    replace=trial['replace']
    f=src/('transition_fixture_test.go' if name=='reader' else 'transition_test.go')
    s=f.read_text()
    if name=='reader':
        s=replace(s,'return &broker.Order{ID: "exchange-"','result := &broker.Order{ID: "exchange-"')
        s=replace(s,'Status: broker.StatusFilled}, nil','''Status: broker.StatusFilled}
        retainReceipt(b.t,"bought.json",req,*result,price,b.cash,b.quantity)
        return result,nil''')
    else:
        s=replace(s,'copy := b.sale.Order\n\treturn &copy, nil','''retainReceipt(b.t,"sold.json",req,b.sale.Order,b.bid,b.cash,b.quantity)
        copy := b.sale.Order
        return &copy,nil''')
        s=replace(s,'b.sale.Order.Status = statusCanceled\n\t}\n\treturn nil','''b.sale.Order.Status = statusCanceled
        }
        retainReceipt(b.t,"cancelled.json",b.sale.Request,b.sale.Order,b.sale.InitialPrice+.05,b.cash,b.quantity)
        return nil''')
    f.write_bytes(subprocess.check_output(['gofmt'],input=s.encode()))
    day['install'](src,{'bridge_test.go':subprocess.check_output(['gofmt'],input=(HERE/'receipt.go.in').read_bytes())})


def pair_test():
    source=(day['HERE']/'capture_test.go.in').read_text()
    code=source[source.index('marshal :='):source.index('for _, fault :=')]
    code=trial['replace'](code,'kind + ".pair.json"','"day.json"')
    code=trial['replace']((HERE/'pair.go.in').read_text(),'// CAPTURE',code)
    return subprocess.check_output(['gofmt'],input=code.encode())

def review_test(src):
    source=(src/'internal/reconciliation/sources_test.go').read_text()
    code=source[source.index('c := broker.AccountEvidence{'):source.index('if edit != nil {')]
    i=code.index('Items: []*pb.OperationItem{')
    j=code.index('}), portfolio("after")',i)
    code=code[:i]+'Items: items'+code[j:]
    code=trial['replace']((HERE/'review.go.in').read_text(),'// ACCOUNT_DOCUMENTS',code.replace("observed","observedAt"))
    return subprocess.check_output(['gofmt'],input=code.encode())

BASE=json.loads((EV/'protection-cancel-2026-12-20/checks.json').read_bytes())['cases']['fixed']
CASES={'_'.join(c):c for c in product(('peak','rebound'),('auto','manual'),('nofee','feeidentity'))}
FILLS='engine.json.fills.jsonl'
SUB='engine.json.submissions.jsonl'
TESTS=['otherPair','otherOrder','otherClient','otherFill','timestamp','quantity','status','link','pin']


def open_case(root,base,key):
    work=base/key
    work.mkdir()
    path,manual,kind=CASES[key]
    trial['prepare'](root,work,path,manual,CODE,'forward')
    saved={f:'before-'+f for f in ('exchange.json','order.json',FILLS)}
    for f,name in saved.items():
        shutil.copyfile(work/f,work/name)
    name,out=trial['examine'](root,work,'forward',path,manual,kind,CODE)
    ensure(name==key and out==BASE[key],key+' settlement')
    prior=prev['inventory'](work)
    log=day['execute'](root/'pair.test',work,'^TestChainDay$')
    ensure(prev['passes'](log)==['TestChainDay'],'day projection')
    snapshot=prev['inventory'](work)
    ensure(snapshot.pop('day.json') and snapshot==prior,'day capture changed account')


def review_case(root,base,key):
    work=base/key
    foreign=base/key.replace('_auto_','_manual_') if '_auto_' in key else base/key.replace('_manual_','_auto_')
    for f,name in [('day.json','other.json'),(FILLS,'other.jsonl')]:
        ensure((work/f).read_bytes()!=(foreign/f).read_bytes(),'same identifiers')
        shutil.copyfile(foreign/f,work/name)
    prior=prev['inventory'](work)
    log=day['execute'](root/'review.test',work,'^TestChainReview$')
    ensure(prev['passes'](log)==sorted(['TestChainReview']+['TestChainReview/'+s for s in TESTS]),'review tests')
    after=prev['inventory'](work)
    ensure({k:v for k,v in after.items() if k!='result.json' and not k.startswith('archive/')}==prior,'account changed')
    names=['day.json','result.json','bought.json','sold.json','cancelled.json','exchange.json','order.json','before-order.json',
           'before-exchange.json','before-'+FILLS,'settle.json','again.json',SUB,FILLS,'engine.json.holds.jsonl']
    data={name:(work/name).read_text() for name in names}
    for seg in ('buy','send'):
        pieces=sorted((work/('segment-'+seg)).rglob('events.jsonl'))
        for i,f in enumerate(pieces):
            data[f'{seg}-{i}.jsonl']=f.read_text()
    manifest,=(work/'archive/captures').glob('*.json')
    data['manifest.json']=manifest.read_text()
    for obj in (work/'archive/objects').glob('*.json'):
        data[obj.name]=obj.read_text()
    return key,data


def run(root):
    ensure(shutil.disk_usage(root).free>4.16*2**30,'disk reserve')
    with tempfile.TemporaryDirectory(dir=root,prefix='chain-') as tmp, ThreadPoolExecutor(max_workers=2) as pool:
        base=Path(tmp)
        list(pool.map(lambda key:open_case(root,base,key),CASES))
        cases=dict(pool.map(lambda key:review_case(root,base,key),CASES))
    ensure(not base.exists(),'temporary accounts remain')
    return cases


def summarize(cases):
    ensure(cases.keys()==CASES.keys(),'coverage')
    ids=set()
    rows={}
    def pin(s):
        return stage.digest(s.encode())
    def at(event):
        return dt.fromisoformat(event['At'] if 'At' in event else event['at'])
    def amount(x):
        return D(str(x)).quantize(D('0.000000001'))
    def rub(x):
        ensure(x['currency']=='rub','currency')
        return D(x.get('units','0'))+D(x.get('nano',0))/10**9
    for key,(path,manual,mode) in CASES.items():
        raw=cases[key]
        def doc(k):
            return json.loads(raw[k+'.json'])
        def lines(k):
            return list(map(json.loads,raw[k].splitlines()))
        a,s,z=map(doc,['bought','sold','cancelled'])
        ensure(at(a)<at(s)<at(z) and at(a).date().isoformat()==at(z).date().isoformat()=='2030-11-05','times')
        for prefix,r in [('before-',s),('',z)]:
            sale,acct=doc(prefix+'order'),doc(prefix+'exchange')
            ensure(sale['Request']==r['Request']==s['Request'] and sale['Order']==r['Order'] and
                   sale['InitialPrice']==s['Price'] and acct['Qty']==r['Qty'] and acct['Orders']==2 and
                   amount(acct['Cash'])==amount(r['Cash']),'durable venue')
        reqs,fills=lines(SUB),lines(FILLS)
        ensure(len(reqs)==4 and len(fills)==3 and lines('before-'+FILLS)==fills[:2],'journal size')
        for j,r in enumerate([a,s]):
            intent,ack=reqs[2*j:2*j+2]
            client=r['Request']['requestId']
            order=r['Order']['id']
            ensure(client not in ids and order=='exchange-'+client and r['Request']==intent['request'] and
                client==intent['id']==ack['id'] and intent['brokerBound'] and intent['accountSHA256']==pin('fixture') and
                not intent['done'] and ack['done'] and ack['brokerOrderId']==order and at(intent)<at(r)==at(ack),'intent')
            ids.add(client)
            audit=lines(('buy-0' if j==0 else 'send-1')+'.jsonl')
            steps=[row for row in audit if row['Stage']=='execution_outcome']
            ensure([i['Outcome'] for i in steps]==['placement_attempt','placement_returned_success'] and
                at(steps[0])<=at(intent) and at(steps[1])==at(ack),'placement time')
            for i in steps:
                act,=i['Actions']
                ensure(i['Cycle']==intent['cycleId'] and intent['decisionActionId']==i['Cycle']+'/execution/'+str(i['ActionIndex'])
                  and act['Ticker']==intent['ticker']=='SBER' and act['IsBuy']==r['Request']['isBuy']==(j==0)
                  and act['Shares']==r['Request']['shares']==5 and act['Price']==r['Request']['limit'],'decision')
        sig,=[i['LabProtection']['SBER'] for i in audit if i.get('LabProtection')]
        ensure(sig['Candidate'] and sig['Shares']==5 and sig['Limit']==s['Request']['limit'] and
            sig['Bid']==s['Price'] and (sig['State']=='triggered' if path=='peak' else sig['Recovery']=='rebound_exit'),'signal')
        ensure([r['Order']['status'] for r in (a,s,z)]==['исполнена','частично исполнена','отменена'],'status')
        entry=fills[0]['order']['entryDecision']['id']
        for i,(r,n,cumulative) in enumerate([(a,5,5),(s,2,2),(z,1,3)]):
            f=fills[i]
            o=f['order']
            alloc,=f['strategyAllocations']
            ensure(at(f)==at(r) and f['shares']==alloc['shares']==n and alloc['entryDecisionID']==entry and alloc['exit']==(i!=0)
                and f['buy']==(i==0) and f['fee_source']==('estimated' if i==2 else 'broker')
                and o['order_id']==r['Order']['id'] and o['requested_shares']==5 and
                o['cumulative_shares']==r['Order']['filledShares']==cumulative and amount(f['price'])==amount(r['Price'])
                and amount(o['cumulative_notional'])==amount(r['Order']['filledPrice']*cumulative),'execution')
        pair,report,m=doc('day'),doc('result'),doc('manifest')
        ensure(base64.b64decode(pair['Request'],validate=True) and
            at(z)<dt.fromisoformat(pair['Through'])<=dt.fromisoformat(pair['ReceivedAt']),'day')
        ensure(report['Status']=='OBSERVED_FEE_DIFFERENCE' and report['ReadOnly'] and not report['MayClearHolds']
            and not report['ExecutionAuthorized'] and report['OrderSHA256']==pin(s['Order']['id'])
            and report['DayResponseSHA256']==stage.digest(base64.b64decode(pair['Response'],validate=True))
            and report['FillsSHA256']==pin(raw[FILLS]) and report['CaptureSHA256']==pin(raw['manifest.json']),'bound review')
        ensure(not m['mayClearHolds'] and m['capture']['environment']=='SANDBOX' and m['capture']['accountId']=='fixture','scope')
        for d in m['documents']:
            body=raw[d['sha256']+'.json']
            ensure(pin(body)==d['sha256'] and len(body.encode())==d['bytes'],'object')
        op,=[d for d in m['documents'] if d['kind']=='operations']
        buy,cost,sell,fee=doc(op['sha256'])['items']
        ensure(buy['id']==cost['parentOperationId']==a['Order']['id'] and sell['id']==fee['parentOperationId']==s['Order']['id']
           and int(sell['quantityDone'])==3 and int(sell['quantityRest'])==2 and
           dt.fromisoformat(fee['date'])>at(z) and rub(sell['payment'])==amount(fills[-1]['order']['cumulative_notional']),'fee parent')
        for i,(r,t) in enumerate(zip((a,s,z),buy['tradesInfo']['trades']+sell['tradesInfo']['trades'],strict=True)):
            ensure(t['num']==f"t{i}-"+r['Order']['id'] and dt.fromisoformat(t['date'])==at(r)
                and rub(t['price'])==amount(r['Price']) and int(t['quantity'])==fills[i]['shares'],'allocation')
        x=doc('again')
        ensure(dict(again=x,settle=doc('settle'))==BASE[key] and x['buyDenied'] and x['saleDenied']==(mode=='feeidentity')
           and not x['confirmedFee'] and len(lines('engine.json.holds.jsonl'))>=1,'holds')
        observed,recorded=map(D,[report['ObservedRub'],report['RecordedRub']])
        ensure(recorded==amount(fills[-1]['order']['cumulative_commission'])==D(x['fee'])
            and observed==-rub(fee['payment'])==rub(sell['commission'])==D(x['brokerFee'])==amount(z['Order']['commission'])
            and observed-recorded==D(report['DifferenceRub'])==D('0.01'),'amounts')
        rows[key]=dict(limit=s['Request']['limit'],first=s['Price'],last=str(amount(z['Price'])),cash=x['cash'],
                       recorded=str(recorded),observed=str(observed),buyDenied=x['buyDenied'],saleDenied=x['saleDenied'])
    return dict(accounts=len(rows),orders=len(ids),executions=len(rows)*3,declined=len(TESTS)*len(rows),cases=rows)


def trees(root):
    for name,src in zip(ROOTS,prepare(root),strict=True):
        instrument(src,name)
    src=stage.stage(root/'extra')
    inputs=day['modules'](src)
    inputs['internal/broker/chain_day_restore_test.go']=pair_test()
    inputs['internal/reconciliation/chain_partial_fee_review_test.go']=review_test(src)
    day['install'](src,inputs)
    day['check_sources'](src,inputs)
    return tree_ids(root)


def tree_ids(root):
    return {key:q['source_id'](prev['inventory'](root/key/'source')) for key in (*ROOTS,'extra')}


def report(trees,cases):
    return dict(source=stage.SOURCE,archive=stage.SOURCE_ARCHIVE,forward=p['OLD']['versions']['forward'],
        testedSources=trees,summary=summarize(cases),faults=TESTS,
        readOnly=True,installed=False,mayClearHolds=False,executionAuthorized=False,race=True,vet=False)


def save(dest,identities,cases):
    data=report(identities,cases)
    raw=json.dumps(cases,sort_keys=True,ensure_ascii=False,separators=(',',':')).encode()
    with (dest/'examples.json.gz').open('xb') as f:
        f.write(gzip.compress(raw,mtime=0))
    prev['write'](dest/'checks.json',dict(data,examplesSHA256=stage.digest(raw)))


def interrupt(signum,frame):
    raise KeyboardInterrupt


def check(dest,full):
    recorded=json.loads((dest/'checks.json').read_bytes())
    raw=gzip.decompress((dest/'examples.json.gz').read_bytes())
    ensure(recorded.pop('examplesSHA256')==stage.digest(raw),'examples changed')
    for sig in (signal.SIGHUP,signal.SIGTERM):
        signal.signal(sig,interrupt)
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-chain-') as tmp:
        root=Path(tmp)
        ensure(shutil.disk_usage(root).free>(6 if full else 4.6)*2**30,'disk reserve')
        sources=trees(root)
        ensure(report(sources,json.loads(raw))==recorded,'summary')
        print('Сверены три дерева исходников, 16 заявок и 24 исполнения.',flush=True)
        if full:
            for child in ('cache','tmp','go-tmp'):
                (root/child).mkdir(mode=0o700)
            env=p['environment'](root)
            for name in ROOTS:
                cc(root,env,name,root/name/'source')
            for name,package in [('pair','broker'),('review','reconciliation')]:
                cc(root,env,name,root/'extra/source','./internal/'+package)
            actual=run(root)
            ensure(report(tree_ids(root),actual)==recorded,'new trial differs')
            ensure(all(actual[k][SUB]!=json.loads(raw)[k][SUB] for k in CASES),'reused orders')
            print('На новых заявках совпали денежные суммы, запреты и 72 отказа.',flush=True)
    ensure(not root.exists(),'build directory remains')


if __name__=='__main__':
    ensure(sys.argv[2:] in ([],['--full']),'arguments')
    check(Path(sys.argv[1]),len(sys.argv)==3)
