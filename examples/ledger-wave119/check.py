"""Independent synthetic business/accounting arithmetic references; no financial actions."""
from pathlib import Path
from itertools import combinations,product
from fractions import Fraction as F
from collections import defaultdict
from math import floor
import json,sys,tempfile,hashlib,subprocess,random
ROOT=Path(__file__).resolve().parent
OPS=[
 ('journal','accounting.audit_multicurrency_double_entry_int',dict(opening='records',postings='records'),'a119Journal'),
 ('reverse','accounting.audit_referenced_journal_reversals_int',dict(original='records',reversals='records'),'a119Reverse'),
 ('allocate','accounting.allocate_dated_receivable_payments_int',dict(invoices='records',payments='records'),'a119Allocate'),
 ('match','accounting.match_disjoint_statement_line_subsets_int',dict(statements='records',lines='records',maximum_lag='int64'),'a119Match'),
 ('aging','accounting.receivable_aging_asof_int',dict(invoices='records',allocations='records',as_of='int64',overdue_boundaries='array'),'a119Aging'),
 ('tax','accounting.invoice_tax_rounding_components_int',dict(lines='records',rounding='string'),'a119Tax'),
 ('fifo','accounting.perpetual_fifo_inventory_cost_int',dict(events='records'),'a119FIFO'),
 ('avg','accounting.perpetual_weighted_average_cost_int',dict(events='records'),'a119Average'),
 ('fx','accounting.partial_foreign_settlement_difference_int',dict(quantity='int64',book_numerator='int64',book_denominator='int64',side='string',settlements='records'),'a119FX'),
 ('accrual','accounting.allocate_service_period_accrual_int',dict(amount='int64',boundaries='array',observed='records'),'a119Accrual'),
 ('three','accounting.audit_declared_three_way_purchase_match_int',dict(orders='records',receipts='records',invoices='records'),'a119Three')]
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys()
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def journal(d):
    p=d['postings'];op={(x['account'],x['currency']):x['balance'] for x in d['opening']};entries=[];accounts=[];trial=[]
    def totals(x):return sum(z['debit'] for z in x),sum(z['credit'] for z in x)
    for e,c in sorted({(x['entry'],x['currency']) for x in p}):
        a,b=totals([x for x in p if x['entry']==e and x['currency']==c]);entries.append(dict(entry=e,currency=c,debits=a,credits=b,difference=a-b))
    for k in sorted(set(op)|{(x['account'],x['currency']) for x in p}):
        a,b=totals([x for x in p if (x['account'],x['currency'])==k]);o=op.get(k,0);accounts.append(dict(account=k[0],currency=k[1],opening=o,debits=a,credits=b,closing=o+a-b))
    for c in sorted({x['currency'] for x in accounts}):
        z=[x for x in accounts if x['currency']==c];trial.append(dict(currency=c,**{k:sum(x[k] for x in z) for k in ['opening','debits','credits','closing']}))
    return dict(entries_balanced=all(x['difference']==0 for x in entries),entries=entries,accounts=accounts,trial=trial)
def reverse(d):
    a=d['original'];b=d['reversals'];rows=[]
    for id in sorted({x['entry'] for x in a}):
        aa=[x for x in a if x['entry']==id];bb=[x for x in b if x['original']==id]
        for ac,c in sorted({(x['account'],x['currency']) for x in aa+bb}):
            v=sum(x['amount'] for x in aa if (x['account'],x['currency'])==(ac,c));z=sum(x['amount'] for x in bb if (x['account'],x['currency'])==(ac,c));s='full' if v+z==0 else 'unexpected' if v==0 else 'same_direction' if z and v*z>0 else 'over_reversed' if abs(z)>abs(v) else 'partial'
            rows.append(dict(original=id,account=ac,currency=c,original_amount=v,reversal_amount=z,residual=v+z,status=s))
    return dict(rows=rows)
