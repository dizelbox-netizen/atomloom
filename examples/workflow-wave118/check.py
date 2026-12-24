"""Independent bounded synthetic workflow model references; no execution."""
from pathlib import Path
from itertools import combinations,permutations,product
from fractions import Fraction as F
from functools import lru_cache
from collections import defaultdict,deque
import json,sys,tempfile,hashlib,subprocess,random
ROOT=Path(__file__).resolve().parent
OPS=[
 ('align','workflow.minimum_dag_trace_edit_alignment_int',dict(labels='array',arcs='records',observed='array',extra_cost='int64',missing_cost='int64',substitute_cost='int64'),'w118Align'),
 ('branches','workflow.enumerate_constrained_branch_presence_int',dict(costs='array',requirements='records',choices='records',required='array'),'w118Branches'),
 ('comp','workflow.reverse_compensation_closure_int',dict(node_count='int64',arcs='records',completed='array',compensatable='array'),'w118Comp'),
 ('retry','workflow.audit_recorded_retry_lifecycle_int',dict(attempts='records',backoff='records',earliest='int64',deadline='int64'),'w118Retry'),
 ('idem','workflow.audit_idempotency_attempt_evidence',dict(attempts='records'),'w118Idem'),
 ('checkpoint','workflow.minimum_checkpoint_replay_closure_int',dict(costs='array',arcs='records',nonrepeatable='array',checkpoints='records',targets='array'),'w118Checkpoint'),
 ('join','workflow.audit_recorded_quorum_join_int',dict(branches='array',quorum='int64',events='records'),'w118Join'),
 ('bounds','workflow.structured_virtual_workflow_bounds_int',dict(expression='object'),'w118Bounds'),
 ('acquire','workflow.explore_ordered_resource_acquisition_int',dict(capacity='array',requests='array'),'w118Acquire'),
 ('trace','workflow.compare_dependency_projected_traces',dict(alphabet='array',dependent='records',left='array',right='array'),'w118Trace'),
 ('distribution','workflow.finite_independent_outcome_work_distribution_int',dict(expression='object',scale='int64'),'w118Distribution')]
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys()
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def subsets(a):return [x for k in range(len(a)+1) for x in combinations(a,k)]
def mask(a):return sum(1<<i for i in a)
def arc(a,b):return {'from':a,'to':b}
def align(d):
    l=d['labels'];o=d['observed'];n=len(l);opts=[]
    # Independently enumerate every full topological order and solve each sequence-edit problem.
    for p in permutations(range(n)):
        if any(p.index(x['from'])>p.index(x['to']) for x in d['arcs']):continue
        @lru_cache(None)
        def go(j,i):
            if j==n and i==len(o):return 0,(),[]
            c=[]
            if j<n and i<len(o):
                a,b,w=go(j+1,i+1);k='match' if l[p[j]]==o[i] else 'substitute';c.append((a+(d['substitute_cost'] if k=='substitute' else 0),((0,p[j]),)+b,[dict(kind=k,node=p[j],observed=i)]+w))
            if j<n:
                a,b,w=go(j+1,i);c.append((a+d['missing_cost'],((1,p[j]),)+b,[dict(kind='missing',node=p[j],observed=None)]+w))
            if i<len(o):
                a,b,w=go(j,i+1);c.append((a+d['extra_cost'],((2,0),)+b,[dict(kind='extra',node=None,observed=i)]+w))
            return min(c,key=lambda z:z[:2])
        opts.append(go(0,0))
    a,b,w=min(opts,key=lambda z:z[:2]);return dict(cost=a,alignment=w)
