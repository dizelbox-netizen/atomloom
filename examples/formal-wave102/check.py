"""Independent finite synthetic model references; no external system."""
from pathlib import Path
from itertools import combinations, product
import hashlib,json,random,subprocess,sys,tempfile
ROOT=Path(__file__).resolve().parent
OPS=[
 ('invariant','logic.audit_finite_inductive_invariant',dict(model='object',invariant='array'),'f102Invariant'),
 ('milestones','logic.shortest_ordered_milestone_trace',dict(model='object',milestones='array',forbidden='array'),'f102Milestones'),
 ('inclusion','logic.shortest_nfa_inclusion_counterexample',dict(left='object',right='object'),'f102Inclusion'),
 ('opacity','logic.shortest_nfa_current_state_disclosure',dict(model='object',secret='array'),'f102Opacity'),
 ('simulation','logic.greatest_cross_model_forward_simulation',dict(left='object',right='object'),'f102Simulation'),
 ('weak','logic.refine_tau_weak_bisimulation',dict(model='object'),'f102Weak'),
 ('diamonds','logic.audit_partial_action_commutation_diamonds',dict(model='object',action_pairs='records'),'f102Diamonds'),
 ('monitor','logic.classify_dfa_monitor_prefix_verdict',dict(model='object',prefix='array'),'f102Monitor'),
 ('fault','logic.find_bounded_fault_observation_ambiguity',dict(model='object',fault_states='array',delay='int64'),'f102Fault'),
 ('homing','logic.shortest_mealy_homing_word_int',dict(next='array',outputs='array'),'f102Homing'),
 ('nonblocking','logic.audit_reachable_nonblocking_model',dict(model='object'),'f102Nonblocking'),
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
def model(n,k,initial,accepting,edges):
    return dict(state_count=n,alphabet_size=k,initial=list(initial),accepting=list(accepting),edges=[dict(zip(('from','symbol','to'),x)) for x in edges])
def edges(m):return sorted((e['from'],e['symbol'],e['to']) for e in m['edges'])
def successors(m,s):return [(a,t) for x,a,t in edges(m) if x==s]
def subset(m,states,a):return frozenset(t for s in states for x,b,t in edges(m) if x==s and a==b)
def invariant(d):
    m=d['model'];inv=set(d['invariant']);outside=sorted(set(m['initial'])-inv);esc=[dict(zip(('from','symbol','to'),(a,s,b))) for a,s,b in edges(m) if a in inv and b not in inv]
    return dict(inductive=not outside and not esc,initial_outside=outside,escaping_edges=esc)
def milestones(d):
    m=d['model'];ban=set(d['forbidden']);target=d['milestones']
    def progress(path):
        i=0
        for s in path:
            if i<len(target) and s==target[i]:i+=1
        return i
    # Enumerate complete path layers, prune only repeated (last, consumed) states.
    q=[([s],[]) for s in sorted(m['initial']) if s not in ban];seen=set()
    while q:
        nq=[]
        for path,w in q:
            p=progress(path);key=(path[-1],p)
            if key in seen:continue
            seen.add(key)
            if p==len(target):return dict(found=True,states=path,word=w)
            nq += [(path+[t],w+[a]) for a,t in successors(m,path[-1]) if t not in ban]
        q=nq
    return dict(found=False,states=None,word=None)
def belief(m,w):
    # Recompute from the entire word rather than reusing transition-product result.
    current=frozenset(m['initial'])
    for a in w:current=subset(m,current,a)
    return current
def belief_search(d,op):
    l=d['model'] if op else d['left'];r=d['right'] if not op else None
    q=[[]];seen=set()
    while q:
        nq=[]
        for w in q:
            a=belief(l,w);b=belief(r,w) if r else frozenset()
            if not a or (a,b) in seen:continue
            seen.add((a,b))
            bad=a<=set(d['secret']) if op else bool(a&set(l['accepting'])) and not b&set(r['accepting'])
            if bad:
                return dict(found=True,word=w,possible_states=sorted(a)) if op else dict(found=True,word=w,left_states=sorted(a),right_states=sorted(b))
            nq.extend(w+[x] for x in range(l['alphabet_size']))
        q=nq
    return dict(found=False,word=None,possible_states=None) if op else dict(found=False,word=None,left_states=None,right_states=None)
def relation(l,r,symmetric=False):
    le,re=set(l['accepting']),set(r['accepting']);allpairs=set(product(range(l['state_count']),range(r['state_count'])))
    p={(i,j) for i,j in allpairs if (not i in le or j in re) and (not symmetric or not j in re or i in le)}
    # Simultaneous set elimination; matches are witnessed by original explicit edge tuples.
    while True:
        z=set()
        for i,j in p:
            a,b=successors(l,i),successors(r,j)
            if all(any(x==y and (u,v) in p for y,v in b) for x,u in a) and (not symmetric or all(any(x==y and (u,v) in p for x,u in a) for y,v in b)):
                z.add((i,j))
        if z==p:return z
        p=z
def simulation(d):
    l,r=d['left'],d['right'];p=relation(l,r);unmatched=[i for i in sorted(l['initial']) if all((i,j) not in p for j in r['initial'])]
    return dict(simulated=not unmatched,unmatched_initial=unmatched,relation=[dict(left=i,right=j) for i,j in sorted(p)])
def weak(d):
    m=d['model'];n=m['state_count'];t=edges(m)
    # Exhaustive reachability of tau paths using boolean transitive closure.
    C={(s,s) for s in range(n)}|{(s,u) for s,a,u in t if a==-1}
    for k in range(n):
        C|={(i,j) for i in range(n) for j in range(n) if (i,k) in C and (k,j) in C}
    sat={(i,-1,j) for i,j in C}|{(i,a,j) for i,u in C for x,a,v in t if u==x and a>=0 for y,j in C if v==y}
    z=model(n,m['alphabet_size'],m['initial'],m['accepting'],sat);p=relation(z,z,True)
    cs=[]
    for i in range(n):
        c=sorted(j for j in range(n) if (i,j) in p)
        if i==min(c):cs.append(c)
    return dict(classes=cs)
def diamonds(d):
    m=d['model'];tr={(s,a):t for s,a,t in edges(m)};v=[];n=0
    for s in range(m['state_count']):
        for a,b in sorted((r['first'],r['second']) for r in d['action_pairs']):
            if (s,a) not in tr or (s,b) not in tr:continue
            n+=1;x=tr.get((tr[s,a],b));y=tr.get((tr[s,b],a))
            if x is None or x!=y:v.append(dict(state=s,first=a,second=b,first_then_second=x,second_then_first=y))
    return dict(commute=not v,checked=n,violations=v)
def monitor(d):
    m=d['model'];s=next(iter(belief(m,d['prefix'])));base=model(m['state_count'],m['alphabet_size'],[s],m['accepting'],edges(m))
    # Brute words in length/lex order, shortest possible suffix <= n-1.
    good=bad=None
    for k in range(m['state_count']):
        for w in product(range(m['alphabet_size']),repeat=k):
            accepted=bool(belief(base,w)&set(m['accepting']))
            if accepted and good is None:good=list(w)
            elif not accepted and bad is None:bad=list(w)
        if good is not None and bad is not None:break
    return dict(state=s,verdict='permanent_reject' if good is None else 'permanent_accept' if bad is None else 'inconclusive',accepting_suffix=good,rejecting_suffix=bad)
def fault(d):
    m=d['model'];F=set(d['fault_states']);delay=d['delay']
    q=[([a],[b],[]) for a in sorted(m['initial']) for b in sorted(m['initial']) if b not in F];seen=set()
    while q:
        nq=[]
        for a,b,w in q:
            age=len(a)-1-next((i for i,s in enumerate(a) if s in F),len(a));key=(a[-1],b[-1],age)
            if key in seen:continue
            seen.add(key)
            if age>=delay:return dict(found=True,word=w,fault_trace=a,fault_free_trace=b)
            for s,u in successors(m,a[-1]):
                nq += [(a+[u],b+[v],w+[s]) for t,v in successors(m,b[-1]) if t==s and v not in F]
        q=nq
    return dict(found=False,word=None,fault_trace=None,fault_free_trace=None)
def homing(d):
    N,O=d['next'],d['outputs'];n=len(N);k=len(N[0]);q=[[]];seen=set()
    while q:
        nq=[]
        for w in q:
            # Simulate each entire word from each possible initial state.
            histories={}
            for i in range(n):
                s=i;y=[]
                for a in w:y.append(O[s][a]);s=N[s][a]
                histories.setdefault(tuple(y),set()).add(s)
            amb=frozenset(x for v in histories.values() for x in combinations(sorted(v),2))
            if amb in seen:continue
            seen.add(amb)
            if not amb:return dict(found=True,word=w)
            nq.extend(w+[a] for a in range(k))
        q=nq
    return dict(found=False,word=None)
def nonblocking(d):
    m=d['model'];n=m['state_count'];acc=set(m['accepting'])
    # Direct bounded all-pairs reachability by set expansion per start.
    def reach(s):
        z={s}
        for _ in range(n):z|={t for a,_,t in edges(m) if a in z}
        return z
    reached=set().union(*(reach(s) for s in m['initial']));blocking={s for s in reached if not reach(s)&acc}
    q=[([s],[]) for s in sorted(m['initial'])];seen=set();ws=ww=None
    while q:
        nq=[]
        for path,w in q:
            s=path[-1]
            if s in seen:continue
            seen.add(s)
            if s in blocking:ws,ww=path,w;q=[];nq=[];break
            nq += [(path+[t],w+[a]) for a,t in successors(m,s)]
        q=nq
    return dict(nonblocking=not blocking,reachable=sorted(reached),blocking=sorted(blocking),witness_states=ws,witness_word=ww)
FNS=[invariant,milestones,lambda d:belief_search(d,False),lambda d:belief_search(d,True),simulation,weak,diamonds,monitor,fault,homing,nonblocking]
M=model(4,2,[0],[2],[(0,0,1),(0,0,3),(1,1,2),(3,1,3)])
R=model(3,2,[0],[2],[(0,0,1),(1,0,2),(2,1,2)])
D=model(3,2,[0],[2],[(0,0,1),(0,1,2),(1,0,1),(2,0,2),(2,1,2)])
T=model(3,2,[0],[2],[(0,0,1),(0,1,2),(1,0,2),(1,1,1),(2,0,2),(2,1,2)])
W=model(3,1,[0],[2],[(0,-1,1),(1,0,2),(0,0,2)])
FIX=[
 dict(model=M,invariant=[0,1,2]),dict(model=M,milestones=[1,2],forbidden=[3]),
 dict(left=M,right=R),dict(model=M,secret=[3]),dict(left=M,right=R),dict(model=W),
 dict(model=D,action_pairs=[dict(first=0,second=1)]),dict(model=T,prefix=[0]),
 dict(model=M,fault_states=[3],delay=1),
 dict(next=[[0,1],[1,2],[2,2]],outputs=[[0,0],[0,1],[1,0]]),dict(model=M)
]
def generated():
    rnd=random.Random(102)
    for j in range(10):
        n=rnd.randrange(2,4);k=2
        def rm(tau=False,det=False,total=False):
            es=[]
            for a in range(n):
                for s in range(-1 if tau else 0,k):
                    ns=[rnd.randrange(n)] if total or det and rnd.randrange(2) else [] if det else [b for b in range(n) if rnd.randrange(3)==0]
                    es.extend((a,s,b) for b in ns)
            return model(n,k,[0], [a for a in range(n) if rnd.randrange(2)],es)
        m=rm();r=rm()
        yield 0,dict(model=m,invariant=[a for a in range(n) if rnd.randrange(2)])
        yield 1,dict(model=m,milestones=[rnd.randrange(n),rnd.randrange(n)],forbidden=[n-1] if j%2 else [])
        yield 2,dict(left=m,right=r)
        yield 3,dict(model=m,secret=[n-1])
        yield 4,dict(left=m,right=r)
        yield 5,dict(model=rm(tau=True))
        yield 6,dict(model=rm(det=True),action_pairs=[dict(first=0,second=1)])
        yield 7,dict(model=rm(det=True,total=True),prefix=[0,1])
        yield 8,dict(model=m,fault_states=[n-1],delay=j%3)
        yield 9,dict(next=[[rnd.randrange(n) for _ in range(k)] for _ in range(n)],outputs=[[rnd.randrange(2) for _ in range(k)] for _ in range(n)])
        yield 10,dict(model=m)
def refusals():
    base=model(2,1,[0],[1],[(0,0,1)])
    duplicate=model(2,1,[0],[1],[(0,0,1),(0,0,1)])
    return [
        (0,dict(model=base,invariant=[0,0])),
        (0,dict(model=duplicate,invariant=[])),
        (1,dict(model=base,milestones=[],forbidden=[])),
        (2,dict(left=base,right=model(1,2,[0],[],[]))),
        (3,dict(model=base,secret=[2])),
        (4,dict(left=base,right=duplicate)),
        (5,dict(model=model(2,1,[0],[],[(0,-2,1)]))),
        (6,dict(model=base,action_pairs=[dict(first=0,second=0)])),
        (7,dict(model=base,prefix=[])),
        (8,dict(model=base,fault_states=[1],delay=9)),
        (9,dict(next=[[0,1],[0]],outputs=[[1,1],[0,0]])),
        (10,dict(model=model(13,1,[0],[],[]))),
    ]
def formula(i):
    n,atom,ports,fn=OPS[i]
    return dict(schema=1,name='formal_'+n,inputs=ports,steps=[dict(id='result',use=atom+'@1.0.0',with_={k:dict(ref='inputs.'+k) for k in ports})],outputs=dict(result=dict(ref='steps.result')))
def main():
    inputs=json.loads((ROOT/'input.json').read_text());expected=json.loads((ROOT/'expected.json').read_text())
    for i,(name,_,ports,_) in enumerate(OPS):
        exact(inputs,{**inputs,**{name+'_'+k:v for k,v in FIX[i].items()}})
        exact(FNS[i](FIX[i]),expected[name])
    assert expected['invariant']=={'inductive':False,'initial_outside':[],'escaping_edges':[{'from':0,'symbol':0,'to':3}]}
    assert expected['milestones']['states']==[0,1,2] and expected['inclusion']['word']==[0,1]
    assert expected['opacity']==dict(found=True,word=[0,1,1],possible_states=[3])
    assert expected['weak']['classes']==[[0,1],[2]] and expected['nonblocking']['blocking']==[3]
    assert expected['fault']['fault_trace']==[0,3,3] and expected['fault']['fault_free_trace']==[0,1,2]
    assert expected['homing']['word']==[0,1] and expected['monitor']['rejecting_suffix']==[]
    cases=list(generated());refs=[(i,d,FNS[i](d)) for i,d in cases]
    assert len(refs)==110
    print('Independent finite synthetic references: 11 fixture +',len(refs),'generated')
    if sys.argv[1:]==['--oracle-only']:return
    cli=Path(sys.argv[1]).resolve();assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30)
    with tempfile.TemporaryDirectory(prefix='formal102-proof-') as td:
        td=Path(td);inp=td/'input.json';js=td/'formula.json';loom=td/'formula.loom'
        a=call('run-text',ROOT/'formula.loom','--input',ROOT/'input.json');b=call('run',ROOT/'formula.json','--input',ROOT/'input.json')
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a,b);exact(json.loads(a.stdout),expected)
        for i,d,w,reject in [(i,d,w,False) for i,d,w in refs]+[(i,d,None,True) for i,d in refusals()]:
            n,atom,ports,_=OPS[i];f=formula(i);s=f['steps'][0];s['with']=s.pop('with_')
            js.write_text(json.dumps(f));loom.write_text('loom 1; formula formal_'+n+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+atom+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');inp.write_text(json.dumps(d))
            a=call('run-text',loom,'--input',inp);b=call('run',js,'--input',inp)
            if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(i,d,a,b)
            else:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(i,d,a,b);exact(json.loads(a.stdout),dict(result=w))
    print('Native dual DSL PASS')
if __name__=='__main__':main()
