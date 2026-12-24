"""Independent finite graph and probability oracles, no external services."""
from pathlib import Path
from fractions import Fraction as F
import hashlib,itertools,json,random,subprocess,sys,tempfile
root=Path(__file__).resolve().parent
def gp(**extra):return dict(node_count='int64',arcs='records',**extra)
OPS=[
 ('separation','causal.audit_d_separation',gp(left='array',right='array',conditioned='array')),
 ('backdoor','causal.enumerate_minimal_backdoor_sets',gp(exposure='int64',outcome='int64',candidates='array')),
 ('frontdoor','causal.audit_frontdoor_criterion',gp(exposure='int64',outcome='int64',mediators='array')),
 ('equivalence','causal.audit_dag_markov_equivalence',gp(other_arcs='records')),
 ('instrument_check','causal.audit_graphical_instrument_criterion',gp(instrument='int64',exposure='int64',outcome='int64',conditioned='array')),
 ('bayes','probability.binary_bayesian_dag_query_int',gp(tables='array',scale='int64',evidence='records',query='records',intervention='records')),
 ('counterfactual','causal.binary_scm_counterfactual_int',gp(mechanisms='array',noise_weights='array',scale='int64',evidence='records',query='records',intervention='records')),
 ('empirical','metrics.audit_empirical_conditional_independence_int',dict(cells='records')),
]
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys(),(a,b)
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def edges(d,key='arcs'):return {(r['from'],r['to']) for r in d[key]}
def directed_paths(n,e,left,right):
    def walk(path):
        if path[-1] in right:
            yield path;return
        for i in range(n):
            if i not in path and (path[-1],i) in e:yield from walk(path+[i])
    for i in left:yield from walk([i])
def desc(n,e,x):return {x}|{j for j in range(n) if list(directed_paths(n,e,[x],{j}))}
def sep(n,e,left,right,z):
    # Direct simple undirected path oracle, not moralization. An interior
    # collider must have some conditioned descendant (including itself).
    z=set(z);right=set(right)
    def walk(path):
        if path[-1] in right:
            for a,b,c in zip(path,path[1:],path[2:]):
                collider=(a,b) in e and (c,b) in e
                if collider and not desc(n,e,b)&z or not collider and b in z:return False
            return True
        return any(walk(path+[i]) for i in range(n) if i not in path and ((i,path[-1]) in e or (path[-1],i) in e))
    return not any(walk([i]) for i in left)
def removable(e,x):return {(a,b) for a,b in e if a not in x}
def separation(d):return dict(separated=sep(d['node_count'],edges(d),d['left'],d['right'],d['conditioned']))
def backdoor(d):
    n,e,x,y=d['node_count'],edges(d),d['exposure'],d['outcome'];c=set(d['candidates']);excluded=desc(n,e,x)&c;c-=excluded
    valid=[]
    for k in range(len(c)+1):
        for s in itertools.combinations(sorted(c),k):
            if sep(n,removable(e,{x}),[x],[y],s):valid.append(set(s))
    minimal=[sorted(s) for s in valid if not any(t<s for t in valid)]
    minimal.sort(key=lambda s:(len(s),sum(2**i for i in s)))
    return dict(sets=minimal,excluded_descendants=sorted(excluded))
def frontdoor(d):
    n,e,x,y=d['node_count'],edges(d),d['exposure'],d['outcome'];m=set(d['mediators'])
    paths=list(directed_paths(n,e,[x],{y}));on=bool(paths) and all(any(i in p for p in paths) for i in m)
    intercept=all(set(p)&m for p in paths)
    xm=sep(n,removable(e,{x}),[x],m,[])
    my=sep(n,removable(e,m),m,[y],[x])
    return dict(mediators_on_directed_paths=on,intercepts_all_directed_paths=intercept,exposure_mediator_backdoor_blocked=xm,mediator_outcome_backdoor_blocked_by_exposure=my,criterion_met=on and intercept and xm and my)