def inv(id,c,cur,i,d,a):return dict(id=id,customer=c,currency=cur,issued=i,due=d,amount=a)
def pay(id,c,cur,t,a):return dict(id=id,customer=c,currency=cur,tick=t,amount=a)
def allocate(d):
    a=d['invoices'];p=d['payments'];left={x['id']:x['amount'] for x in a};rows=[];un=[]
    for z in sorted(p,key=lambda x:x['tick']):
        remaining=z['amount'];eligible=sorted((x for x in a if x['customer']==z['customer'] and x['currency']==z['currency'] and x['issued']<=z['tick']),key=lambda x:(x['due'],x['issued']))
        for x in eligible:
            n=min(left[x['id']],remaining)
            if n:rows.append(dict(payment=z['id'],invoice=x['id'],amount=n,tick=z['tick']));left[x['id']]-=n;remaining-=n
        un.append(dict(payment=z['id'],unapplied=remaining))
    return dict(allocations=rows,payments=un,invoices=[dict(invoice=x['id'],outstanding=left[x['id']]) for x in a])
def line(id,c,t,v):return dict(id=id,currency=c,tick=t,amount=v)
def subsets(a):return [x for i in range(len(a)+1) for x in combinations(a,i)]
def mask(x):return sum(1<<i for i in x)
def match(d):
    a=d['statements'];b=d['lines'];options=[]
    for s in a:
        eligible=[i for i,x in enumerate(b) if x['currency']==s['currency'] and abs(x['tick']-s['tick'])<=d['maximum_lag']]
        options.append([z for z in subsets(eligible) if z and sum(b[i]['amount'] for i in z)==s['amount']]+[()])
    out=[]
    for z in product(*options):
        used=sum((list(v) for v in z),[])
        if len(set(used))!=len(used):continue
        lag=sum(abs(a[j]['tick']-b[i]['tick']) for j,v in enumerate(z) for i in v)
        out.append(((-sum(bool(v) for v in z),-len(used),lag),tuple(mask(v) if v else 1<<len(b) for v in z),z))
    score=min(x[0] for x in out);best=[x for x in out if x[0]==score];z=min(best,key=lambda x:x[1])[2]
    return dict(matched_statements=-score[0],matched_lines=-score[1],total_lag=score[2],optimal_count=str(len(best)),assignment=[dict(statement=s['id'],lines=[b[i]['id'] for i in v]) for s,v in zip(a,z)])
def aging(d):
    a=d['invoices'];t=d['as_of'];bd=d['overdue_boundaries'];rows=[];g=defaultdict(lambda:[0]*(len(bd)+2))
    for x in a:
        if x['issued']>t:continue
        left=x['amount']-sum(z['amount'] for z in d['allocations'] if z['invoice']==x['id'] and z['tick']<=t);age=t-x['due'];k=0 if age<=0 else next((i+1 for i,v in enumerate(bd) if age<=v),len(bd)+1);g[x['currency']][k]+=left;rows.append(dict(invoice=x['id'],age=age,bucket=k,outstanding=left))
    return dict(invoices=rows,currency_totals=[dict(currency=c,buckets=v) for c,v in sorted(g.items())])
def taxline(q,u,dn,dd,tn,td,inc):return dict(quantity=q,unit_minor=u,discount_numerator=dn,discount_denominator=dd,tax_numerator=tn,tax_denominator=td,inclusive=inc)
def tax(d):
    a=[];sn=st=F(0)
    def roundv(v):return floor(v+(F(1,2) if d['rounding']=='half_up' else 0))
    for i,x in enumerate(d['lines']):
        gross_or_net=x['quantity']*x['unit_minor']*(1-F(x['discount_numerator'],x['discount_denominator']));rate=F(x['tax_numerator'],x['tax_denominator']);net=gross_or_net/(1+rate) if x['inclusive'] else gross_or_net;t=net*rate;g=net+t;sn+=net;st+=t
        rn,rt=roundv(net),roundv(t);a.append(dict(ordinal=i,net=str(net),tax=str(t),gross=str(g),rounded_net=str(rn),rounded_tax=str(rt),rounded_gross=str(rn+rt)))
    l=sum(int(x['rounded_gross']) for x in a);g=roundv(sn)+roundv(st)
    return dict(lines=a,exact_net=str(sn),exact_tax=str(st),line_rounded_gross=str(l),aggregate_rounded_gross=str(g),line_minus_aggregate=str(l-g))
