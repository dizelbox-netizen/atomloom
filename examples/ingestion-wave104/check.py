"""Independent synthetic data-ingestion oracles, no real data."""
from pathlib import Path
from collections import Counter
from fractions import Fraction as F
import hashlib,json,random,subprocess,sys,tempfile
ROOT=Path(__file__).resolve().parent
OPS=[
('compat','schema.audit_stable_field_id_compatibility',dict(old='records',new='records'),'i104Compatibility'),
('migrate','records.migrate_stable_field_id_rows',dict(writer='records',reader='records',rows='records'),'i104Migrate'),
('bag','records.apply_signed_bag_multiplicity_delta_int',dict(base='records',delta='records'),'i104BagApply'),
('inner','records.incremental_bag_inner_join_delta_int',dict(left='records',left_delta='records',right='records',right_delta='records',left_key='string',right_key='string'),'i104Inner'),
('outer','records.incremental_bag_left_outer_join_delta_int',dict(left='records',left_delta='records',right='records',right_delta='records',left_key='string',right_key='string'),'i104Outer'),
('group','records.incremental_bag_group_extrema_delta_int',dict(base='records',delta='records',group_field='string',value_field='string'),'i104Group'),
('distinct','records.incremental_distinct_projection_support_int',dict(base='records',delta='records',fields='array'),'i104Distinct'),
('top','records.incremental_bag_top_k_membership_int',dict(base='records',delta='records',score_field='string',k='int64'),'i104Top'),
('barrier','records.audit_partition_commit_batches_int',dict(frontiers='records',transactions='records',batches='records'),'i104Barrier'),
('cdc','records.replay_versioned_before_image_transactions_int',dict(base='records',transactions='records'),'i104CDC'),
('lineage','records.propagate_declared_lineage_mass_int',dict(nodes='array',sources='records',edges='records'),'i104Lineage'),
]
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys()
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def wire(x):return json.dumps(x,sort_keys=True,separators=(',',':'),ensure_ascii=False)
def field(i,name,kind='int64',required=True,nullable=False,has_default=False,default=None):
    return dict(id=i,name=name,kind=kind,required=required,nullable=nullable,has_default=has_default,default=default)
def direction(w,r):
    by={x['id']:x for x in w};issues=[]
    for x in sorted(r,key=lambda x:x['id']):
        y=by.get(x['id'])
        reasons=[]
        if y is None:
            if x['required'] and not x['has_default']:reasons=['missing_required']
        else:
            # Explicit finite representatives of admitted type/null/absence cases.
            if not ({'records','array'} if y['kind']=='records' else {y['kind']}) & {x['kind']}:reasons.append('kind')
            if y['nullable'] and not x['nullable']:reasons.append('nullable')
            if not y['required'] and x['required'] and not x['has_default']:reasons.append('optional_writer')
        issues.extend(dict(id=x['id'],reason=q) for q in reasons)
    return dict(compatible=not issues,issues=issues)
def compat(d):return dict(old_to_new=direction(d['old'],d['new']),new_to_old=direction(d['new'],d['old']))
def migrate(d):
    w={x['id']:x['name'] for x in d['writer']};r={x['id']:x for x in d['reader']}
    out=[]
    for row in d['rows']:
        o={}
        for i,f in r.items():
            k=w.get(i)
            if k in row:o[f['name']]=row[k]
            elif f['has_default']:o[f['name']]=f['default']
        out.append(o)
    return dict(rows=out,retired_field_ids=sorted(w.keys()-r.keys()))
def bagrows(rows):return Counter({wire(x['row']):x['count'] for x in rows})
def change(b,d):
    # Independent count update, rejects negative resulting supports.
    c=bagrows(b)
    for k,n in bagrows(d).items():c[k]+=n
    assert all(n>=0 for n in c.values())
    return +c
def pack(c):return [dict(row=json.loads(k),count=c[k]) for k in sorted(c) if c[k]]
def diff(b,a):
    x=Counter(a);x.subtract(b);return pack(x)
def bag(d):return dict(state=pack(change(d['base'],d['delta'])))
def instances(c):
    # Oracle intentionally expands only small synthetic multiplicities.
    return [json.loads(k) for k,n in c.items() for _ in range(n)]
def join(d,outer):
    def view(l,r):
        l,r=instances(l),instances(r);res=Counter()
        for a in l:
            v=a[d['left_key']]
            matches=[b for b in r if v is not None and b[d['right_key']] is not None and wire(v)==wire(b[d['right_key']])]
            if not matches and outer:matches=[None]
            res.update(wire(dict(left=a,right=b)) for b in matches)
        return res
    before=view(bagrows(d['left']),bagrows(d['right']))
    after=view(change(d['left'],d['left_delta']),change(d['right'],d['right_delta']))
    return dict(delta=diff(before,after))
