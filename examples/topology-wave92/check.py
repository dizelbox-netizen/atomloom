"""Independent exact finite topology references (small explicit complexes)."""
from pathlib import Path
from fractions import Fraction as F
import hashlib,itertools,json,random,subprocess,sys,tempfile,math
root=Path(__file__).resolve().parent
OPS=[
 ('betti','math.simplicial_betti_mod2_int',dict(simplices='array')),
 ('basis','math.simplicial_homology_cycle_basis_mod2_int',dict(simplices='array',dimension='int64')),
 ('persistence','math.simplicial_persistence_intervals_mod2_int',dict(filtration='records')),
 ('relative','math.simplicial_relative_betti_mod2_int',dict(simplices='array',subcomplex='array')),
 ('inclusion','math.simplicial_inclusion_homology_rank_mod2_int',dict(simplices='array',subcomplex='array',dimension='int64')),
 ('rips','math.vietoris_rips_metric_filtration_int',dict(distances='array',threshold='int64',max_dimension='int64')),
 ('nerve','math.finite_cover_nerve_simplices_int',dict(sets='array',max_dimension='int64')),
 ('collapse','math.simplicial_elementary_collapse_trace_int',dict(simplices='array')),
 ('hodge','math.simplicial_hodge_harmonic_basis_int',dict(simplices='array',dimension='int64')),
 ('bottleneck','metrics.persistence_diagram_bottleneck_int',dict(left='records',right='records')),
 ('landscape','metrics.persistence_landscape_rank_integrals_int',dict(diagram='records',ranks='int64')),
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
def key(s):return len(s),sum(1<<i for i in s)
def simp(d):return sorted(map(tuple,d),key=key)
def faces(s):return [tuple(v for j,v in enumerate(s) if i!=j) for i in range(len(s))] if len(s)>1 else []
def add(a,b):return frozenset(a)^frozenset(b)
def boundary(chain,exclude=()):
    out=frozenset()
    for s in chain:out^=frozenset(f for f in faces(s) if f not in exclude)
    return out
def span(vectors):
    out={frozenset()}
    for v in vectors:out|={a^v for a in out}
    return out
def rank(vectors):return (len(span(vectors))).bit_length()-1
def counts(C,L=()):
    r=[rank([boundary([s],L) for s in C if len(s)==k+1 and s not in L]) for k in range(4)]
    n=[sum(len(s)==k+1 and s not in L for s in C) for k in range(4)];b=[n[k]-r[k]-(r[k+1] if k<3 else 0) for k in range(4)]
    return n,r,b
def betti(d):
    n,r,b=counts(simp(d['simplices']));return dict(simplex_counts=n,boundary_ranks=r,betti=b)
def relative(d):
    n,r,b=counts(simp(d['simplices']),simp(d['subcomplex']));return dict(relative_simplex_counts=n,relative_boundary_ranks=r,relative_betti=b)
def cycles(C,k):
    S=[s for s in C if len(s)==k+1];out=[]
    for n in range(1,len(S)+1):
        for ss in itertools.combinations(S,n):
            if not boundary(ss):out.append(frozenset(ss))
    return out
def quotient_rank(C,L,k):
    B=[boundary([s]) for s in C if len(s)==k+2];return rank(B+cycles(L,k))-rank(B)
def inclusion(d):return dict(dimension=d['dimension'],image_rank=quotient_rank(simp(d['simplices']),simp(d['subcomplex']),d['dimension']))
def basis(d):
    C=simp(d['simplices']);k=d['dimension'];S=[s for s in C if len(s)==k+1];ind=[];candidates=[]
    # Exhaust subsets of earlier independent columns to find unique dependence
    # rather than binary pivot reduction.
    for s in S:
        b=boundary([s]);match=next((v for j in range(len(ind)+1) for v in itertools.combinations(ind,j) if boundary(v)==b),None)
        if match is None:ind.append(s)
        else:candidates.append(frozenset(match+(s,)))
    B=[boundary([s]) for s in C if len(s)==k+2];out=[]
    for z in candidates:
        if z not in span(B):B.append(z);out.append([list(s) for s in sorted(z,key=key)])
    assert len(out)==counts(C)[2][k]
    return dict(dimension=k,betti=len(out),cycles=out)
def persistence(d):
    rows=sorted(d['filtration'],key=lambda r:(r['time'],*key(r['simplex'])));S=[tuple(r['simplex']) for r in rows];N=len(S);out=[]
    # Independent rank invariant of every prefix-pair inclusion. Recover
    # exact birth/death simplex indices by discrete mixed differences.
    cache={}
    def r(i,j,k):
        if i<0:return 0
        v=(i,j,k)
        if v not in cache:cache[v]=quotient_rank(S[:j+1],S[:i+1],k)
        return cache[v]
    for b,s in enumerate(S):
        k=len(s)-1
        if r(b,b,k)==r(b-1,b,k):continue
        death=None
        for j in range(b+1,N):
            if r(b,j-1,k)-r(b-1,j-1,k)-r(b,j,k)+r(b-1,j,k):
                death=j;break
        out.append(dict(dimension=k,birth=rows[b]['time'],death=None if death is None else rows[death]['time'],birth_simplex=list(s),death_simplex=None if death is None else list(S[death])))
    return dict(intervals=out)
def rips(d):
    M=d['distances'];rows=[]
    for k in range(1,d['max_dimension']+2):
        for s in itertools.combinations(range(len(M)),k):
            t=max((M[i][j] for i,j in itertools.combinations(s,2)),default=0)
            if t<=d['threshold']:rows.append(dict(simplex=list(s),time=t))
    return dict(filtration=sorted(rows,key=lambda r:(r['time'],*key(r['simplex']))))
def nerve(d):
    S=list(map(set,d['sets']));out=[]
    for k in range(1,d['max_dimension']+2):
        for ids in itertools.combinations(range(len(S)),k):
            if set.intersection(*(S[i] for i in ids)):out.append(list(ids))
    return dict(simplices=sorted(out,key=key))
def collapse(d):
    C=simp(d['simplices']);out=[]
    while True:
        maximal=[s for s in C if not any(set(s)<set(t) for t in C)]
        chosen=None
        for s in C:
            supers=[t for t in maximal if set(s)<set(t)]
            if len(supers)==1 and len(supers[0])==len(s)+1:chosen=s,supers[0];break
        if chosen is None:break
        s,t=chosen;C.remove(s);C.remove(t);out.append(dict(free_face=list(s),coface=list(t)))
    assert counts(C)[2]==counts(simp(d['simplices']))[2]
    return dict(collapses=out,residual=list(map(list,C)))
def det(a):
    n=len(a);return sum(((-1)**sum(p[i]>p[j] for i in range(n) for j in range(i+1,n))*math.prod(a[i][p[i]] for i in range(n)) for p in itertools.permutations(range(n))),F(0))
def minor(a,r,c):return [[a[i][j] for j in c] for i in r]
def solve(a,b):
    n=len(a);den=det(a);assert den
    return [det([[b[i] if j==k else a[i][j] for j in range(n)] for i in range(n)])/den for k in range(n)]
def hodge(d):
    C=simp(d['simplices']);k=d['dimension'];S=[s for s in C if len(s)==k+1];L=[s for s in C if len(s)==k];H=[s for s in C if len(s)==k+2];n=len(S)
    def sign(a,b):return F((-1)**faces(a).index(b)) if b in faces(a) else F(0)
    M=[[sign(s,l) for s in S] for l in L]+[[sign(h,s) for s in S] for h in H];piv=[];basis=[];selected=()
    for j in range(n):
        trial=piv+[j];match=next((r for r in itertools.combinations(range(len(M)),len(trial)) if det(minor(M,r,trial))),None)
        if match is not None:piv=trial;selected=match
    for j in range(n):
        if j in piv:continue
        v=[F(0)]*n;v[j]=1
        if piv:
            coeff=solve(minor(M,selected,piv),[-M[i][j] for i in selected])
            for i,z in zip(piv,coeff):v[i]=z
        assert all(sum(a*b for a,b in zip(row,v))==0 for row in M)
        basis.append(list(map(str,v)))
    return dict(dimension=k,simplices=list(map(list,S)),basis=basis)
def bottleneck(d):
    a=d['left'];b=d['right'];options=[]
    def walk(i,used,pairs,cost):
        if i==len(a):
            unmatched=[j for j in range(len(b)) if j not in used]
            val=max([cost]+[F(b[j]['death']-b[j]['birth'],2) for j in unmatched]);choices=tuple(len(b) if j is None else j for j in pairs);options.append((val,choices,pairs,unmatched));return
        for j in range(len(b)):
            if j in used:continue
            z=max(abs(a[i]['birth']-b[j]['birth']),abs(a[i]['death']-b[j]['death']))
            walk(i+1,used|{j},pairs+[j],max(cost,z))
        walk(i+1,used,pairs+[None],max(cost,F(a[i]['death']-a[i]['birth'],2)))
    walk(0,set(),[],F(0))
    cost,_,pairs,u=min(options);return dict(distance=str(cost),left_matches=[dict(left=i,right=j) for i,j in enumerate(pairs)],unmatched_right=u)
def landscape(d):
    bars=[(F(r['birth']),F(r['death'])) for r in d['diagram']];k=d['ranks']
    # Layer-cake: integral of order-statistic tent equals integral of
    # horizontal length covered by >= rank lifted intervals.
    ys=sorted({F(0)}|{(d-b)/2 for b,d in bars}|{(v-u)/2 for u,_ in bars for _,v in bars if v>=u})
    def lengths(y):
        segments=[(b+y,d-y) for b,d in bars if b+y<=d-y];xs=sorted({x for pair in segments for x in pair});z=[F(0)]*k
        for l,r in zip(xs,xs[1:]):
            mid=(l+r)/2;count=sum(a<=mid<=b for a,b in segments)
            for j in range(min(count,k)):z[j]+=r-l
        return z
    result=[F(0)]*k
    for lo,hi in zip(ys,ys[1:]):
        a,b=lengths(lo),lengths(hi)
        for j in range(k):result[j]+=(hi-lo)*(a[j]+b[j])/2
    return dict(rank_integrals=list(map(str,result)),total=str(sum(result)))
ORACLE=dict(betti=betti,basis=basis,persistence=persistence,relative=relative,inclusion=inclusion,rips=rips,nerve=nerve,collapse=collapse,hodge=hodge,bottleneck=bottleneck,landscape=landscape)
def complex_from(facets):
    return [list(s) for s in sorted({s for f in facets for k in range(1,len(f)+1) for s in itertools.combinations(f,k)},key=key)]
def bar(a,b):return dict(birth=a,death=b)
def cases():
    rng=random.Random(92001)
    for i in range(8):
        facets=[(0,1),(1,2),(0,2)]+([(0,1,2)] if i%2 else [])
        if i%3==0:facets.append((2,3))
        C=complex_from(facets);L=complex_from([(0,1),(1,2),(0,2)]) if i%2 else complex_from([(0,1)])
        yield 'betti',dict(simplices=C);yield 'basis',dict(simplices=C,dimension=i%3)
        times=[dict(simplex=s,time=len(s)-1+i%2) for s in C]
        yield 'persistence',dict(filtration=times);yield 'relative',dict(simplices=C,subcomplex=L);yield 'inclusion',dict(simplices=C,subcomplex=L,dimension=i%2)
        pos=[0,1,3,6];yield 'rips',dict(distances=[[abs(a-b) for b in pos] for a in pos],threshold=i,max_dimension=2)
        yield 'nerve',dict(sets=[[1,2],[2,3],sorted(set([i%4,3]))],max_dimension=2)
        yield 'collapse',dict(simplices=C);yield 'hodge',dict(simplices=C,dimension=i%2)
        a=[bar(x,x+rng.randrange(0,5)) for x in range(3)];b=[bar(x,x+rng.randrange(1,6)) for x in range(2)]
        yield 'bottleneck',dict(left=a,right=b);yield 'landscape',dict(diagram=a,ranks=1+i%3)
    yield 'betti',dict(simplices=[])
    yield 'basis',dict(simplices=complex_from([(0,1),(1,2),(0,2)]),dimension=1)
    yield 'persistence',dict(filtration=[dict(simplex=s,time=0) for s in complex_from([(0,1,2)])])
    yield 'relative',dict(simplices=[[0],[1],[0,1]],subcomplex=[[0],[1]])
    yield 'inclusion',dict(simplices=complex_from([(0,1,2)]),subcomplex=complex_from([(0,1),(1,2),(0,2)]),dimension=1)
    yield 'rips',dict(distances=[[0,1],[1,0]],threshold=0,max_dimension=3)
    yield 'nerve',dict(sets=[[1],[2],[3]],max_dimension=3)
    yield 'collapse',dict(simplices=[])
    yield 'hodge',dict(simplices=[[0],[1]],dimension=0)
    yield 'bottleneck',dict(left=[bar(-(1<<63),(1<<63)-1)],right=[])
    yield 'bottleneck',dict(left=[bar(0,20),bar(1,2)],right=[bar(1,3),bar(1,2)])
    yield 'landscape',dict(diagram=[bar(0,2),bar(1,3)],ranks=2)
BAD=[
 ('betti',dict(simplices=[[0,1]])),
 ('basis',dict(simplices=[[0]],dimension=4)),
 ('persistence',dict(filtration=[dict(simplex=[0],time=1),dict(simplex=[1],time=0),dict(simplex=[0,1],time=0)])),
 ('relative',dict(simplices=[[0]],subcomplex=[[1]])),
 ('inclusion',dict(simplices=[[0]],subcomplex=[[1]],dimension=0)),
 ('rips',dict(distances=[[0,1,4],[1,0,1],[4,1,0]],threshold=4,max_dimension=2)),
 ('nerve',dict(sets=[[1,1]],max_dimension=2)),
 ('collapse',dict(simplices=[[0],[0]])),
 ('hodge',dict(simplices=[[0]],dimension=-1)),
 ('bottleneck',dict(left=[bar(1,0)],right=[])),
 ('landscape',dict(diagram=[bar(0,2)],ranks=2)),
]
def field(key,k):return key+'_'+k
def fixture():
    d=json.loads((root/'input.json').read_bytes());e=json.loads((root/'expected.json').read_bytes())
    for key,_,ports in OPS:exact(ORACLE[key]({k:d[field(key,k)] for k in ports}),e[key])
    exact(e['betti']['betti'],[1,1,0,0])
    exact(e['relative']['relative_betti'],[0,0,1,0])
    exact(e['inclusion']['image_rank'],0)
    exact(e['landscape']['rank_integrals'],['7/4','1/4'])
def run():
    fixture();positive=list(cases())
    for key,d in positive:ORACLE[key](d)
    if sys.argv[1:]==['--oracle-only']:print(f'PASS independent finite topology fixture and {len(positive)} case oracles; native not executed');return
    binary=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(binary.read_bytes()).hexdigest()==sys.argv[2]
    def cli(cmd,f,i,ok):
        p=subprocess.run([str(binary),cmd,str(f),'--input',str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
        if ok:assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr);return p.stdout
        assert p.returncode!=0 and not p.stdout,(p.returncode,p.stdout)
    a,b=[cli(cmd,root/f,root/'input.json',True) for cmd,f in [('run','formula.json'),('run-text','formula.loom')]];assert a==b;exact(json.loads(a),json.loads((root/'expected.json').read_bytes()))
    defs={k:(op,ps) for k,op,ps in OPS}
    with tempfile.TemporaryDirectory(prefix='atomloom-topology92-') as t:
        p=Path(t);j=p/'f.json';l=p/'f.loom';i=p/'input.json'
        def check(key,d,ok):
            op,ps=defs[key];j.write_text(json.dumps(dict(schema=1,name='topology_demo',inputs=ps,steps=[dict(id='answer',use=op+'@1.0.0',**{'with':{k:{'ref':'inputs.'+k} for k in ps}})],outputs={'answer':{'ref':'steps.answer'}})))
            l.write_text('loom 1; formula topology_demo; '+' '.join(f'input {k}: {v};' for k,v in ps.items())+' let answer = '+op+'@1.0.0('+','.join(k+'=$inputs.'+k for k in ps)+'); output answer=$steps.answer;')
            i.write_text(json.dumps(d));a,b=[cli(cmd,f,i,ok) for cmd,f in [('run',j),('run-text',l)]]
            if ok:assert a==b;exact(json.loads(a),dict(answer=ORACLE[key](d)))
        for key,d in positive:check(key,d,True)
        for key,d in BAD:check(key,d,False)
    print(f'PASS exact 11-op fixture, {len(positive)} dual-DSL positive and {len(BAD)} whole refusals')
if __name__=='__main__':run()