def branches(d):
    c=d['costs'];a=[]
    for z in subsets(list(range(len(c)))):
        s=set(z)
        if not set(d['required'])<=s:continue
        if any(x['node'] in s and not s&set(x['alternatives']) for x in d['requirements']):continue
        if any(not x['minimum']<=len(s&set(x['members']))<=x['maximum'] for x in d['choices']):continue
        a.append((sum(c[i] for i in s),mask(s),s))
    if not a:return dict(feasible_count=0,minimum_cost=None,maximum_cost=None,minimum_witness=None,maximum_witness=None,required_in_all=[],possible_in_any=[])
    l=min(a,key=lambda z:z[:2]);h=min(a,key=lambda z:(-z[0],z[1]))
    return dict(feasible_count=len(a),minimum_cost=l[0],maximum_cost=h[0],minimum_witness=sorted(l[2]),maximum_witness=sorted(h[2]),required_in_all=sorted(set.intersection(*(z[2] for z in a))),possible_in_any=sorted(set.union(*(z[2] for z in a))))
def comp(d):
    completed=set(d['completed']);rem=set(completed);ok=set(d['compensatable']);out=[]
    # Enumerate eligible sinks from transposed edge relation, then smallest ordinal.
    while True:
        cand=sorted(i for i in rem&ok if not any(x['from']==i and x['to'] in rem for x in d['arcs']))
        if not cand:break
        i=cand[0];rem.remove(i);out.append(i)
    return dict(compensation_order=out,residual=sorted(rem),unavailable=sorted(completed-ok))
def attempt(a,b,c):return dict(start=a,end=b,outcome=c)
def retry(d):
    rows=[];a=d['attempts']
    for i,x in enumerate(a):
        issues=[];delay=None
        if x['start']<d['earliest']:issues.append('before_earliest')
        if x['end']>d['deadline']:issues.append('after_deadline')
        if any(z['outcome']!='fail' for z in a[:i]):issues.append('after_terminal')
        if i:
            delay=x['start']-a[i-1]['end']
            if delay<0:issues.append('overlap')
            if i>len(d['backoff']):issues.append('retry_not_declared')
            elif not d['backoff'][i-1]['minimum']<=delay<=d['backoff'][i-1]['maximum']:issues.append('backoff_window')
        rows.append(dict(ordinal=i,delay=delay,issues=issues))
    return dict(attempts=rows,terminal_observed=any(x['outcome']!='fail' for x in a))
def idem(d):
    a=d['attempts'];rows=[]
    for k in sorted({x['key'] for x in a}):
        g=[x for x in a if x['key']==k];labels=lambda n:sorted({x[n] for x in g if x[n] is not None});r,s,e=map(labels,['request','result','effect'])
        rows.append(dict(key=k,attempts=len(g),request_labels=r,result_labels=s,effect_labels=e,request_conflict=len(r)>1,result_conflict=len(s)>1,multiple_effect_ids=len(e)>1,unknown_results=sum(x['result'] is None for x in g),unknown_effects=sum(x['effect'] is None for x in g)))
    return dict(keys=rows)
def checkpoint(d):
    c=d['costs'];rows=[]
    for x in d['checkpoints']:
        a=set(x['available']);target=set(d['targets']);opt=[]
        # Enumerate subsets of missing tasks satisfying all required outputs and predecessor availability.
        for z in subsets([i for i in range(len(c)) if i not in a]):
            s=set(z);available=s|a
            if target<=available and all(r['to'] not in s or r['from'] in available for r in d['arcs']):opt.append(s)
        need=set.intersection(*opt);blocked=need&set(d['nonrepeatable']);rows.append(dict(id=x['id'],replay=sorted(need),blocked=sorted(blocked),cost=None if blocked else sum(c[i] for i in need)))
    choices=[(x['cost'],i,x['id']) for i,x in enumerate(rows) if x['cost'] is not None]
    best=min(choices) if choices else None
    return dict(candidates=rows,selected=best[2] if best else None,cost=best[0] if best else None)