def group(d):
    def view(c):
        m={}
        for r in instances(c):m.setdefault(wire(r[d['group_field']]),[]).append(r[d['value_field']])
        return {k:dict(key=json.loads(k),count=len(v),sum=str(sum(v)),min=min(v),max=max(v)) for k,v in m.items()}
    b,a=view(bagrows(d['base'])),view(change(d['base'],d['delta']))
    return dict(changes=[dict(before=b.get(k),after=a.get(k)) for k in sorted(b.keys()|a.keys()) if b.get(k)!=a.get(k)])
def distinct(d):
    def view(c):return Counter(wire({k:r[k] for k in d['fields']}) for r in instances(c))
    b,a=view(bagrows(d['base'])),view(change(d['base'],d['delta']))
    return dict(changes=[dict(row=json.loads(k),before_support=b[k],after_support=a[k],membership_delta=int(a[k]>0)-int(b[k]>0)) for k in sorted(b.keys()|a.keys()) if b[k]!=a[k]])
def top(d):
    def view(c):
        xs=instances(c);xs.sort(key=lambda r:(-r[d['score_field']],wire(r)));return Counter(wire(r) for r in xs[:d['k']])
    return dict(delta=diff(view(bagrows(d['base'])),view(change(d['base'],d['delta']))))
def pieces(ticks):
    z=[]
    for q in sorted(ticks):
        if z and z[-1][1]==q:z[-1][1]=q+1
        else:z.append([q,q+1])
    return z
def barrier(d):
    tx={x['tx']:x for x in d['transactions']};seen={(b['tx'],b['partition']) for b in d['batches']}
    missing=[dict(tx=t,partition=p) for t,x in sorted(tx.items()) for p in sorted(x['partitions']) if (t,p) not in seen]
    mismatch=[dict(tx=b['tx'],partition=b['partition']) for b in sorted(d['batches'],key=lambda b:(b['tx'],b['partition'])) if b['committed']!=tx[b['tx']]['committed']]
    gaps=[];overlaps=[];outside=[]
    for f in sorted(d['frontiers'],key=lambda x:x['partition']):
        p=f['partition'];domain=set(range(f['start'],f['end']));seen=set()
        for b in sorted([b for b in d['batches'] if b['partition']==p and b['committed']],key=lambda b:(b['start'],b['end'])):
            if b['start']<f['start'] or b['end']>f['end']:outside.append(dict(partition=p,start=b['start'],end=b['end']))
            t=set(range(b['start'],b['end']))&domain
            overlaps.extend(dict(partition=p,start=a,end=z) for a,z in pieces(t&seen));seen|=t
        gaps.extend(dict(partition=p,start=a,end=z) for a,z in pieces(domain-seen))
    return dict(valid=not (missing or mismatch or gaps or overlaps or outside),missing=missing,status_mismatch=mismatch,gaps=gaps,overlaps=overlaps,outside=outside)
def cdc(d):
    state={r['id']:{'version':r['version'],'value':r['value']} for r in d['base']};receipts=[]
    for t in d['transactions']:
        for e in t['events']:
            assert state.get(e['id'])==e['before']
            if e['after'] is None:del state[e['id']]
            else:state[e['id']]=e['after']
        receipts.append(dict(tx=t['tx'],event_count=len(t['events']),row_count=len(state)))
    return dict(state=[dict(id=k,**v) for k,v in sorted(state.items())],receipts=receipts)
def lineage(d):
    nodes=sorted(d['nodes']);outs={n:[] for n in nodes};mass={n:{} for n in nodes}
    for e in d['edges']:outs[e['from']].append((e['to'],F(e['numerator'],e['denominator'])))
    # Independent enumeration of each directed source path and exact product.
    def path(s,n,v):
        mass[n][s]=mass[n].get(s,F(0))+v
        for t,w in outs[n]:path(s,t,v*w)
    for s in d['sources']:
        if s['amount']:path(s['node'],s['node'],F(s['amount']))
    rows=[];total=F(0)
    for n in nodes:
        residue=1-sum(w for _,w in outs[n]);held=sum(mass[n].values())*residue
        rows.append(dict(node=n,received=str(sum(mass[n].values())),retained=str(held),by_source=[dict(source=s,received=str(v),retained=str(v*residue)) for s,v in sorted(mass[n].items())]));total+=held
    return dict(nodes=rows,source_total=str(sum(s['amount'] for s in d['sources'])),retained_total=str(total))