def equivalence(d):
    n=d['node_count'];a,b=edges(d),edges(d,'other_arcs')
    def skel(e):return {frozenset(t) for t in e}
    def cols(e):return {(i,j,k) for i,j,k in itertools.permutations(range(n),3) if i<k and (i,j) in e and (k,j) in e and frozenset((i,k)) not in skel(e)}
    # Independent equivalence via all single-pair conditional independences.
    s=skel(a)==skel(b);c=cols(a)==cols(b)
    if n<=5:
        eq=True
        for i,j in itertools.combinations(range(n),2):
            rest=[k for k in range(n) if k not in (i,j)]
            for size in range(len(rest)+1):
                for z in itertools.combinations(rest,size):eq &= sep(n,a,[i],[j],z)==sep(n,b,[i],[j],z)
        exact(eq,s and c)
    return dict(same_skeleton=s,same_unshielded_colliders=c,equivalent=s and c)
def instrument(d):
    n,e,x,y,i,z=d['node_count'],edges(d),d['exposure'],d['outcome'],d['instrument'],d['conditioned']
    pre=not ({i}|set(z))&desc(n,e,x);relevance=not sep(n,e,[i],[x],z);exclusion=sep(n,removable(e,{x}),[i],[y],z)
    return dict(instrument_and_conditioning_nondescendants=pre,graphically_connected_to_exposure=relevance,outcome_separated_after_removing_exposure_outgoing=exclusion,criterion_met=pre and relevance and exclusion)
def assignments(a):return {r['node']:r['value'] for r in a}
def matches(world,a):return all(world[i]==v for i,v in a.items())
def parent_list(d,i):return sorted(a for a,b in edges(d) if b==i)
def index(world,ps):return sum(world[i]*(2**j) for j,i in enumerate(ps))
def bayes(d):
    n,s=d['node_count'],d['scale'];ev,q,do=[assignments(d[k]) for k in ('evidence','query','intervention')]
    mass=F(0);hit=F(0);total=F(0)
    for w in itertools.product((0,1),repeat=n):
        if not matches(w,do):continue
        p=F(1)
        for i,v in enumerate(w):
            if i not in do:
                chance=F(d['tables'][i][index(w,parent_list(d,i))],s);p*=chance if v else 1-chance
        total+=p
        if matches(w,ev):
            mass+=p
            if matches(w,q):hit+=p
    exact(total,F(1));assert mass
    return dict(evidence_probability=str(mass),conditional_probability=str(hit/mass))
def counterfactual(d):
    n,s=d['node_count'],d['scale'];ev,q,do=[assignments(d[k]) for k in ('evidence','query','intervention')]
    def solve(noise,fix):
        # Recursive Boolean evaluation; independent of topological iteration.
        cache=dict(fix)
        def val(i):
            if i not in cache:
                ps=parent_list(d,i);k=sum(val(j)*2**pos for pos,j in enumerate(ps))+noise[i]*2**len(ps)
                cache[i]=d['mechanisms'][i][k]
            return cache[i]
        return tuple(val(i) for i in range(n))
    mass=F(0);hit=F(0)
    for noise in itertools.product((0,1),repeat=n):
        factual=solve(noise,{})
        if not matches(factual,ev):continue
        p=F(1)
        for i,v in enumerate(noise):
            w=F(d['noise_weights'][i],s);p*=w if v else 1-w
        mass+=p
        if matches(solve(noise,do),q):hit+=p
    assert mass;return dict(evidence_probability=str(mass),conditional_probability=str(hit/mass))
def empirical(d):
    rows=d['cells'];zs=sorted({r['stratum'] for r in rows});w=None
    for z in zs:
        rs=[r for r in rows if r['stratum']==z];total=sum(r['count'] for r in rs)
        for x in sorted({r['x'] for r in rs}):
            for y in sorted({r['y'] for r in rs}):
                a=sum(r['count'] for r in rs if r['x']==x and r['y']==y);b=sum(r['count'] for r in rs if r['x']==x);c=sum(r['count'] for r in rs if r['y']==y)
                if F(a,total)!=F(b,total)*F(c,total) and w is None:w=dict(stratum=z,x=x,y=y,joint_times_total=str(a*total),marginal_product=str(b*c))
    return dict(independent=w is None,strata=len(zs),first_witness=w)