def event(k,q,u=None):return dict(kind=k,quantity=q,unit_cost=u)
def fifo(d):
    # Expand small synthetic quantities into explicit units rather than lot arithmetic.
    units=[];rows=[];total=0
    for i,x in enumerate(d['events']):
        c=0;used=[]
        if x['kind']=='receipt':units.extend([(i,x['unit_cost'])]*x['quantity'])
        else:
            take=units[:x['quantity']];units=units[x['quantity']:];c=sum(v for _,v in take);total+=c
            for j in dict.fromkeys(k for k,_ in take):
                q=[v for k,v in take if k==j];used.append(dict(receipt=j,quantity=len(q),cost=sum(q)))
        rows.append(dict(ordinal=i,cogs=c,remaining_quantity=len(units),remaining_value=sum(v for _,v in units),lots_used=used))
    left=[dict(receipt=j,quantity=sum(k==j for k,_ in units),unit_cost=next(v for k,v in units if k==j)) for j in dict.fromkeys(k for k,_ in units)]
    return dict(events=rows,remaining_lots=left,total_cogs=total)
def avg(d):
    units=[];rows=[];total=F(0)
    for i,x in enumerate(d['events']):
        c=F(0)
        if x['kind']=='receipt':
            units += [F(x['unit_cost'])]*x['quantity'];u=sum(units,F(0))/len(units);units=[u]*len(units)
        else:
            c=sum(units[:x['quantity']],F(0));units=units[x['quantity']:];total+=c
        rows.append(dict(ordinal=i,cogs=str(c),remaining_quantity=len(units),remaining_value=str(sum(units,F(0))),average_unit_cost=str(units[0]) if units else None))
    return dict(events=rows,total_cogs=str(total))
def settle(q,n,d):return dict(quantity=q,numerator=n,denominator=d)
def fx(d):
    b=F(d['book_numerator'],d['book_denominator']);rows=[];left=d['quantity'];total=F(0)
    for i,x in enumerate(d['settlements']):
        q=x['quantity'];v=F(x['numerator'],x['denominator']);delta=q*(v-b)*(1 if d['side']=='receivable' else -1);total+=delta;left-=q;rows.append(dict(ordinal=i,booked_base=str(q*b),settled_base=str(q*v),difference=str(delta)))
    return dict(settlements=rows,remaining_foreign=left,remaining_booked_base=str(left*b),total_difference=str(total))
def accrual(d):
    b=d['boundaries'];n=len(b)-1;s=F(d['amount'],b[-1]-b[0]);quota=[s*(y-x) for x,y in zip(b,b[1:])];base=[floor(x) for x in quota];remaining=d['amount']-sum(base)
    for i in sorted(range(n),key=lambda i:(-(quota[i]-base[i]),i))[:remaining]:base[i]+=1
    rows=[]
    for i,v in enumerate(base):
        obs=[x['amount'] for x in d['observed'] if x['index']==i];actual=sum(obs) if obs else None;rows.append(dict(index=i,start=b[i],end=b[i+1],expected=v,observed=actual,observation_count=len(obs),difference=None if actual is None else actual-v))
    total=sum(x['amount'] for x in d['observed']);complete=all(x['observation_count'] for x in rows)
    return dict(periods=rows,observed_total=total,complete=complete,total_difference=total-d['amount'] if complete else None)
