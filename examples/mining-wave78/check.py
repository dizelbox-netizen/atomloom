"""Independent finite mining oracles: sets, exhaustive embeddings and geometry."""
from pathlib import Path
from fractions import Fraction as F
import hashlib,itertools,json,random,subprocess,sys,tempfile
root=Path(__file__).resolve().parent
OPS=[
 ('concept','mining.formal_concept_lattice_int',dict(attribute_count='int64',objects='array')),
 ('basis','mining.canonical_pseudo_intent_basis_int',dict(attribute_count='int64',objects='array')),
 ('sequential','mining.frequent_gapped_subsequences_int',dict(alphabet_size='int64',sequences='array',minimum_support='int64',maximum_length='int64',maximum_gap='int64')),
 ('absent','mining.minimal_absent_token_words_int',dict(alphabet_size='int64',sequences='array',maximum_length='int64')),
 ('motifs','mining.maximal_equal_support_contiguous_motifs_int',dict(alphabet_size='int64',sequences='array',minimum_support='int64',maximum_length='int64')),
 ('subgroup','mining.categorical_subgroup_wracc_int',dict(rows='records',minimum_support='int64',maximum_terms='int64',limit='int64')),
 ('distinguish','mining.minimal_empirical_distinguishing_sets_int',dict(query='array',contrast='array')),
 ('dbscan','mining.dbscan_core_border_components_int',dict(points='array',radius_squared='int64',minimum_points='int64')),
 ('lof','mining.local_outlier_factor_squared_dissimilarity_int',dict(points='array',k='int64')),
 ('graphlet','mining.induced_undirected_four_graphlet_census_int',dict(node_count='int64',edges='records')),
 ('depth','mining.planar_closed_halfspace_depth_int',dict(points='array',queries='array')),
]
def field(key,k):
    if k=='points':return key+'_points'
    if key=='subgroup' and k=='minimum_support':return 'subgroup_minimum_support'
    return k
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys(),(a,b)
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def subsets(n):
    out=[set(p) for k in range(n+1) for p in itertools.combinations(range(n),k)]
    return sorted(out,key=lambda x:(len(x),sum(2**i for i in x)))
def closure(s,rows,n):
    ext=[i for i,r in enumerate(rows) if s<=r]
    return set.intersection(set(range(n)),*(rows[i] for i in ext)),ext
def concept(d):
    n=d['attribute_count'];rows=list(map(set,d['objects']));closed=[s for s in subsets(n) if closure(s,rows,n)[0]==s]
    concepts=[dict(ordinal=i,intent=sorted(s),extent=closure(s,rows,n)[1]) for i,s in enumerate(closed)]
    edges=[dict(smaller_intent=i,larger_intent=j) for i,a in enumerate(closed) for j,b in enumerate(closed) if a<b and not any(a<c<b for c in closed)]
    return dict(concepts=concepts,intent_cover_edges=edges)
def basis(d):
    n=d['attribute_count'];rows=list(map(set,d['objects']));sub=subsets(n);ps=[];out=[]
    for p in sub:
        c,_=closure(p,rows,n)
        if c!=p and all(not q<p or closure(q,rows,n)[0]<=p for q in ps):ps.append(p);out.append(dict(premise=sorted(p),conclusion=sorted(c-p)))
    # Verify implication closure over every seed equals empirical closure.
    for s in sub:
        reached=s.copy()
        while True:
            v=reached|set().union(*(set(r['conclusion']) for r in out if set(r['premise'])<=reached))
            if v==reached:break
            reached=v
        exact(sorted(reached),sorted(closure(s,rows,n)[0]))
    return out
def words(d):
    return (p for k in range(1,d['maximum_length']+1) for p in itertools.product(range(d['alphabet_size']),repeat=k))
def sequential(d):
    out=[];gap=d['maximum_gap']
    # Enumerate embeddings instead of DP.
    for p in words(d):
        ids=[i for i,s in enumerate(d['sequences']) if any(tuple(s[j] for j in ix)==p and all(b-a<=gap+1 for a,b in zip(ix,ix[1:])) for ix in itertools.combinations(range(len(s)),len(p)))]
        if len(ids)>=d['minimum_support']:out.append(dict(pattern=list(p),support=len(ids),sequences=ids))
    return out
