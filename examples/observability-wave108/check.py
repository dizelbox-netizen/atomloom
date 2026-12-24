"""Independent exact synthetic observability references; no actual telemetry."""
from pathlib import Path
from itertools import product
from fractions import Fraction as F
import hashlib,json,random,subprocess,sys,tempfile
ROOT=Path(__file__).resolve().parent
OPS=[
('clocks','metrics.bound_saved_message_clock_offsets_int',dict(clocks='records',messages='records'),'o108Clocks'),
('events','metrics.tighten_saved_event_time_lag_bounds_int',dict(events='records',constraints='records',queries='records'),'o108Events'),
('critical','metrics.audit_critical_path_stage_reduction_sensitivity_int',dict(durations='array',arcs='records',reductions='array'),'o108Critical'),
('children','trace.audit_declared_immediate_child_span_contract',dict(spans='records',rules='records'),'o108Children'),
('exclusive','metrics.bound_uncertain_child_exclusive_wall_ticks_int',dict(start='int64',end='int64',children='records'),'o108Exclusive'),
('wrap','metrics.bound_modular_multiwrap_counter_deltas_int',dict(modulus='int64',pairs='records'),'o108Wrap'),
('reset','metrics.reconcile_explicit_counter_reset_epochs_int',dict(samples='records',resets='records',max_rate='int64'),'o108Reset'),
('latency','metrics.bound_paired_latency_interval_changes_int',dict(pairs='records',threshold='int64'),'o108Latency'),
('jaccard','metrics.bound_missing_binary_symptom_jaccard_int',dict(windows='records'),'o108Jaccard'),
('onset','metrics.bound_paired_symptom_onset_leads_int',dict(incidents='records'),'o108Onset'),
('outage','metrics.bound_discrete_outage_ticks_with_transition_budget_int',dict(status='array',max_transitions='int64'),'o108Outage')]
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys()
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def assignments(rows):
    ids=[r['id'] for r in rows]
    for p in product(*(range(r['lower'],r['upper']+1) for r in rows)):yield dict(zip(ids,p))
def bounds(rows,z):
    return [dict(id=r['id'],lower=str(min(x[r['id']] for x in z)),upper=str(max(x[r['id']] for x in z))) for r in sorted(rows,key=lambda r:r['id'])]
def clocks(d):
    z=[]
    for x in assignments(d['clocks']):
        if all(r['min_delay']<=r['receive']+x[r['to']]-r['send']-x[r['from']]<=r['max_delay'] for r in d['messages']):z.append(x)
    return dict(feasible=bool(z),bounds=bounds(d['clocks'],z) if z else None)
def events(d):
    z=[]
    for x in assignments(d['events']):
        if all(r['min_lag']<=x[r['to']]-x[r['from']]<=r['max_lag'] for r in d['constraints']):z.append(x)
    lags=None if not z else [dict(q,lower=str(min(x[q['to']]-x[q['from']] for x in z)),upper=str(max(x[q['to']]-x[q['from']] for x in z))) for q in d['queries']]
    return dict(feasible=bool(z),bounds=bounds(d['events'],z) if z else None,lags=lags)
def critical(d):
    n=len(d['durations']);edges=[(e['from'],e['to']) for e in d['arcs']];paths=[]
    def visit(p):
        paths.append(p)
        for a,b in edges:
            if a==p[-1]:visit(p+[b])
    for i in range(n):
        if all(b!=i for a,b in edges):visit([i])
    def best(durations):return min((-sum(durations[i] for i in p),p) for p in paths)
    base,path=best(d['durations']);out=[]
    for i,r in enumerate(d['reductions']):
        v=list(d['durations']);v[i]-=r;after,p=best(v);out.append(dict(node=i,after=-after,improvement=after-base,path=p))
    return dict(baseline=-base,path=path,sensitivities=out)
def children(d):
    spans={x['id']:x for x in d['spans']};rules={(r['parent_operation'],r['child_operation']):r for r in d['rules']};out=[];orphans=[];unexpected=[]
    for id,s in sorted(spans.items()):
        if s['parent'] is not None and s['parent'] not in spans:orphans.append(dict(id=id,missing_parent=s['parent']))
        actual={}
        for k,x in sorted(spans.items()):
            if x['parent']==id:actual.setdefault(x['operation'],[]).append(k)
        matching={c:r for (p,c),r in rules.items() if p==s['operation']}
        for c,r in sorted(matching.items()):
            kids=actual.get(c,[]);out.append(dict(parent=id,child_operation=c,count=len(kids),valid=r['min']<=len(kids)<=r['max'],children=kids))
        if matching:
            for c,kids in sorted(actual.items()):
                if c not in matching:unexpected.append(dict(parent=id,child_operation=c,children=kids))
    return dict(valid=not orphans and not unexpected and all(r['valid'] for r in out),cardinalities=out,orphans=orphans,unexpected=unexpected)
