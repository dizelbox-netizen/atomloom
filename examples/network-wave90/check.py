"""Independent exact finite network-science reference algorithms."""
from pathlib import Path
from fractions import Fraction as F
import hashlib,itertools,json,random,subprocess,sys,tempfile,math
root=Path(__file__).resolve().parent
common=dict(node_count='int64',edges='records')
OPS=[
 ('between','graph.undirected_shortest_path_betweenness_int',common),
 ('harmonic','graph.undirected_harmonic_distance_profile_int',common),
 ('katz','graph.undirected_katz_centrality_exact_int',dict(common,alpha_numerator='int64',alpha_denominator='int64')),
 ('pagerank','graph.directed_pagerank_exact_int',dict(common,damping_numerator='int64',damping_denominator='int64')),
 ('modularity','graph.undirected_partition_modularity_int',dict(common,labels='array')),
 ('greedy','graph.undirected_greedy_modularity_merge_int',common),
 ('cut','graph.undirected_minimum_normalized_cut_int',common),
 ('truss','graph.undirected_edge_truss_numbers_int',common),
 ('triad','graph.directed_induced_triad_census_int',common),
 ('burt','graph.undirected_burt_constraint_int',common),
 ('assort','graph.undirected_degree_assortativity_int',common),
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
def edge(u,v):return {'from':u,'to':v}
def graph(d,directed=False):
    n=d['node_count'];e=sorted((r['from'],r['to']) if directed else tuple(sorted((r['from'],r['to']))) for r in d['edges']);adj=[set() for _ in range(n)]
    for u,v in e:
        adj[u].add(v)
        if not directed:adj[v].add(u)
    return n,e,adj
def wire(a):return list(map(str,a))
def floyd(g):
    n,e,a=g;d=[[0 if i==j else 1 if j in a[i] else n+1 for j in range(n)] for i in range(n)]
    for k in range(n):
        for i in range(n):
            for j in range(n):d[i][j]=min(d[i][j],d[i][k]+d[k][j])
    return d
def between(d):
    n,e,a=graph(d);dist=floyd((n,e,a));v=[F(0)]*n;edges={t:F(0) for t in e}
    # Enumerate every shortest sequence for each unordered pair directly, not Brandes dependencies.
    for i,j in itertools.combinations(range(n),2):
        if dist[i][j]>n:continue
        def paths(p):
            if p[-1]==j:yield p;return
            for k in sorted(a[p[-1]]):
                if dist[k][j]==dist[p[-1]][j]-1:yield from paths(p+[k])
        z=list(paths([i]));mass=F(1,len(z))
        for p in z:
            for k in p[1:-1]:v[k]+=mass
            for u,w in zip(p,p[1:]):edges[tuple(sorted((u,w)))]+=mass
    return dict(vertex_betweenness=wire(v),edge_betweenness=[dict(edge(u,w),betweenness=str(edges[u,w])) for u,w in e])
def harmonic(d):
    g=graph(d);n=g[0];dist=floyd(g);out=[]
    for i,row in enumerate(dist):
        a=[v for v in row if 0<v<=n];out.append(dict(node=i,harmonic_centrality=str(sum(F(1,v) for v in a)),reachable_other_count=len(a),component_eccentricity=max(a,default=0)))
    return dict(nodes=out)
def det(a):
    n=len(a);return sum(((-1)**sum(p[i]>p[j] for i in range(n) for j in range(i+1,n))*math.prod(a[i][p[i]] for i in range(n)) for p in itertools.permutations(range(n))),F(0))
def solve(a,b):
    n=len(a);den=det(a);assert den
    return [det([[b[i] if j==k else a[i][j] for j in range(n)] for i in range(n)])/den for k in range(n)]
def katz(d):
    n,e,a=graph(d);alpha=F(d['alpha_numerator'],d['alpha_denominator']);M=[[F(i==j)-alpha*(j in a[i]) for j in range(n)] for i in range(n)];z=solve(M,[1]*n)
    assert all(z[i]==1+alpha*sum(z[j] for j in a[i]) for i in range(n))
    return dict(centrality=wire(z))
def pagerank(d):
    n,e,a=graph(d,True);alpha=F(d['damping_numerator'],d['damping_denominator']);P=[[F(i in a[j],len(a[j])) if a[j] else F(1,n) for j in range(n)] for i in range(n)]
    # Solve stationarity of fully teleported matrix, replacing last equation with total mass 1.
    M=[[F(i==j)-alpha*P[i][j]-(1-alpha)/n for j in range(n)] for i in range(n)];M[-1]=[F(1)]*n;z=solve(M,[0]*(n-1)+[1]);assert sum(z)==1 and all(v>0 for v in z)
    return dict(probabilities=wire(z))
def partition(g,labels):
    n,e,a=g;m=len(e);deg=list(map(len,a));out=[]
    for label in sorted(set(labels)):
        ids=[i for i,l in enumerate(labels) if l==label];internal=sum(u in ids and v in ids for u,v in e);volume=sum(deg[i] for i in ids)
        q=sum(F(j in a[i])-F(deg[i]*deg[j],2*m) for i in ids for j in ids)/(2*m)
        out.append(dict(label=label,nodes=ids,internal_edges=internal,volume=volume,contribution=str(q)))
    return sum(F(r['contribution']) for r in out),out
def modularity(d):
    q,out=partition(graph(d),d['labels']);return dict(modularity=str(q),groups=out)
def greedy(d):
    g=graph(d);labels=list(range(g[0]));start,_=partition(g,labels);q=start;out=[]
    while True:
        options=[]
        for u,v in itertools.combinations(sorted(set(labels)),2):
            z=[u if x==v else x for x in labels];val,_=partition(g,z);options.append((q-val,u,v,z,val))
        if not options:break
        neg,u,v,z,val=min(options)
        if neg>=0:break
        out.append(dict(left_label=u,right_label=v,gain=str(-neg),modularity=str(val)));labels=z;q=val
    actual,groups=partition(g,labels);assert actual==q
    return dict(initial_modularity=str(start),merges=out,modularity=str(q),groups=groups)
def cut(d):
    n,e,a=graph(d);out=[]
    for k in range(1,n):
        for left in itertools.combinations(range(n),k):
            if 0 not in left:continue
            s=set(left);right=[i for i in range(n) if i not in s];v=sum(len(a[i]) for i in left);w=sum(len(a[i]) for i in right)
            if not v or not w:continue
            count=sum((u in s)!=(t in s) for u,t in e);out.append((F(count,v)+F(count,w),sum(1<<i for i in left),list(left),right,count,v,w))
    z,_,left,right,count,v,w=min(out);return dict(left=left,right=right,cut_edges=count,left_volume=v,right_volume=w,normalized_cut=str(z))
def truss(d):
    n,e,a=graph(d);nums={t:2 for t in e}
    # Independently solve each threshold from the complete original edge set.
    for k in range(3,n+1):
        remain=set(e)
        while True:
            triangles=[set(t) for t in itertools.combinations(range(n),3) if set(itertools.combinations(t,2))<=remain]
            weak={r for r in remain if sum(set(r)<=t for t in triangles)<k-2}
            if not weak:break
            remain-=weak
        for r in remain:nums[r]=k
    return dict(edges=[dict(edge(u,v),truss_number=nums[u,v]) for u,v in e])
def triad(d):
    n,e,a=graph(d,True);arcs=list(itertools.permutations(range(3),2))
    def canonical(es):
        return min(sum(1<<arcs.index((p[i],p[j])) for i,j in es) for p in itertools.permutations(range(3)))
    counts={canonical([a for i,a in enumerate(arcs) if m&(1<<i)]):0 for m in range(64)}
    assert len(counts)==16
    for ids in itertools.combinations(range(n),3):
        es=[(i,j) for i,j in arcs if ids[j] in a[ids[i]]];counts[canonical(es)]+=1
    return dict(triads=[dict(canonical_mask=k,count=counts[k]) for k in sorted(counts)])
def burt(d):
    n,e,a=graph(d);P=[[F(j in a[i],len(a[i])) if a[i] else F(0) for j in range(n)] for i in range(n)];out=[]
    for i in range(n):
        out.append(str(sum((P[i][j]+sum(P[i][q]*P[q][j] for q in range(n)))**2 for j in a[i])) if a[i] else None)
    return dict(constraints=out)
def assort(d):
    n,e,a=graph(d);pairs=[(len(a[u]),len(a[v])) for u,v in e]+[(len(a[v]),len(a[u])) for u,v in e]
    if not pairs:return dict(degree_assortativity=None)
    mu=F(sum(x for x,y in pairs),len(pairs));den=sum((x-mu)**2 for x,y in pairs);z=sum((x-mu)*(y-mu) for x,y in pairs)
    return dict(degree_assortativity=str(z/den) if den else None)
ORACLE=dict(between=between,harmonic=harmonic,katz=katz,pagerank=pagerank,modularity=modularity,greedy=greedy,cut=cut,truss=truss,triad=triad,burt=burt,assort=assort)
def cases():
    rng=random.Random(90001)
    for i in range(8):
        n=4+i%2;pairs=[(0,1)]+[(u,v) for u,v in itertools.combinations(range(n),2) if (u,v)!=(0,1) and rng.randrange(2)]
        g=dict(node_count=n,edges=[edge(u,v) for u,v in pairs]);yield 'between',g;yield 'harmonic',g;yield 'katz',dict(g,alpha_numerator=i%3,alpha_denominator=10)
        dr=dict(node_count=n,edges=[edge(u,v) for u,v in itertools.permutations(range(n),2) if rng.randrange(3)==0]);yield 'pagerank',dict(dr,damping_numerator=4,damping_denominator=5)
        yield 'modularity',dict(g,labels=[j%2 for j in range(n)]);yield 'greedy',g;yield 'cut',g;yield 'truss',g;yield 'triad',dr;yield 'burt',g;yield 'assort',g
    g=dict(node_count=4,edges=[edge(0,1),edge(1,2),edge(2,3),edge(3,0)])
    yield 'between',g
    yield 'harmonic',dict(node_count=1,edges=[])
    yield 'katz',dict(node_count=2,edges=[],alpha_numerator=100,alpha_denominator=1)
    yield 'pagerank',dict(node_count=3,edges=[],damping_numerator=9,damping_denominator=10)
    yield 'modularity',dict(g,labels=[-1,-1,7,7])
    yield 'greedy',dict(node_count=4,edges=[edge(0,1),edge(2,3)])
    yield 'cut',dict(node_count=4,edges=[edge(0,1),edge(2,3)])
    yield 'truss',dict(node_count=4,edges=[edge(u,v) for u,v in itertools.combinations(range(4),2)])
    yield 'triad',dict(node_count=2,edges=[])
    yield 'burt',dict(node_count=3,edges=[edge(0,1)])
    yield 'assort',dict(node_count=3,edges=[edge(0,1),edge(1,2),edge(2,0)])
BAD=[
 ('between',dict(node_count=2,edges=[edge(0,1),edge(1,0)])),
 ('harmonic',dict(node_count=2,edges=[edge(0,0)])),
 ('katz',dict(node_count=2,edges=[edge(0,1)],alpha_numerator=1,alpha_denominator=1)),
 ('pagerank',dict(node_count=2,edges=[],damping_numerator=1,damping_denominator=1)),
 ('modularity',dict(node_count=2,edges=[],labels=[0,1])),
 ('greedy',dict(node_count=2,edges=[])),
 ('cut',dict(node_count=2,edges=[])),
 ('truss',dict(node_count=2,edges=[edge(0,2)])),
 ('triad',dict(node_count=41,edges=[])),
 ('burt',dict(node_count=2,edges=[edge(0,0)])),
 ('assort',dict(node_count=2,edges=[edge(0,1),edge(1,0)])),
]
def field(key,k):return key+'_'+k
def fixture():
    d=json.loads((root/'input.json').read_bytes());e=json.loads((root/'expected.json').read_bytes())
    for key,_,ports in OPS:exact(ORACLE[key]({k:d[field(key,k)] for k in ports}),e[key])
    exact(e['between']['vertex_betweenness'],['0','1','0'])
    exact(e['harmonic']['nodes'][0]['harmonic_centrality'],'3/2')
    exact(e['cut']['normalized_cut'],'0')
    exact(e['assort']['degree_assortativity'],'-1')
def run():
    fixture();positive=list(cases())
    for key,d in positive:ORACLE[key](d)
    if sys.argv[1:]==['--oracle-only']:print(f'PASS independent network science fixture and {len(positive)} case oracles; native not executed');return
    binary=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(binary.read_bytes()).hexdigest()==sys.argv[2]
    def cli(cmd,f,i,ok):
        p=subprocess.run([str(binary),cmd,str(f),'--input',str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
        if ok:assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr);return p.stdout
        assert p.returncode!=0 and not p.stdout,(p.returncode,p.stdout)
    a,b=[cli(cmd,root/f,root/'input.json',True) for cmd,f in [('run','formula.json'),('run-text','formula.loom')]];assert a==b;exact(json.loads(a),json.loads((root/'expected.json').read_bytes()))
    defs={k:(op,ps) for k,op,ps in OPS}
    with tempfile.TemporaryDirectory(prefix='atomloom-network90-') as t:
        p=Path(t);j=p/'f.json';l=p/'f.loom';i=p/'input.json'
        def check(key,d,ok):
            op,ps=defs[key];j.write_text(json.dumps(dict(schema=1,name='network_demo',inputs=ps,steps=[dict(id='answer',use=op+'@1.0.0',**{'with':{k:{'ref':'inputs.'+k} for k in ps}})],outputs={'answer':{'ref':'steps.answer'}})))
            l.write_text('loom 1; formula network_demo; '+' '.join(f'input {k}: {v};' for k,v in ps.items())+' let answer = '+op+'@1.0.0('+','.join(k+'=$inputs.'+k for k in ps)+'); output answer=$steps.answer;')
            i.write_text(json.dumps(d));a,b=[cli(cmd,f,i,ok) for cmd,f in [('run',j),('run-text',l)]]
            if ok:assert a==b;exact(json.loads(a),dict(answer=ORACLE[key](d)))
        for key,d in positive:check(key,d,True)
        for key,d in BAD:check(key,d,False)
    print(f'PASS exact 11-op fixture, {len(positive)} dual-DSL positive and {len(BAD)} whole refusals')
if __name__=='__main__':run()