def contains(s,p):return any(tuple(s[i:i+len(p)])==p for i in range(len(s)-len(p)+1))
def absent(d):
    out=[];seq=d['sequences']
    for p in words(d):
        occurs=lambda word:any(contains(s,word) for s in seq)
        if not occurs(p) and all(occurs(p[a:b]) for a in range(len(p)) for b in range(a+1,len(p)+1) if b-a<len(p)):out.append(dict(word=list(p)))
    return out
def motifs(d):
    seq=d['sequences'];out=[]
    for p in words(d):
        ids=[i for i,s in enumerate(seq) if contains(s,p)]
        if len(ids)<d['minimum_support']:continue
        # Check full context occurrence extensions directly.
        ext=[]
        for v in range(d['alphabet_size']):ext.extend([(v,)+p,p+(v,)])
        if any([i for i,s in enumerate(seq) if contains(s,q)]==ids for q in ext):continue
        out.append(dict(motif=list(p),support=len(ids),sequences=ids))
    return out
def subgroup(d):
    rows=d['rows'];n=len(rows);P=sum(r['positive'] for r in rows);dim=len(rows[0]['features']);domains=[sorted({r['features'][j] for r in rows}) for j in range(dim)];out=[]
    for size in range(1,d['maximum_terms']+1):
        for fs in itertools.combinations(range(dim),size):
            for vals in itertools.product(*(domains[f] for f in fs)):
                terms=tuple(zip(fs,vals));matched=[r for r in rows if all(r['features'][f]==v for f,v in terms)];s=len(matched);p=sum(r['positive'] for r in matched)
                if s>=d['minimum_support']:
                    # WRAcc = support fraction × (subgroup positive rate−overall).
                    score=F(s,n)*(F(p,s)-F(P,n));out.append((score,terms,s,p))
    out.sort(key=lambda x:(-x[0],len(x[1]),x[1]))
    return [dict(terms=[dict(feature=f,value=v) for f,v in terms],support=s,positive_count=p,wracc=str(score)) for score,terms,s,p in out[:d['limit']]]
def distinguish(d):
    q,z=d['query'],d['contrast'];valid=[s for s in subsets(len(q)) if all(any(r[i]!=q[i] for i in s) for r in z)]
    return [dict(features=sorted(s)) for s in valid if not any(v<s for v in valid)]
def dist(a,b):return sum((x-y)**2 for x,y in zip(a,b))
def dbscan(d):
    p=d['points'];r=d['radius_squared'];n=len(p);near=[{j for j,v in enumerate(p) if dist(x,v)<=r} for x in p];core={i for i,s in enumerate(near) if len(s)>=d['minimum_points']};comp=[]
    remaining=core.copy()
    # Set expansion to fixed point, independent of queue traversal.
    while remaining:
        z={min(remaining)}
        while True:
            nxt=z|set().union(*(near[i]&core for i in z))
            if nxt==z:break
            z=nxt
        comp.append(z);remaining-=z
    out=[]
    for i,s in enumerate(near):
        ids=[min(c) for c in comp if s&c];kind='core' if i in core else 'noise' if not ids else 'border' if len(ids)==1 else 'ambiguous_border'
        out.append(dict(ordinal=i,neighbor_count_including_self=len(s),kind=kind,components=ids))
    return dict(core_components=[dict(component=min(c),core_ordinals=sorted(c)) for c in comp],points=out)
def lof(d):
    p=d['points'];k=d['k'];n=len(p);ds=[[dist(x,y) for y in p] for x in p];kd=[sorted(v for j,v in enumerate(r) if j!=i)[k-1] for i,r in enumerate(ds)]
    near=[[j for j,v in enumerate(r) if j!=i and v<=kd[i]] for i,r in enumerate(ds)]
    reach=[F(sum(max(kd[j],ds[i][j]) for j in r),len(r)) for i,r in enumerate(near)]
    return [dict(ordinal=i,k_distance_squared=str(kd[i]),neighbors=r,local_reachability_density=str(1/reach[i]),lof_squared_dissimilarity=str(sum(reach[i]/reach[j] for j in r)/len(r))) for i,r in enumerate(near)]