def po(id,c,q,p):return dict(id=id,currency=c,quantity=q,unit_price=p)
def receipt(id,o,q):return dict(id=id,order=o,quantity=q)
def bill(id,o,c,q,p):return dict(id=id,order=o,currency=c,quantity=q,unit_price=p)
def three(d):
    o={x['id']:x for x in d['orders']};r=d['receipts'];b=d['invoices'];rows=[]
    for id,x in o.items():
        nr=sum(z['quantity'] for z in r if z['order']==id);ni=sum(z['quantity'] for z in b if z['order']==id);q=x['quantity'];rows.append(dict(order=id,ordered=q,received=nr,invoiced=ni,receipt_minus_order=nr-q,invoice_minus_receipt=ni-nr,invoice_minus_order=ni-q))
    return dict(orders=rows,unknown_receipts=[x['id'] for x in r if x['order'] not in o],unknown_invoices=[x['id'] for x in b if x['order'] not in o],price_mismatches=[x['id'] for x in b if x['order'] in o and x['currency']==o[x['order']]['currency'] and x['unit_price']!=o[x['order']]['unit_price']],currency_mismatches=[x['id'] for x in b if x['order'] in o and x['currency']!=o[x['order']]['currency']])
FNS=[journal,reverse,allocate,match,aging,tax,fifo,avg,fx,accrual,three]
def post(e,a,c,d,z):return dict(entry=e,account=a,currency=c,debit=d,credit=z)
def posting(e,a,c,v):return dict(entry=e,account=a,currency=c,amount=v)
INVS=[inv('a','X','USD',0,2,5),inv('b','X','USD',1,3,8),inv('c','X','EUR',0,2,4)]
EVENTS=[event('receipt',3,2),event('receipt',2,5),event('sale',4),event('receipt',2,4),event('sale',1)]
FIX=[
 dict(opening=[dict(account='cash',currency='USD',balance=5),dict(account='equity',currency='USD',balance=-5)],postings=[post('t','cash','USD',10,0),post('t','sales','USD',0,10),post('u','cash','EUR',2,0)]),
 dict(original=[posting('a','cash','USD',10),posting('a','sales','USD',-10)],reversals=[dict(posting('r','cash','USD',-6),original='a'),dict(posting('r','sales','USD',6),original='a')]),
 dict(invoices=INVS,payments=[pay('p','X','USD',0,7),pay('q','X','USD',2,4),pay('r','X','EUR',1,5)]),
 dict(statements=[line('s1','USD',1,5),line('s2','USD',1,5)],lines=[line('a','USD',0,2),line('b','USD',1,3),line('c','USD',2,5)],maximum_lag=1),
 dict(invoices=INVS,allocations=[dict(invoice='a',tick=1,amount=2),dict(invoice='b',tick=4,amount=1)],as_of=4,overdue_boundaries=[1,3]),
 dict(lines=[taxline(1,5,0,1,1,2,False),taxline(1,5,0,1,1,2,True)],rounding='half_up'),
 dict(events=EVENTS),dict(events=EVENTS),
 dict(quantity=6,book_numerator=2,book_denominator=1,side='receivable',settlements=[settle(2,5,2),settle(1,1,1)]),
 dict(amount=10,boundaries=[0,1,3,6],observed=[dict(index=0,amount=2),dict(index=2,amount=4)]),
 dict(orders=[po('a','USD',5,10),po('b','EUR',4,3)],receipts=[receipt('r1','a',3),receipt('r2','missing',1)],invoices=[bill('i1','a','USD',4,11),bill('i2','b','USD',1,3)])]
