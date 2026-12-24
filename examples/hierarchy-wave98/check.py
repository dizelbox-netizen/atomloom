"""Independent finite hierarchy references on explicit synthetic labels."""
from pathlib import Path
from fractions import Fraction as F
from itertools import combinations,product
import hashlib,json,subprocess,sys,tempfile,random
root=Path(__file__).resolve().parent
OPS=[
 ('upgma','math.upgma_average_linkage_dendrogram_int',dict(distances='array'),'h98UPGMA'),
 ('nj','math.neighbor_joining_distance_tree_int',dict(distances='array'),'h98NJ'),
 ('four','math.additive_tree_metric_four_point_audit_int',dict(distances='array'),'h98FourPoint'),
 ('cophenetic','metrics.dendrogram_cophenetic_distortion_int',dict(tree='object',heights='array',distances='array'),'h98Cophenetic'),
 ('rf','metrics.rooted_tree_cluster_distance_int',dict(left='object',right='object'),'h98RF'),
 ('quartet','metrics.unrooted_tree_quartet_agreement_int',dict(left='object',right='object'),'h98Quartet'),
 ('consensus','math.rooted_tree_majority_consensus_clusters_int',dict(trees='array'),'h98Consensus'),
 ('support','math.rooted_tree_optimal_state_support_int',dict(tree='object',leaf_states='array',transition_costs='array'),'h98Support'),
 ('edit','text.ordered_labeled_tree_edit_distance_int',dict(left='object',right='object'),'h98Edit'),
 ('mast','math.rooted_tree_maximum_agreement_leaf_subset_int',dict(left='object',right='object'),'h98MAST'),
 ('reconcile','math.rooted_binary_tree_reconciliation_int',dict(lineage='object',reference='object',leaf_mapping='array'),'h98Reconcile'),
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
def upgma(d):
    # Lance-Williams size-weighted update, not original-distance averaging.
    x=d['distances'];n=len(x);active=set(range(n));size={i:1 for i in active};dist={tuple(sorted((i,j))):F(x[i][j]) for i,j in combinations(active,2)};out=[]
    while len(active)>1:
        value,a,b=min((dist[i,j],i,j) for i,j in combinations(sorted(active),2));u=n+len(out);size[u]=size[a]+size[b]
        for k in active-{a,b}:dist[tuple(sorted((k,u)))]=(dist[tuple(sorted((k,a)))]*size[a]+dist[tuple(sorted((k,b)))]*size[b])/size[u]
        active-= {a,b};active.add(u);out.append(dict(node=u,left=a,right=b,height=str(value/2),size=size[u]))
    return dict(root=next(iter(active)),merges=out)
def nj(d):
    x=d['distances'];n=len(x);active=list(range(n));D={(i,j):F(x[i][j]) for i in active for j in active};out=[];u=n
    def edge(a,b,w):
        assert w>=0
        out.append(dict(u=min(a,b),v=max(a,b),length=str(w)))
    while len(active)>2:
        r={i:sum(D[i,j] for j in active)/ (len(active)-2) for i in active}
        _,a,b=min((D[i,j]-r[i]-r[j],i,j) for i,j in combinations(active,2))
        edge(a,u,(D[a,b]+r[a]-r[b])/2);edge(b,u,(D[a,b]+r[b]-r[a])/2)
        for k in active:
            if k not in (a,b):D[k,u]=D[u,k]=(D[k,a]+D[k,b]-D[a,b])/2
        D[u,u]=0;active=[i for i in active if i not in (a,b)]+[u];u+=1
    edge(*active,D[tuple(active)])
    return dict(node_count=u,edges=sorted(out,key=lambda r:(r['u'],r['v'])))
def four(d):
    x=d['distances'];n=len(x)
    for a,b in combinations(range(n),2):
        for c in range(n):
            if c not in (a,b) and x[a][b]>x[a][c]+x[c][b]:return dict(additive=False,reason='triangle',witness=[a,b,c])
    for a,b,c,z in combinations(range(n),4):
        u=sorted([x[a][b]+x[c][z],x[a][c]+x[b][z],x[a][z]+x[b][c]])
        if u[1]!=u[2]:return dict(additive=False,reason='four_point',witness=[a,b,c,z],sorted_sums=u)
    return dict(additive=True)
def ancestors(t,i):
    out=[i]
    while t['parents'][i]>=0:i=t['parents'][i];out.append(i)
    return out
def leafnodes(t):return {v:i for i,v in enumerate(t['labels']) if v>=0}
def sets(t):
    z=[set() for _ in t['parents']]
    for l,i in leafnodes(t).items():
        for a in ancestors(t,i):z[a].add(l)
    return z
def clusters(t):return {frozenset(x) for x in sets(t)[1:] if len(x)>1}
def mask(x):return sum(1<<i for i in x)
def wires(c):return [sorted(x) for x in sorted(c,key=mask)]
def cophenetic(d):
    t=d['tree'];leaves=leafnodes(t);x=d['distances'];h=d['heights'];n=len(leaves);z=sets(t)
    pred=[[0 if i==j else 2*h[min((k for k,s in enumerate(z) if {i,j}<=s),key=lambda k:len(z[k]))] for j in range(n)] for i in range(n)]
    err=[abs(pred[i][j]-x[i][j]) for i,j in combinations(range(n),2)]
    return dict(cophenetic=pred,squared_error=str(sum(v*v for v in err)),max_absolute_error=max(err,default=0))
def rf(d):
    a,b=clusters(d['left']),clusters(d['right']);return dict(distance=len(a^b),left_only=wires(a-b),right_only=wires(b-a))
def quartet(d):
    n=len(leafnodes(d['left']));out=dict(same_resolved=0,different_resolved=0,both_unresolved=0,one_unresolved=0,quartets=0)
    def split(t,q):
        q=set(q);ss={tuple(sorted(s&q)) for s in sets(t)[1:] if len(s&q)==len(q-s)==2}
        if not ss:return None
        return min(min(x,tuple(sorted(q-set(x)))) for x in ss)
    for q in combinations(range(n),4):
        a,b=split(d['left'],q),split(d['right'],q);out['quartets']+=1
        key='both_unresolved' if a is None and b is None else 'one_unresolved' if a is None or b is None else 'same_resolved' if a==b else 'different_resolved';out[key]+=1
    return out
def consensus(d):
    a=[clusters(t) for t in d['trees']];z={s:sum(s in x for x in a) for s in set().union(*a)}
    return dict(tree_count=len(a),clusters=[dict(leaves=sorted(s),support=z[s]) for s in sorted(z,key=mask) if 2*z[s]>len(a)])
def support(d):
    t=d['tree'];n=len(t['parents']);k=len(d['transition_costs']);leaf=leafnodes(t);fixed={node:d['leaf_states'][i] for i,node in leaf.items()};open_nodes=[i for i in range(n) if i not in fixed]
    best=None;out=[];count=0
    for x in product(range(k),repeat=len(open_nodes)):
        a=[fixed.get(i,0) for i in range(n)]
        for i,v in zip(open_nodes,x):a[i]=v
        cost=sum(d['transition_costs'][a[p]][a[i]] for i,p in enumerate(t['parents']) if p>=0)
        if best is None or cost<best:best=cost;out=[set() for _ in a];count=0
        if cost==best:
            count+=1
            for s,v in zip(out,a):s.add(v)
    return dict(minimum_cost=best,optimal_assignments=str(count),state_support=[sorted(s) for s in out])
def edit(d):
    # Exhaustive order-preserving ancestor-compatible partial node mappings;
    # tree edit distance equals deletes+inserts+substitutions of a mapping.
    a,b=d['left'],d['right']
    def pre(t,i=0):return [i]+[x for j,p in enumerate(t['parents']) if p==i for x in pre(t,j)]
    pa,pb=pre(a),pre(b);n,m=len(pa),len(pb);best=n+m
    aa={i:set(ancestors(a,i)[1:]) for i in pa};bb={i:set(ancestors(b,i)[1:]) for i in pb}
    for k in range(1,min(n,m)+1):
        for u in combinations(pa,k):
            for v in combinations(pb,k):
                if all((u[i] in aa[u[j]])==(v[i] in bb[v[j]]) for i in range(k) for j in range(k)):
                    best=min(best,n+m-2*k+sum(a['labels'][x]!=b['labels'][y] for x,y in zip(u,v)))
    return dict(distance=best)
def mast(d):
    a,b=d['left'],d['right'];n=len(leafnodes(a));ca,cb=sets(a),sets(b)
    def restricted(cs,ss):return {frozenset(c&ss) for c in cs if 1<len(c&ss)<len(ss)}
    for k in reversed(range(1,n+1)):
        for w in combinations(range(n),k):
            s=set(w)
            if restricted(ca,s)==restricted(cb,s):return dict(leaves=list(w),cardinality=k)
    raise AssertionError()
def reconcile(d):
    a,b=d['lineage'],d['reference'];ref=sets(b);mapping=d['leaf_mapping'];nodes=sets(a);mapped=[]
    for s in nodes:
        need={mapping[i] for i in s};mapped.append(min((i for i,x in enumerate(ref) if need<=x),key=lambda i:len(ref[i])))
    dup=[];loss=0
    for i,p in enumerate(a['parents']):
        ch=[j for j,q in enumerate(a['parents']) if q==i]
        if not ch:continue
        isdup=any(mapped[i]==mapped[j] for j in ch)
        if isdup:dup.append(i)
        for j in ch:loss+=ancestors(b,mapped[j]).index(mapped[i])-(not isdup)
    return dict(mapped_reference_nodes=mapped,duplication_nodes=dup,duplications=len(dup),losses=loss)
ORACLE=dict(upgma=upgma,nj=nj,four=four,cophenetic=cophenetic,rf=rf,quartet=quartet,consensus=consensus,support=support,edit=edit,mast=mast,reconcile=reconcile)
def tree(p,l):return dict(parents=p,labels=l)
T0=tree([-1,0,0,1,1,2,2],[-1,-1,-1,0,1,2,3])
T1=tree([-1,0,0,1,1,2,2],[-1,-1,-1,0,2,1,3])
STAR=tree([-1,0,0,0,0],[-1,0,1,2,3])
T2=tree([-1,0,0,2,2,4,4],[-1,0,-1,1,-1,2,3])
S=tree([-1,0,0],[-1,0,1])
def metric(t,weights):
    leaves=leafnodes(t);n=len(leaves)
    a={i:set(ancestors(t,j)[:-1]) for i,j in leaves.items()}
    return [[sum(weights[k] for k in a[i]^a[j]) for j in range(n)] for i in range(n)]
def cases():
    rng=random.Random(98)
    for i in range(9):
        t=[T0,T1,STAR,T2][i%4];u=[T0,T1,STAR,T2][(i+1)%4];x=metric(t,[0]+[rng.randint(1,5) for _ in t['parents'][1:]])
        yield 'upgma',dict(distances=x);yield 'nj',dict(distances=x);yield 'four',dict(distances=x)
        # Explicit integer height, deepest leaves zero, parent monotone.
        h=[0 if j in leafnodes(t).values() else 5-len(ancestors(t,j)) for j in range(len(t['parents']))]
        yield 'cophenetic',dict(tree=t,heights=h,distances=x)
        yield 'rf',dict(left=t,right=u);yield 'quartet',dict(left=t,right=u);yield 'consensus',dict(trees=[t,u,t])
        yield 'support',dict(tree=t,leaf_states=[rng.randrange(3) for _ in range(4)],transition_costs=[[rng.randrange(4) for _ in range(3)] for _ in range(3)])
        a=tree([-1,0,0],[rng.randrange(3) for _ in range(3)]);b=tree([-1,0,1,0],[rng.randrange(3) for _ in range(4)])
        yield 'edit',dict(left=a,right=b)
        yield 'mast',dict(left=t,right=u)
        yield 'reconcile',dict(lineage=T0,reference=T1,leaf_mapping=[rng.randrange(4) for _ in range(4)])
    yield 'four',dict(distances=[[0,1,3],[1,0,1],[3,1,0]])
    yield 'four',dict(distances=[[0,1,2,1],[1,0,1,2],[2,1,0,1],[1,2,1,0]])
    yield 'support',dict(tree=S,leaf_states=[0,1],transition_costs=[[0,0],[0,0]])
    yield 'edit',dict(left=tree([-1],[0]),right=tree([-1,0,0],[0,1,2]))
BAD=[
 ('upgma',dict(distances=[[0,1],[2,0]])),
 ('nj',dict(distances=[[0,1,3],[1,0,1],[3,1,0]])),
 ('four',dict(distances=[[0,0],[0,0]])),
 ('cophenetic',dict(tree=S,heights=[0,1,0],distances=[[0,2],[2,0]])),
 ('rf',dict(left=S,right=STAR)),
 ('quartet',dict(left=tree([-1,0],[-1,0]),right=S)),
 ('consensus',dict(trees=[])),
 ('support',dict(tree=S,leaf_states=[0,2],transition_costs=[[0,1],[1,0]])),
 ('edit',dict(left=tree([-1,1],[0,1]),right=tree([-1],[0]))),
 ('mast',dict(left=S,right=T0)),
 ('reconcile',dict(lineage=STAR,reference=T0,leaf_mapping=[0,1,2,3])),
]
def fixture():
    d=json.loads((root/'input.json').read_bytes());e=json.loads((root/'expected.json').read_bytes())
    for key,_,ports,_ in OPS:exact(ORACLE[key]({k:d[key+'_'+k] for k in ports}),e[key])
    exact(e['rf']['distance'],4);exact(e['quartet']['different_resolved'],1);exact(e['mast']['cardinality'],2)
def run():
    fixture();positive=list(cases())
    for key,d in positive:ORACLE[key](d)
    if sys.argv[1:]==['--oracle-only']:print(f'PASS independent hierarchy fixture and {len(positive)} reference cases; native not executed');return
    binary=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(binary.read_bytes()).hexdigest()==sys.argv[2]
    def cli(cmd,f,i,ok):
        p=subprocess.run([str(binary),cmd,str(f),'--input',str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
        if ok:assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr);return p.stdout
        assert p.returncode!=0 and not p.stdout,(p.returncode,p.stdout)
    a,b=[cli(c,root/f,root/'input.json',True) for c,f in [('run','formula.json'),('run-text','formula.loom')]];assert a==b;exact(json.loads(a),json.loads((root/'expected.json').read_bytes()))
    defs={k:(op,ps) for k,op,ps,_ in OPS}
    with tempfile.TemporaryDirectory(prefix='atomloom-hierarchy98-') as t:
        p=Path(t);j=p/'f.json';l=p/'f.loom';i=p/'input.json'
        def check(key,d,ok):
            op,ps=defs[key];j.write_text(json.dumps(dict(schema=1,name='hierarchy_demo',inputs=ps,steps=[dict(id='answer',use=op+'@1.0.0',**{'with':{k:{'ref':'inputs.'+k} for k in ps}})],outputs={'answer':{'ref':'steps.answer'}})))
            l.write_text('loom 1; formula hierarchy_demo; '+' '.join(f'input {k}: {v};' for k,v in ps.items())+' let answer = '+op+'@1.0.0('+','.join(k+'=$inputs.'+k for k in ps)+'); output answer=$steps.answer;')
            i.write_text(json.dumps(d));a,b=[cli(c,f,i,ok) for c,f in [('run',j),('run-text',l)]]
            if ok:assert a==b;exact(json.loads(a),dict(answer=ORACLE[key](d)))
        for key,d in positive:check(key,d,True)
        for key,d in BAD:check(key,d,False)
    print(f'PASS exact 11-op fixture, {len(positive)} dual-DSL positive and {len(BAD)} whole refusals')
if __name__=='__main__':run()