FNS=[compat,migrate,bag,lambda d:join(d,False),lambda d:join(d,True),group,distinct,top,barrier,cdc,lineage]
def row(r,n=1):return dict(row=r,count=n)
A=dict(id='a',key=1,value=3);B=dict(id='b',key=1,value=9);C=dict(id='c',key=2,value=1);D=dict(id='d',key=2,value=7)
BASE=[row(A,2),row(B),row(C)]
DELTA=[row(A,-2),row(D,2)]
OLD=[field(1,'old'),field(2,'retire','string',False,True),field(3,'maybe','bool',False,True)]
NEW=[field(1,'new'),field(3,'maybe2','bool',False,True),field(4,'added','string',True,False,True,'x')]
J=dict(left=BASE,left_delta=DELTA,right=[row(dict(key=1,name='one'),2)],right_delta=[row(dict(key=1,name='one'),-2),row(dict(key=2,name='two'),3)],left_key='key',right_key='key')
def frontier(p,a,b):return dict(partition=p,start=a,end=b)
def batch(t,p,a,b,c=True):return dict(tx=t,partition=p,start=a,end=b,committed=c)
def tx(t,p,c=True):return dict(tx=t,partitions=p,committed=c)
def image(n,v):return dict(version=n,value=v)
def event(i,b,a):return dict(id=i,before=b,after=a)
FIX=[
 dict(old=OLD,new=NEW),dict(writer=OLD,reader=NEW,rows=[dict(old=3,retire=None),dict(old=5,maybe=False),dict(old=-2,maybe=None)]),
 dict(base=BASE,delta=DELTA),J,J,dict(base=BASE,delta=DELTA,group_field='key',value_field='value'),dict(base=BASE,delta=DELTA,fields=['key']),dict(base=BASE,delta=DELTA,score_field='value',k=3),
 dict(frontiers=[frontier('a',0,5),frontier('b',0,4)],transactions=[tx('t1',['a','b']),tx('t2',['a']),tx('t3',['b'],False)],batches=[batch('t1','a',0,3),batch('t1','b',0,2),batch('t2','a',2,4),batch('t3','b',2,4,False)]),
 dict(base=[dict(id='a',version=1,value=dict(n=3))],transactions=[dict(tx='t1',events=[event('a',image(1,dict(n=3)),image(2,dict(n=4))),event('b',None,image(1,dict(n=8)))]),dict(tx='t2',events=[event('a',image(2,dict(n=4)),None)])]),
 dict(nodes=['s','t','a','b','z'],sources=[dict(node='s',amount=12),dict(node='t',amount=2)],edges=[dict(from_='s',to='a',numerator=1,denominator=2),dict(from_='s',to='b',numerator=1,denominator=3),dict(from_='a',to='z',numerator=1,denominator=2),dict(from_='b',to='z',numerator=1,denominator=1),dict(from_='t',to='z',numerator=1,denominator=2)])
]
for e in FIX[-1]['edges']:e['from']=e.pop('from_')
def generated():
    r=random.Random(104)
    for j in range(10):
        old=[field(1,'a',nullable=bool(j%2)),field(2,'b','string',False)]
        new=[field(1,'z',nullable=bool(j%2)),field(3,'c','string',True,False,True,str(j))]
        yield 0,dict(old=old,new=new)
        yield 1,dict(writer=old,reader=new,rows=[dict(a=j),dict(a=None if j%2 else j,b='x')])
        rs=[dict(id=str(i),key=r.choice([None,False,0,1]),value=r.randrange(-3,4)) for i in range(4)]
        counts=[r.randrange(1,4) for _ in rs];base=[row(v,n) for v,n in zip(rs,counts)]
        delta=[row(rs[0],-counts[0]),row(rs[2],1),row(dict(id='new',key=1,value=2),2)]
        yield 2,dict(base=base,delta=delta)
        right=[row(dict(key=0,name='x'),2),row(dict(key=1,name='y'),1)]
        jd=dict(left=base,left_delta=delta,right=right,right_delta=[row(dict(key=0,name='x'),-2),row(dict(key=1,name='y'),1)],left_key='key',right_key='key')
        yield 3,jd;yield 4,jd
        yield 5,dict(base=base,delta=delta,group_field='key',value_field='value')
        yield 6,dict(base=base,delta=delta,fields=['key'])
        yield 7,dict(base=base,delta=delta,score_field='value',k=j%6)
        yield 8,dict(frontiers=[frontier('p',0,4)],transactions=[tx('a',['p']),tx('b',['p'],j%2==0)],batches=[batch('a','p',-1,j%4+1),batch('b','p',j%4,5,j%3==0)] if j%3 else [batch('a','p',0,2)])
        yield 9,dict(base=[],transactions=[dict(tx='x',events=[event('a',None,image(1,dict(v=j))),event('a',image(1,dict(v=j)),image(2,dict(v=j+1)))]),dict(tx='y',events=[event('a',image(2,dict(v=j+1)),None)])])
        yield 10,dict(nodes=['s','a','z'],sources=[dict(node='s',amount=j)],edges=[{'from':'s','to':'a','numerator':1,'denominator':j+1},{'from':'a','to':'z','numerator':1,'denominator':2}])
    yield 6,dict(base=[row(dict(key=None)),row(dict(key=False)),row(dict(key=0))],delta=[row(dict(key=None),-1),row(dict(key='new'))],fields=['key'])
    yield 0,dict(old=[field(1,'a','array',False,True)],new=[field(1,'b','records',True,False)])
    yield 3,dict(left=[row(dict(k=False)),row(dict(k=0)),row(dict(k=None))],left_delta=[],right=[row(dict(k=0)),row(dict(k=False)),row(dict(k=None))],right_delta=[row(dict(k=0),-1)],left_key='k',right_key='k')
    yield 8,dict(frontiers=[frontier('a',0,2),frontier('b',0,1)],transactions=[tx('t',['a','b'])],batches=[batch('t','a',0,2),batch('t','b',0,1)])