def generated():
    r=random.Random(119)
    for j in range(10):
        yield 0,dict(opening=[],postings=[post('t','cash','USD',j+1,0),post('t','sales','USD',0,j+1)]+([post('u','cash','EUR',1,0)] if j%2 else []))
        yield 1,dict(original=FIX[1]['original'],reversals=[dict(posting('r','cash','USD',-j-1),original='a')] if j%2 else [])
        yield 2,dict(invoices=INVS,payments=[pay('p','X','USD',j%3,j+1)])
        yield 3,dict(statements=[line('s','USD',0,j%5+1)],lines=[line(str(i),'USD',i%2,r.randrange(1,4)) for i in range(j%5)],maximum_lag=j%2)
        yield 4,dict(invoices=INVS,allocations=[dict(invoice='a',tick=1,amount=2)],as_of=j%5-1,overdue_boundaries=[1,2])
        yield 5,dict(lines=[taxline(j+1,r.randrange(1,6),j%3,3,j%4,3,bool(j%2)) for _ in range(j%4)],rounding='floor' if j%2 else 'half_up')
        events=[event('receipt',3,j),event('receipt',2,j+3),event('sale',j%5+1)]
        yield 6,dict(events=events)
        yield 7,dict(events=events)
        yield 8,dict(quantity=8,book_numerator=3,book_denominator=2,side='payable' if j%2 else 'receivable',settlements=[settle(j%8+1,j%5+1,3)])
        yield 9,dict(amount=j,boundaries=[0,1,2,4],observed=[dict(index=i,amount=r.randrange(4)) for i in range(j%4)])
        yield 10,dict(orders=FIX[10]['orders'],receipts=[receipt('a','a',j%5+1)],invoices=[bill('b','a','EUR' if j%2 else 'USD',j%4+1,10)])
    yield 1,dict(original=FIX[1]['original'],reversals=[dict(posting('r','cash','USD',-11),original='a')])
    yield 3,dict(statements=[],lines=[],maximum_lag=0)
    yield 5,dict(lines=[],rounding='floor')
    yield 9,dict(amount=3,boundaries=[0,1,2],observed=[dict(index=0,amount=2),dict(index=1,amount=1)])
    yield 10,dict(orders=[],receipts=[],invoices=[])
def refusals():
    c=[dict(postings=[post('t','a','USD',1,1)]),dict(reversals=[dict(posting('r','cash','USD',-1),original='missing')]),dict(invoices=[inv('a','X','USD',2,1,5)]),dict(maximum_lag=-1),dict(allocations=[dict(invoice='a',tick=1,amount=6)]),dict(rounding='other'),dict(events=[event('sale',1)]),dict(events=[event('sale',1)]),dict(settlements=[settle(7,2,1)]),dict(boundaries=[0,1,1]),dict(orders=[po('a','USD',1,2),po('a','USD',2,3)])]
    return [(i,dict(FIX[i],**x)) for i,x in enumerate(c)]
def main():
    inp=json.loads((ROOT/'input.json').read_text());expected=json.loads((ROOT/'expected.json').read_text())
    exact(inp,{n+'_'+k:v for (n,_,_,_),d in zip(OPS,FIX) for k,v in d.items()})
    for i,(n,_,_,_) in enumerate(OPS):exact(FNS[i](FIX[i]),expected[n])
    assert not expected['journal']['entries_balanced']
    assert expected['reverse']['rows'][0]['residual']==4
    assert expected['allocate']['payments'][0]['unapplied']==2
    assert expected['match']['matched_statements']==2 and expected['match']['optimal_count']=='2'
    assert expected['aging']['currency_totals'][1]['buckets']==[0,7,3,0]
    assert expected['fifo']['total_cogs']==16
    assert expected['avg']['total_cogs']=='248/15'
    assert expected['fx']['total_difference']=='0'
    assert expected['accrual']['complete'] is False and expected['accrual']['periods'][1]['observed'] is None
    assert expected['three']['price_mismatches']==['i1'] and expected['three']['currency_mismatches']==['i2']
    refs=[(i,d,FNS[i](d)) for i,d in generated()];assert len(refs)==115
    print('Independent finite ledger/reconciliation references: 11 fixture +',len(refs),'generated; 11 native refusal fixtures prepared')
    if sys.argv[1:]==['--oracle-only']:return
    cli=Path(sys.argv[1]).resolve();assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30)
    with tempfile.TemporaryDirectory(prefix='ledger119-proof-') as td:
        td=Path(td);i=td/'input.json';j=td/'formula.json';l=td/'formula.loom'
        a=call('run-text',ROOT/'formula.loom','--input',ROOT/'input.json');b=call('run',ROOT/'formula.json','--input',ROOT/'input.json')
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a,b);exact(json.loads(a.stdout),expected)
        for ix,d,w,bad in [(ix,d,w,False) for ix,d,w in refs]+[(ix,d,None,True) for ix,d in refusals()]:
            n,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='ledger119_'+n,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
            l.write_text('loom 1; formula ledger119_'+n+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
            a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
            if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
            else:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
    print('Native dual DSL PASS')
if __name__=='__main__':main()