def exclusive(d):
    options=[[set(range(a,b)) for a in range(r['start_lower'],r['start_upper']+1) for b in range(r['end_lower'],r['end_upper']+1) if a<=b] for r in d['children']]
    covers=[len(set().union(*sets)) for sets in product(*options)];n=d['end']-d['start'];lo,hi=min(covers),max(covers)
    return dict(parent_ticks=str(n),covered_lower=str(lo),covered_upper=str(hi),exclusive_lower=str(n-hi),exclusive_upper=str(n-lo))
def wrap(d):
    out=[];m=d['modulus']
    for i,p in enumerate(d['pairs']):
        deltas=[x for x in range(p['max_increment']+1) if (p['before']+x)%m==p['after']]
        if not deltas:out.append(dict(ordinal=i,feasible=False,delta_lower=None,delta_upper=None,wraps_lower=None,wraps_upper=None,possibilities=None))
        else:out.append(dict(ordinal=i,feasible=True,delta_lower=str(min(deltas)),delta_upper=str(max(deltas)),wraps_lower=str((p['before']+min(deltas))//m),wraps_upper=str((p['before']+max(deltas))//m),possibilities=str(len(deltas))))
    return dict(pairs=out)
def reset(d):
    # Explicit epoch split, independently enumerate delta values for tiny synthetic rate bounds.
    events=sorted([(s['tick'],s['value'],s['value']) for s in d['samples']]+[(r['tick'],r['before'],r['after']) for r in d['resets']]);rows=[];lo=hi=0;M=2**63-1
    for (a,_,x),(b,y,_) in zip(events,events[1:]):
        lim=(b-a)*d['max_rate'];deltas=[]
        for q in range(lim+1):
            if x is not None and y is not None:ok=y-x==q
            elif x is None and y is None:ok=q<=M
            elif x is None:ok=q<=y
            else:ok=x+q<=M
            if ok:deltas.append(q)
        assert deltas,events
        l,h=min(deltas),max(deltas);lo+=l;hi+=h;rows.append(dict(start=a,end=b,before=x,after=y,known=x is not None and y is not None,delta_lower=str(l),delta_upper=str(h)))
    return dict(segments=rows,delta_lower=str(lo),delta_upper=str(hi),exact=lo==hi)
def latency(d):
    options=[];rows=[];g=p=0;t=d['threshold']
    for x in d['pairs']:
        z={a-b for a in range(x['after_lower'],x['after_upper']+1) for b in range(x['before_lower'],x['before_upper']+1)};options.append(z);state='guaranteed' if all(q>t for q in z) else 'possible' if any(q>t for q in z) else 'excluded';g+=state=='guaranteed';p+=state!='excluded';rows.append(dict(id=x['id'],lower=str(min(z)),upper=str(max(z)),above_threshold=state))
    # Independent brute medians over all joint finite assignments.
    def exact_median(z):
        a=sorted(z);n=len(a);return F(a[n//2]) if n%2 else F(a[n//2-1]+a[n//2],2)
    med=[exact_median(z) for z in product(*options)]
    return dict(pairs=rows,median_lower=str(min(med)),median_upper=str(max(med)),guaranteed_above=g,possible_above=p)
def jaccard(d):
    opts=[]
    for r in d['windows']:
        opts.append(list(product([0,1] if r['left']==-1 else [r['left']],[0,1] if r['right']==-1 else [r['right']])))
    pairs=[(sum(a&b for a,b in z),sum(a|b for a,b in z)) for z in product(*opts)];valid=[F(i,u) for i,u in pairs if u]
    return dict(lower=str(min(valid)) if valid else None,upper=str(max(valid)) if valid else None,zero_union_possible=any(u==0 for i,u in pairs),intersection_lower=min(i for i,u in pairs),intersection_upper=max(i for i,u in pairs),union_lower=min(u for i,u in pairs),union_upper=max(u for i,u in pairs))
def onset(d):
    rows=[];opts=[]
    for x in d['incidents']:
        z={b-a for a in range(x['left_lower'],x['left_upper']+1) for b in range(x['right_lower'],x['right_upper']+1)};opts.append(z);rows.append(dict(id=x['id'],lag_lower=str(min(z)),lag_upper=str(max(z))))
    allz=list(product(*opts));means=[F(sum(x),len(x)) for x in allz]
    return dict(incidents=rows,guaranteed_left_precedes=min(sum(x>0 for x in z) for z in allz),possible_left_precedes=max(sum(x>0 for x in z) for z in allz),guaranteed_right_precedes=min(sum(x<0 for x in z) for z in allz),possible_right_precedes=max(sum(x<0 for x in z) for z in allz),possible_tie=max(sum(x==0 for x in z) for z in allz),mean_lag_lower=str(min(means)),mean_lag_upper=str(max(means)))
def outage(d):
    z=[s for s in product(*([0,1] if x==-1 else [x] for x in d['status'])) if sum(a!=b for a,b in zip(s,s[1:]))<=d['max_transitions']]
    if not z:return dict(feasible=False,down_lower=None,down_upper=None,lower_witness=None,upper_witness=None)
    lo=min(z,key=lambda s:(sum(s),s));hi=min(z,key=lambda s:(-sum(s),s));return dict(feasible=True,down_lower=sum(lo),down_upper=sum(hi),lower_witness=list(lo),upper_witness=list(hi))
FNS=[clocks,events,critical,children,exclusive,wrap,reset,latency,jaccard,onset,outage]
def interval(id,a,b):return dict(id=id,lower=a,upper=b)
def link(a,b,**kw):return dict({'from':a,'to':b},**kw)
def msg(a,b,s,r,lo,hi):return link(a,b,send=s,receive=r,min_delay=lo,max_delay=hi)
def lag(a,b,lo,hi):return link(a,b,min_lag=lo,max_lag=hi)
def span(id,p,op):return dict(id=id,parent=p,operation=op)
def rule(p,c,a,b):return dict(parent_operation=p,child_operation=c,min=a,max=b)
def child(a,b,c,d):return dict(start_lower=a,start_upper=b,end_lower=c,end_upper=d)
def counter(a,b,x,y,m):return dict(start=a,end=b,before=x,after=y,max_increment=m)
def sample(t,v):return dict(tick=t,value=v)
def rst(t,b,a):return dict(tick=t,before=b,after=a)
def pair(id,a,b,c,d):return dict(id=id,before_lower=a,before_upper=b,after_lower=c,after_upper=d)
def symptom(id,a,b,c,d):return dict(id=id,left_lower=a,left_upper=b,right_lower=c,right_upper=d)
FIX=[
 dict(clocks=[interval('A',0,0),interval('B',-3,3),interval('C',-3,3)],messages=[msg('A','B',0,2,1,3),msg('B','C',3,4,2,3)]),
 dict(events=[interval('a',0,2),interval('b',1,4),interval('c',2,5)],constraints=[lag('a','b',1,2),lag('b','c',1,1)],queries=[link('a','c'),link('c','a')]),
 dict(durations=[2,4,3,1],arcs=[link(0,1),link(0,2),link(1,3),link(2,3)],reductions=[1,3,2,1]),
 dict(spans=[span('r',None,'root'),span('a','r','db'),span('b','r','db'),span('c','r','cache'),span('z','lost','db')],rules=[rule('root','db',1,1),rule('root','http',1,2)]),
 dict(start=0,end=8,children=[child(1,3,4,5),child(4,5,6,7)]),
 dict(modulus=10,pairs=[counter(0,1,9,2,25),counter(1,2,2,5,2),counter(2,3,5,5,10)]),
 dict(samples=[sample(0,3),sample(5,4),sample(9,6)],resets=[rst(2,5,None),rst(7,None,2)],max_rate=2),
 dict(pairs=[pair('r1',2,3,4,6),pair('r2',3,5,2,4),pair('r3',1,1,1,2)],threshold=0),
 dict(windows=[dict(left=1,right=1),dict(left=1,right=-1),dict(left=-1,right=0),dict(left=-1,right=-1)]),
 dict(incidents=[symptom('i1',1,2,3,4),symptom('i2',3,5,2,4),symptom('i3',2,2,2,2)]),
 dict(status=[0,-1,1,-1,-1,0],max_transitions=2)]
def generated():
    r=random.Random(108)
    for j in range(10):
        yield 0,dict(clocks=[interval('a',0,1),interval('b',-2,2)],messages=[msg('a','b',0,j%4,1,3)])
        yield 1,dict(events=[interval('a',-1,1),interval('b',0,3),interval('c',1,4)],constraints=[lag('a','b',j%3,j%3+1),lag('b','c',1,2)],queries=[link('a','c'),link('b','a')])
        yield 2,dict(durations=[r.randrange(1,5) for _ in range(4)],arcs=[link(0,1),link(0,2),link(1,3),link(2,3)],reductions=[0,1,1,1])
        yield 3,dict(spans=[span('r',None,'root')]+[span(str(i),'r','a' if i%2 else 'b') for i in range(j%4)],rules=[rule('root','a',0,1)])
        yield 4,dict(start=0,end=6,children=[child(0,1,2,3),child(2,3,3,4+j%2)])
        yield 5,dict(modulus=5,pairs=[counter(0,1,j%5,(j+1)%5,j),counter(2,3,0,0,10)])
        yield 6,dict(samples=[sample(0,j%3),sample(4,3)],resets=[rst(2,None,j%3)],max_rate=2)
        yield 7,dict(pairs=[pair('a',0,1,j%3,j%3+1),pair('b',1,2,0,1)],threshold=j%3-1)
        yield 8,dict(windows=[dict(left=r.choice([-1,0,1]),right=r.choice([-1,0,1])) for _ in range(4)])
        yield 9,dict(incidents=[symptom('a',0,1,j%3,j%3+1),symptom('b',1,2,0,1)])
        yield 10,dict(status=[r.choice([-1,0,1]) for _ in range(6)],max_transitions=j%4)
    yield 0,dict(clocks=[interval('a',0,0),interval('b',0,0)],messages=[msg('a','b',2,1,0,1)])
    yield 4,dict(start=0,end=4,children=[child(1,3,2,4)])
    yield 8,dict(windows=[dict(left=0,right=0)])
    yield 8,dict(windows=[dict(left=-1,right=0)])
    yield 10,dict(status=[1,0,1],max_transitions=1)
def refusals():
    return [
        (0,dict(clocks=[interval('a',0,1)],messages=[msg('a','b',0,0,0,1)])),
        (1,dict(events=[interval('a',0,1)],constraints=[],queries=[link('a','b')])),
        (2,dict(durations=[1,1],arcs=[link(0,1),link(1,0)],reductions=[0,0])),
        (3,dict(spans=[span('a','b','x'),span('b','a','x')],rules=[])),
        (4,dict(start=0,end=4,children=[child(3,4,0,2)])),
        (5,dict(modulus=5,pairs=[counter(0,1,5,0,1)])),
        (6,dict(samples=[sample(0,3),sample(2,2)],resets=[],max_rate=2)),
        (7,dict(pairs=[pair('x',2,1,0,1)],threshold=0)),
        (8,dict(windows=[dict(left=2,right=0)])),
        (9,dict(incidents=[symptom('x',0,1,2,1)])),
        (10,dict(status=[0,1],max_transitions=2))
    ]
def main():
    inp=json.loads((ROOT/'input.json').read_text());expected=json.loads((ROOT/'expected.json').read_text())
    exact(inp,{n+'_'+k:v for (n,_,_,_),d in zip(OPS,FIX) for k,v in d.items()})
    for i,(n,_,_,_) in enumerate(OPS):exact(FNS[i](FIX[i]),expected[n])
    assert expected['clocks']['bounds'][1]==dict(id='B',lower='-1',upper='1')
    assert expected['events']['lags'][0]==dict(link('a','c'),lower='2',upper='3')
    assert expected['critical']['baseline']==7 and expected['critical']['sensitivities'][1]['improvement']==1
    assert expected['children']['orphans']==[dict(id='z',missing_parent='lost')]
    assert expected['exclusive']['exclusive_lower']=='2' and expected['exclusive']['exclusive_upper']=='6'
    assert expected['wrap']['pairs'][0]['possibilities']=='3' and expected['reset']['delta_upper']=='14'
    assert expected['latency']['median_lower']=='0' and expected['jaccard']['lower']=='1/4'
    assert expected['onset']['mean_lag_lower']=='-2/3' and expected['outage']['down_upper']==4
    refs=[(i,d,FNS[i](d)) for i,d in generated()];assert len(refs)==115
    print('Independent synthetic observability references: 11 fixture +',len(refs),'generated; 11 native refusal fixtures prepared')
    if sys.argv[1:]==['--oracle-only']:return
    cli=Path(sys.argv[1]).resolve();assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30)
    with tempfile.TemporaryDirectory(prefix='observability108-proof-') as td:
        td=Path(td);i=td/'input.json';j=td/'formula.json';l=td/'formula.loom'
        a=call('run-text',ROOT/'formula.loom','--input',ROOT/'input.json');b=call('run',ROOT/'formula.json','--input',ROOT/'input.json')
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a,b);exact(json.loads(a.stdout),expected)
        for ix,d,w,bad in [(ix,d,w,False) for ix,d,w in refs]+[(ix,d,None,True) for ix,d in refusals()]:
            n,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='observability_'+n,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
            l.write_text('loom 1; formula observability_'+n+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
            a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
            if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
            else:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
    print('Native dual DSL PASS')
if __name__=='__main__':main()