def refusal_cases():
    return [
        (0,dict(old=[field(1,'a'),field(1,'b')],new=[])),
        (1,dict(writer=[field(1,'a')],reader=[field(1,'a','bool')],rows=[])),
        (2,dict(base=[],delta=[row(A,-1)])),
        (3,dict(J,left_key='missing')),
        (4,dict(J,right_delta=[row(dict(key=1,name='one'),-3)])),
        (5,dict(base=[row(dict(key=1,value=True))],delta=[],group_field='key',value_field='value')),
        (6,dict(base=BASE,delta=[],fields=['key','key'])),
        (7,dict(base=BASE,delta=[],score_field='value',k=-1)),
        (8,dict(frontiers=[frontier('a',0,1)],transactions=[tx('t',['a'])],batches=[batch('t','b',0,1)])),
        (9,dict(base=[],transactions=[dict(tx='t',events=[event('a',None,image(2,{}))])])),
        (10,dict(nodes=['a','b'],sources=[],edges=[{'from':'a','to':'b','numerator':1,'denominator':1},{'from':'b','to':'a','numerator':1,'denominator':1}])),
    ]
def main():
    inp=json.loads((ROOT/'input.json').read_text());expected=json.loads((ROOT/'expected.json').read_text())
    exact(inp,{n+'_'+k:v for (n,_,_,_),d in zip(OPS,FIX) for k,v in d.items()})
    for i,(n,_,_,_) in enumerate(OPS):exact(FNS[i](FIX[i]),expected[n])
    assert expected['migrate']['retired_field_ids']==[2] and expected['migrate']['rows'][2]['maybe2'] is None
    assert expected['group']['changes'][0]['before']['min']==3 and expected['group']['changes'][0]['after']['min']==9
    assert expected['barrier']['gaps']==[dict(partition='a',start=4,end=5),dict(partition='b',start=2,end=4)]
    assert expected['lineage']['source_total']==expected['lineage']['retained_total']=='14'
    assert expected['cdc']['state']==[dict(id='b',version=1,value=dict(n=8))]
    refs=[(i,d,FNS[i](d)) for i,d in generated()];assert len(refs)==114
    print('Independent synthetic ingestion oracle: 11 fixture +',len(refs),'generated; 11 native refusal fixtures prepared')
    if sys.argv[1:]==['--oracle-only']:return
    cli=Path(sys.argv[1]).resolve();assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30)
    with tempfile.TemporaryDirectory(prefix='ingestion104-proof-') as td:
        td=Path(td);i=td/'input.json';j=td/'formula.json';l=td/'formula.loom'
        a=call('run-text',ROOT/'formula.loom','--input',ROOT/'input.json');b=call('run',ROOT/'formula.json','--input',ROOT/'input.json')
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a,b);exact(json.loads(a.stdout),expected)
        for ix,d,w,bad in [(ix,d,w,False) for ix,d,w in refs]+[(ix,d,None,True) for ix,d in refusal_cases()]:
            n,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='ingestion_'+n,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
            l.write_text('loom 1; formula ingestion_'+n+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
            a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
            if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
            else:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
    print('Native dual DSL PASS')
if __name__=='__main__':main()