def graphlet(d):
    n=d['node_count'];edges={frozenset((r['from'],r['to'])) for r in d['edges']};counts={}
    for sub in itertools.combinations(range(n),4):
        codes=[sum(2**i for i,(a,b) in enumerate(itertools.combinations(p,2)) if frozenset((a,b)) in edges) for p in itertools.permutations(sub)]
        k=min(codes);counts[k]=counts.get(k,0)+1
    return [dict(canonical_code=k,induced_count=v) for k,v in sorted(counts.items())]
def depth(d):
    p=d['points'];out=[]
    for i,q in enumerate(d['queries']):
        r=[(x-q[0],y-q[1]) for x,y in p];z=[v for v in r if v!=(0,0)]
        # Maximum half-open semicircle, endpoint ray included / opposite
        # excluded. A tiny rotation maps it to an open halfplane.
        max_open=max([sum(a*y-b*x>0 or a*y-b*x==0 and a*x+b*y>0 for x,y in z) for a,b in z]+[0]);best=len(p)-max_open
        out.append(dict(ordinal=i,depth_count=best,coincident_count=len(p)-len(z),depth_fraction=str(F(best,len(p)))))
    return out
ORACLE=dict(concept=concept,basis=basis,sequential=sequential,absent=absent,motifs=motifs,subgroup=subgroup,distinguish=distinguish,dbscan=dbscan,lof=lof,graphlet=graphlet,depth=depth)
def edge(i,j):return {'from':i,'to':j}
def row(x,y):return dict(features=x,positive=y)
def cases():
    rng=random.Random(78037);lo=-(1<<63);hi=(1<<63)-1
    for k in range(8):
        n=3+k%2;obj=[[i for i in range(n) if rng.randrange(2)] for _ in range(4)]
        for key in ('concept','basis'):yield key,dict(attribute_count=n,objects=obj)
        seq=[[rng.randrange(3) for _ in range(4+k%3)] for _ in range(3)]
        yield 'sequential',dict(alphabet_size=3,sequences=seq,minimum_support=2,maximum_length=3,maximum_gap=k%3)
        yield 'absent',dict(alphabet_size=3,sequences=seq,maximum_length=3)
        yield 'motifs',dict(alphabet_size=3,sequences=seq,minimum_support=2,maximum_length=3)
        yield 'subgroup',dict(rows=[row([rng.randrange(3),rng.randrange(2),rng.randrange(2)],bool(rng.randrange(2))) for _ in range(8)],minimum_support=2,maximum_terms=2,limit=10)
        yield 'distinguish',dict(query=[0,0,0,0],contrast=[[rng.randrange(2) for _ in range(4)] for _ in range(4)])
        points=[list(v) for v in rng.sample(list(itertools.product(range(5),repeat=2)),6)]
        yield 'dbscan',dict(points=points,radius_squared=k%4,minimum_points=2+k%2)
        yield 'lof',dict(points=points,k=1+k%3)
        yield 'graphlet',dict(node_count=5,edges=[edge(i,j) for i,j in itertools.combinations(range(5),2) if rng.randrange(2)])
        yield 'depth',dict(points=points,queries=[[0,0],[2,2],[4,4]])
    yield 'concept',dict(attribute_count=2,objects=[])
    yield 'basis',dict(attribute_count=2,objects=[])
    yield 'sequential',dict(alphabet_size=2,sequences=[[0,1,0],[0,0]],minimum_support=2,maximum_length=2,maximum_gap=1)
    yield 'absent',dict(alphabet_size=2,sequences=[[]],maximum_length=2)
    yield 'motifs',dict(alphabet_size=2,sequences=[[0,1,0],[0,1,0]],minimum_support=2,maximum_length=2)
    yield 'distinguish',dict(query=[1,1],contrast=[])
    yield 'dbscan',dict(points=[[0],[0],[1]],radius_squared=0,minimum_points=2)
    yield 'dbscan',dict(points=[[-2,0],[-2,1],[-2,-1],[-3,0],[2,0],[2,1],[2,-1],[3,0],[0,0]],radius_squared=4,minimum_points=4)
    yield 'lof',dict(points=[[lo],[0],[hi]],k=1)
    yield 'graphlet',dict(node_count=4,edges=[edge(i,j) for i,j in itertools.combinations(range(4),2)])
    yield 'depth',dict(points=[[lo,0],[hi,0],[0,0],[0,0]],queries=[[0,0],[hi,hi]])