def join(d):
    state={x:'pending' for x in d['branches']};q=d['quorum'];out=[]
    def status():
        n=sum(x=='complete' for x in state.values());p=sum(x=='pending' for x in state.values());return n,p,'ready' if n>=q else 'impossible' if n+p<q else 'waiting'
    for i,x in enumerate(d['events']):
        k=x['kind'];b=x['branch'];event='recorded'
        if k=='join':event=status()[2];event='premature' if event=='waiting' else event
        elif state[b]!='pending':event='duplicate_terminal'
        else:state[b]=k
        n,p,s=status();out.append(dict(ordinal=i,event_status=event,completed=n,pending=p,join_status=s))
    return dict(events=out,final_status=status()[2])
def task(w,d):return dict(kind='task',work=w,duration=d)
def expr(k,*a):return dict(kind=k,children=list(a))
def repeat(l,h,b):return dict(kind='repeat',minimum=l,maximum=h,body=b)
def bounds(d):
    # Enumerate all finite branch/repeat choices for small reference expressions.
    def vals(x):
        k=x['kind']
        if k=='task':return [(x['work'],x['duration'],1)]
        if k=='repeat':
            v=vals(x['body']);return [(sum(a for a,_,_ in z),sum(b for _,b,_ in z),sum(c for _,_,c in z)) for n in range(x['minimum'],x['maximum']+1) for z in product(v,repeat=n)]
        a=[vals(z) for z in x['children']]
        if k=='choice':return sum(a,[])
        return [(sum(w for w,_,_ in z),max(t for _,t,_ in z) if k=='parallel' else sum(t for _,t,_ in z),sum(n for _,_,n in z)) for z in product(*a)]
    a=vals(d['expression']);o={}
    for i,k in enumerate(['work','wall','tasks']):o['minimum_'+k]=str(min(z[i] for z in a));o['maximum_'+k]=str(max(z[i] for z in a))
    return o
def acquire(d):
    req=d['requests'];cap=d['capacity'];start=(0,)*len(req);front=[start];path={start:[]};dead=[];terminal=0
    for z in front:
        active=[j for j,i in enumerate(z) if i<=len(req[j])]
        if not active:terminal+=1;continue
        holdings=[req[j][:z[j]].count(r) for r in range(len(cap)) for j in active]
        used=[sum(req[j][:z[j]].count(r) for j in active) for r in range(len(cap))]
        moves=[]
        for j in active:
            i=z[j]
            if i<len(req[j]) and used[req[j][i]]==cap[req[j][i]]:continue
            v=list(z);v[j]+=1;v=tuple(v);moves.append(v)
            if v not in path:path[v]=path[z]+[dict(task=j,kind='finish' if i==len(req[j]) else 'acquire')];front.append(v)
        if not moves:dead.append(z)
    first=dead[0] if dead else None;return dict(reachable_states=len(front),terminal_states=terminal,deadlock_states=len(dead),first_deadlock=list(first) if first is not None else None,witness=path[first] if first is not None else None)
def trace(d):
    a=sorted(d['alphabet']);dep={frozenset(r.values()) for r in d['dependent']};bad=[]
    for i,x in enumerate(a):
        for y in a[i:]:
            if x!=y and frozenset([x,y]) not in dep:continue
            l=[z for z in d['left'] if z in [x,y]];r=[z for z in d['right'] if z in [x,y]]
            if l!=r:bad.append(dict(left_label=x,right_label=y,left_projection=l,right_projection=r))
    return dict(equivalent=not bad,mismatches=bad)