ORACLE=dict(separation=separation,backdoor=backdoor,frontdoor=frontdoor,equivalence=equivalence,instrument_check=instrument,bayes=bayes,counterfactual=counterfactual,empirical=empirical)
def graph(n,es):return dict(node_count=n,arcs=[{'from':a,'to':b} for a,b in es])
def ass(*xs):return [dict(node=i,value=v) for i,v in xs]
def cases():
    rng=random.Random(62023)
    # Exhaust all 3-node forward DAGs and conditioning choices for every pair.
    possible=list(itertools.combinations(range(3),2))
    for mask in range(8):
        g=graph(3,[e for i,e in enumerate(possible) if mask>>i&1])
        for i,j in itertools.combinations(range(3),2):
            k=3-i-j
            for z in ([],[k]):yield 'separation',dict(g,left=[i],right=[j],conditioned=z)
        yield 'backdoor',dict(g,exposure=0,outcome=2,candidates=[1])
        yield 'frontdoor',dict(g,exposure=0,outcome=2,mediators=[1])
        yield 'equivalence',dict(g,other_arcs=[{'from':b,'to':a} for a,b in edges(g)])
        yield 'instrument_check',dict(g,instrument=0,exposure=1,outcome=2,conditioned=[])
    # Nontrivial parallel mediator paths, direct bypass and collider-descendant.
    g=graph(4,[(0,1),(0,2),(1,3),(2,3)])
    for m in ([1,2],[1]):yield 'frontdoor',dict(g,exposure=0,outcome=3,mediators=m)
    yield 'frontdoor',dict(graph(4,[(0,1),(0,2),(1,3),(2,3),(0,3)]),exposure=0,outcome=3,mediators=[1,2])
    yield 'separation',dict(graph(4,[(0,2),(1,2),(2,3)]),left=[0],right=[1],conditioned=[3])
    yield 'backdoor',dict(graph(5,[(2,0),(2,3),(3,1),(0,1),(0,4)]),exposure=0,outcome=1,candidates=[2,3,4])
    for trial in range(8):
        order=list(range(4));rng.shuffle(order);g=graph(4,[(a,b) for a,b in itertools.combinations(order,2) if rng.randrange(2)])
        yield 'separation',dict(g,left=[0],right=[1],conditioned=[2,3])
        yield 'backdoor',dict(g,exposure=0,outcome=3,candidates=[1,2])
        tables=[[rng.randrange(1,4) for _ in range(2**len(parent_list(g,i)))] for i in range(4)]
        yield 'bayes',dict(g,tables=tables,scale=4,evidence=ass((0,1)),query=ass((3,1)),intervention=ass((1,0)))
        mech=[[rng.randrange(2) for _ in range(2**(1+len(parent_list(g,i))))] for i in range(4)]
        # Empty evidence ensures nonzero mass for randomized mechanisms.
        yield 'counterfactual',dict(g,mechanisms=mech,noise_weights=[1,2,3,4],scale=4,evidence=[],query=ass((3,1)),intervention=ass((0,1)))
        rows=[dict(stratum=z,x=x,y=y,count=rng.randrange(1,4)) for z,x,y in itertools.product(range(2),repeat=3)]
        yield 'empirical',dict(cells=rows)
    # Exact observational mixing vs do and shared-noise counterfactual.
    g=graph(2,[(0,1)])
    yield 'bayes',dict(g,tables=[[1],[0,2]],scale=2,evidence=[],query=ass((1,1)),intervention=[])
    yield 'bayes',dict(g,tables=[[1],[0,2]],scale=2,evidence=[],query=ass((1,1)),intervention=ass((0,1)))
    yield 'counterfactual',dict(g,mechanisms=[[0,1],[0,1,1,0]],noise_weights=[1,1],scale=2,evidence=ass((0,0),(1,1)),query=ass((1,0)),intervention=ass((0,1)))
    yield 'empirical',dict(cells=[dict(stratum=0,x=x,y=y,count=(1<<63)-1) for x,y in itertools.product(range(2),repeat=2)])
    yield 'empirical',dict(cells=[dict(stratum=-1,x=0,y=0,count=1),dict(stratum=-1,x=1,y=1,count=1)])