BAD=[
 ('concept',dict(attribute_count=2,objects=[[0,0]])),
 ('basis',dict(attribute_count=2,objects=[[2]])),
 ('sequential',dict(alphabet_size=2,sequences=[[2]],minimum_support=1,maximum_length=1,maximum_gap=0)),
 ('absent',dict(alphabet_size=2,sequences=[],maximum_length=1)),
 ('motifs',dict(alphabet_size=2,sequences=[[0],[0]],minimum_support=1,maximum_length=1)),
 ('subgroup',dict(rows=[dict(features=[1],positive=1)],minimum_support=1,maximum_terms=1,limit=1)),
 ('distinguish',dict(query=[1,2],contrast=[[1]])),
 ('dbscan',dict(points=[[0],[1]],radius_squared=-1,minimum_points=1)),
 ('lof',dict(points=[[0],[0]],k=1)),
 ('graphlet',dict(node_count=4,edges=[edge(0,1),edge(0,1)])),
 ('depth',dict(points=[[0]],queries=[[0,0]])),
]
def fixture():
    d=json.loads((root/'input.json').read_bytes());e=json.loads((root/'expected.json').read_bytes())
    for key,_,ports in OPS:exact(ORACLE[key]({k:d[field(key,k)] for k in ports}),e[key])
    exact(e['basis'],[dict(premise=[1],conclusion=[0])])
    exact(e['depth'][0]['depth_count'],2)
    exact(e['graphlet'],[dict(canonical_code=13,induced_count=1)])
def run():
    fixture();positive=list(cases())
    for key,d in positive:ORACLE[key](d)
    if sys.argv[1:]==['--oracle-only']:print(f'PASS independent data-mining fixture and {len(positive)} case oracles; native not executed');return
    binary=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(binary.read_bytes()).hexdigest()==sys.argv[2]
    def cli(cmd,f,i,ok):
        p=subprocess.run([str(binary),cmd,str(f),'--input',str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
        if ok:assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr);return p.stdout
        assert p.returncode!=0 and not p.stdout,(p.returncode,p.stdout)
    a,b=[cli(cmd,root/f,root/'input.json',True) for cmd,f in [('run','formula.json'),('run-text','formula.loom')]];assert a==b;exact(json.loads(a),json.loads((root/'expected.json').read_bytes()))
    defs={k:(op,ps) for k,op,ps in OPS}
    with tempfile.TemporaryDirectory(prefix='atomloom-mining78-') as t:
        p=Path(t);j=p/'f.json';l=p/'f.loom';i=p/'input.json'
        def check(key,d,ok):
            op,ps=defs[key];j.write_text(json.dumps(dict(schema=1,name='mining_demo',inputs=ps,steps=[dict(id='answer',use=op+'@1.0.0',**{'with':{k:{'ref':'inputs.'+k} for k in ps}})],outputs={'answer':{'ref':'steps.answer'}})))
            l.write_text('loom 1; formula mining_demo; '+' '.join(f'input {k}: {v};' for k,v in ps.items())+' let answer = '+op+'@1.0.0('+','.join(k+'=$inputs.'+k for k in ps)+'); output answer=$steps.answer;')
            i.write_text(json.dumps(d));a,b=[cli(cmd,f,i,ok) for cmd,f in [('run',j),('run-text',l)]]
            if ok:assert a==b;exact(json.loads(a),dict(answer=ORACLE[key](d)))
        for key,d in positive:check(key,d,True)
        for key,d in BAD:check(key,d,False)
    print(f'PASS exact 11-op fixture, {len(positive)} dual-DSL positive and {len(BAD)} whole refusals')
if __name__=='__main__':run()