def trial(p,w):return dict(kind='task',success=p,work=w)
def retryexpr(n,b):return dict(kind='retry',attempts=n,body=b)
def distribution(d):
    sc=d['scale']
    # Expand path outcomes recursively and aggregate afterward, no mass DP.
    def run(x):
        k=x['kind']
        if k=='task':return [(True,x['work'],F(x['success'],sc)),(False,x['work'],F(sc-x['success'],sc))]
        a=[x['body']]*x['attempts'] if k=='retry' else x['children'];cont=k=='sequence';r=[]
        def go(i,w,p):
            if not p:return
            if i==len(a):r.append((cont,w,p));return
            for s,v,q in run(a[i]):
                if not q:continue
                if s==cont:go(i+1,w+v,p*q)
                else:r.append((s,w+v,p*q))
        go(0,0,F(1));return r
    m=defaultdict(F)
    for s,w,p in run(d['expression']):
        if p:m[s,w]+=p
    rows=[dict(success=s,work=w,mass=str(p)) for (s,w),p in sorted(m.items(),key=lambda z:(z[0][1],z[0][0]))]
    return dict(outcomes=rows,success_probability=str(sum((p for (s,_),p in m.items() if s),F(0))),expected_work=str(sum((w*p for (_,w),p in m.items()),F(0))))
FNS=[align,branches,comp,retry,idem,checkpoint,join,bounds,acquire,trace,distribution]
DAG=[arc(0,2),arc(1,2)]
FIX=[
 dict(labels=['a','b','c'],arcs=DAG,observed=['b','x','c'],extra_cost=2,missing_cost=2,substitute_cost=1),
 dict(costs=[2,3,5],requirements=[dict(node=2,alternatives=[0,1])],choices=[dict(members=[0,1],minimum=1,maximum=1)],required=[2]),
 dict(node_count=4,arcs=[arc(0,1),arc(0,2),arc(2,3)],completed=[0,1,2,3],compensatable=[0,1,3]),
 dict(attempts=[attempt(0,2,'fail'),attempt(4,5,'success'),attempt(6,9,'fail')],backoff=[dict(minimum=1,maximum=3)],earliest=0,deadline=8),
 dict(attempts=[dict(key='K',attempt='a',request='r',result='ok',effect='e1'),dict(key='K',attempt='b',request='r',result='ok',effect='e2'),dict(key='J',attempt='c',request='other',result=None,effect=None)]),
 dict(costs=[2,3,5],arcs=DAG,nonrepeatable=[0],checkpoints=[dict(id='a',available=[]),dict(id='b',available=[0]),dict(id='c',available=[2])],targets=[2]),
 dict(branches=['a','b','c'],quorum=2,events=[dict(kind='join',branch=None),dict(kind='complete',branch='a'),dict(kind='fail',branch='b'),dict(kind='complete',branch='c'),dict(kind='join',branch=None)]),
 dict(expression=expr('sequence',task(1,2),expr('parallel',task(3,4),repeat(1,2,task(2,3))),expr('choice',task(1,1),task(8,2)))),
 dict(capacity=[1,1],requests=[[0,1],[1,0]]),
 dict(alphabet=['a','b','c'],dependent=[dict(left='a',right='c')],left=['a','b','c'],right=['b','a','c']),
 dict(expression=expr('sequence',trial(2,1),retryexpr(2,trial(1,3))),scale=2)]
def generated():
    r=random.Random(118)
    for j in range(10):
        yield 0,dict(FIX[0],observed=[r.choice(['a','b','c','z']) for _ in range(j%5)],extra_cost=j%3,missing_cost=j%4,substitute_cost=j%2)
        yield 1,dict(FIX[1],costs=[j%3,2,1],choices=[dict(members=[0,1],minimum=j%2,maximum=1)])
        yield 2,dict(FIX[2],compensatable=[i for i in range(4) if r.randrange(2)])
        yield 3,dict(FIX[3],attempts=[attempt(0,1,'fail'),attempt(j%4,j%4+1,'success')],deadline=j%5)
        yield 4,dict(attempts=[dict(key='x',attempt=str(i),request=r.choice(['r','s']),result=r.choice([None,'r','s']),effect=r.choice([None,'e','f'])) for i in range(j%5)])
        yield 5,dict(FIX[5],nonrepeatable=[i for i in range(3) if r.randrange(2)])
        yield 6,dict(FIX[6],quorum=j%3+1,events=FIX[6]['events'][:j%6])
        yield 7,dict(expression=expr('parallel',task(j,1),repeat(j%2,j%2+1,expr('choice',task(2,3),task(3,2)))))
        yield 8,dict(capacity=[j%3,1],requests=[[0,1],[1,0]][:j%2+1])
        yield 9,dict(FIX[9],right=[r.choice('abc') for _ in range(j%4)])
        yield 10,dict(expression=expr('fallback',trial(j%3,1),retryexpr(j%3+1,trial((j+1)%3,2))),scale=2)
    yield 0,dict(labels=['a'],arcs=[],observed=[],extra_cost=1,missing_cost=2,substitute_cost=1)
    yield 6,dict(branches=['a'],quorum=1,events=[dict(kind='fail',branch='a'),dict(kind='join',branch=None)])
    yield 7,dict(expression=repeat(0,0,task(3,4)))
    yield 8,dict(capacity=[0],requests=[[0]])
    yield 10,dict(expression=trial(0,0),scale=1)