BAD=[
 ('separation',dict(graph(3,[(0,1),(1,0)]),left=[0],right=[2],conditioned=[])),
 ('separation',dict(graph(3,[]),left=[0],right=[1],conditioned=[0])),
 ('backdoor',dict(graph(3,[]),exposure=0,outcome=2,candidates=[1,1])),
 ('frontdoor',dict(graph(3,[]),exposure=0,outcome=2,mediators=[0])),
 ('equivalence',dict(graph(3,[]),other_arcs=[{'from':0,'to':1},{'from':1,'to':0}])),
 ('instrument_check',dict(graph(3,[]),instrument=1,exposure=1,outcome=2,conditioned=[])),
 ('bayes',dict(graph(2,[(0,1)]),tables=[[0],[0,2]],scale=2,evidence=ass((0,1)),query=ass((1,1)),intervention=[])),
 ('bayes',dict(graph(2,[(0,1)]),tables=[[1],[0,3]],scale=2,evidence=[],query=ass((1,1)),intervention=[])),
 ('counterfactual',dict(graph(2,[(0,1)]),mechanisms=[[0,0],[0,1,1,0]],noise_weights=[1,1],scale=2,evidence=ass((0,1)),query=ass((1,0)),intervention=ass((0,1)))),
 ('counterfactual',dict(graph(2,[(0,1)]),mechanisms=[[0,1],[0,1,1,True]],noise_weights=[1,1],scale=2,evidence=[],query=ass((1,0)),intervention=[])),
 ('empirical',dict(cells=[dict(stratum=0,x=0,y=0,count=0)])),
 ('empirical',dict(cells=[dict(stratum=0,x=i,y=i,count=1) for i in range(257)])),
]
def fixture():
    d=json.loads((root/'input.json').read_bytes());e=json.loads((root/'expected.json').read_bytes())
    for key,_,ports in OPS:exact(ORACLE[key]({k:d[k] for k in ports}),e[key])
    exact(e['frontdoor']['criterion_met'],True);exact(e['backdoor']['sets'],[]);exact(e['instrument_check']['criterion_met'],True)
    exact(e['bayes'],dict(evidence_probability='1/2',conditional_probability='3/4'))
    exact(e['counterfactual'],dict(evidence_probability='1/4',conditional_probability='1'))
def run():
    fixture();positive=list(cases())
    for key,d in positive:ORACLE[key](d)
    if sys.argv[1:]==['--oracle-only']:
        print(f'PASS independent graph/probability fixture and {len(positive)} case oracles; native not executed');return
    binary=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(binary.read_bytes()).hexdigest()==sys.argv[2]
    def cli(cmd,f,i,ok):
        p=subprocess.run([str(binary),cmd,str(f),'--input',str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
        if ok:assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr);return p.stdout
        assert p.returncode!=0 and not p.stdout,(p.returncode,p.stdout)
    a,b=[cli(cmd,root/f,root/'input.json',True) for cmd,f in [('run','formula.json'),('run-text','formula.loom')]]
    assert a==b;exact(json.loads(a),json.loads((root/'expected.json').read_bytes()))
    defs={k:(op,ps) for k,op,ps in OPS}
    with tempfile.TemporaryDirectory(prefix='atomloom-causal62-') as t:
        p=Path(t);j=p/'f.json';l=p/'f.loom';i=p/'input.json'
        def check(key,d,ok):
            op,ps=defs[key];j.write_text(json.dumps(dict(schema=1,name='causal_demo',inputs=ps,steps=[dict(id='answer',use=op+'@1.0.0',**{'with':{k:{'ref':'inputs.'+k} for k in ps}})],outputs={'answer':{'ref':'steps.answer'}})))
            l.write_text('loom 1; formula causal_demo; '+' '.join(f'input {k}: {v};' for k,v in ps.items())+' let answer = '+op+'@1.0.0('+','.join(k+'=$inputs.'+k for k in ps)+'); output answer=$steps.answer;')
            i.write_text(json.dumps(d));a,b=[cli(cmd,f,i,ok) for cmd,f in [('run',j),('run-text',l)]]
            if ok:assert a==b;exact(json.loads(a),dict(answer=ORACLE[key](d)))
        for key,d in positive:check(key,d,True)
        for key,d in BAD:check(key,d,False)
    print(f'PASS exact 8-op fixture, {len(positive)} dual-DSL positive and {len(BAD)} whole refusals')
if __name__=='__main__':run()