def refusals():
    c=[dict(arcs=[arc(0,1),arc(1,0)]),dict(requirements=[dict(node=0,alternatives=[0])]),dict(completed=[2]),dict(attempts=[attempt(2,1,'fail')]),dict(attempts=[FIX[4]['attempts'][0]]*2),dict(checkpoints=[dict(id='a',available=[]),dict(id='a',available=[])]),dict(quorum=0),dict(expression=repeat(2,1,task(1,1))),dict(requests=[[2]]),dict(right=['x']),dict(scale=0)]
    return [(i,dict(FIX[i],**x)) for i,x in enumerate(c)]
def main():
    inp=json.loads((ROOT/'input.json').read_text());expected=json.loads((ROOT/'expected.json').read_text())
    exact(inp,{n+'_'+k:v for (n,_,_,_),d in zip(OPS,FIX) for k,v in d.items()})
    for i,(n,_,_,_) in enumerate(OPS):exact(FNS[i](FIX[i]),expected[n])
    assert expected['align']['cost']==1
    assert expected['branches']['minimum_cost']==7 and expected['branches']['maximum_cost']==8
    assert expected['comp']['compensation_order']==[1,3] and expected['comp']['residual']==[0,2]
    assert expected['retry']['attempts'][2]['issues']==['after_deadline','after_terminal','retry_not_declared']
    assert expected['idem']['keys'][1]['multiple_effect_ids']
    assert expected['checkpoint']['selected']=='c' and expected['checkpoint']['cost']==0
    assert expected['join']['events'][0]['event_status']=='premature' and expected['join']['final_status']=='ready'
    assert expected['acquire']['deadlock_states']==1 and expected['acquire']['terminal_states']==1
    assert expected['trace']['equivalent']
    assert expected['distribution']['success_probability']=='3/4' and expected['distribution']['expected_work']=='11/2'
    refs=[(i,d,FNS[i](d)) for i,d in generated()];assert len(refs)==115
    print('Independent finite workflow models: 11 fixture +',len(refs),'generated; 11 native refusal fixtures prepared')
    if sys.argv[1:]==['--oracle-only']:return
    cli=Path(sys.argv[1]).resolve();assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30)
    with tempfile.TemporaryDirectory(prefix='workflow118-proof-') as td:
        td=Path(td);i=td/'input.json';j=td/'formula.json';l=td/'formula.loom'
        a=call('run-text',ROOT/'formula.loom','--input',ROOT/'input.json');b=call('run',ROOT/'formula.json','--input',ROOT/'input.json')
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a,b);exact(json.loads(a.stdout),expected)
        for ix,d,w,bad in [(ix,d,w,False) for ix,d,w in refs]+[(ix,d,None,True) for ix,d in refusals()]:
            n,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='workflow118_'+n,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
            l.write_text('loom 1; formula workflow118_'+n+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
            a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
            if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
            else:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
    print('Native dual DSL PASS')
if __name__=='__main__':main()
