"""Independent exact finite probability model references."""
from pathlib import Path
from fractions import Fraction as F
import hashlib,itertools,json,random,subprocess,sys,tempfile,math,copy
root=Path(__file__).resolve().parent
OPS=[
 ('eliminate','probability.factor_variable_elimination_int',dict(domains='array',factors='records',evidence='records',eliminate='array')),
 ('schedule','probability.factor_min_fill_schedule_int',dict(domains='array',scopes='array')),
 ('map','probability.factor_top_k_map_int',dict(domains='array',factors='records',evidence='records',count='int64')),
 ('tree','probability.factor_tree_sum_product_int',dict(domains='array',factors='records',evidence='records')),
 ('loopy','probability.factor_loopy_belief_rounds_int',dict(domains='array',factors='records',evidence='records',rounds='int64')),
 ('gradient','probability.factor_partition_cell_gradient_int',dict(domains='array',factors='records',evidence='records')),
 ('cnf','probability.independent_bernoulli_weighted_cnf_int',dict(true_weights='array',scale='int64',clauses='array')),
 ('em','probability.categorical_mixture_em_step_int',dict(counts='array',component_weights='array',category_weights='array')),
 ('ds','probability.dempster_shafer_combine_int',dict(frame_size='int64',left='records',right='records',queries='array')),
 ('coupling','probability.maximal_categorical_coupling_int',dict(left='array',right='array')),
 ('credal','probability.independent_interval_prior_posterior_bounds_int',dict(intervals='records',scale='int64',likelihood='array',event='array')),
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
def norm(w):return [F(v,sum(w)) for v in w]
def wire(w):return list(map(str,w))
def states(d,ids):return itertools.product(*(range(d[i]) for i in ids))
def weights(f,d):return dict(zip(states(d,f['scope']),f['weights']))
def ev(d):return {r['variable']:r['value'] for r in d['evidence']}
def joint(d):
    domain=d['domains'];factors=[(r['scope'],weights(r,domain)) for r in d['factors']];e=ev(d)
    return [(a,math.prod(t[tuple(a[i] for i in s)] for s,t in factors)) for a in states(domain,range(len(domain))) if all(a[i]==v for i,v in e.items())]
def eliminate(d):
    rows=joint(d);z=sum(w for _,w in rows);ret=[i for i in range(len(d['domains'])) if i not in d['eliminate']];p=[sum(w for a,w in rows if tuple(a[i] for i in ret)==t) for t in states(d['domains'],ret)]
    return dict(retained=ret,partition=str(z),probabilities=wire(norm(p)))
def schedule(d):
    domains=d['domains'];alive=set(range(len(domains)));pairs=set()
    for s in d['scopes']:pairs.update(tuple(sorted(v)) for v in itertools.combinations(s,2))
    out=[];peak=1
    while alive:
        options=[]
        for i in sorted(alive):
            neigh=[j for j in sorted(alive-{i}) if tuple(sorted((i,j))) in pairs];missing=set(itertools.combinations(neigh,2))-pairs
            options.append((len(missing),i,neigh,missing))
        f,i,s,missing=min(options);pairs|=missing;alive.remove(i);cells=math.prod(domains[j] for j in [i]+s);peak=max(cells,peak);out.append(dict(variable=i,neighbors=s,fill_edges=f,clique_cells=cells))
    return dict(schedule=out,peak_cells=peak)
def map_top(d):
    rows=[(a,w) for a,w in joint(d) if w>0];z=sum(w for a,w in rows);out=sorted(rows,key=lambda r:(-r[1],r[0]))[:d['count']]
    return dict(partition=str(z),positive_assignments=len(rows),assignments=[dict(assignment=list(a),probability=str(F(w,z))) for a,w in out])
def edges(d):return [(v,i) for i,f in enumerate(d['factors']) for v in f['scope']]
def tree(d):
    domains=d['domains'];n=len(domains);f=d['factors'];e=ev(d);E=edges(d);rows=joint(d);z=sum(w for a,w in rows)
    # Delete each incidence and enumerate only the connected side. Variable-side includes its evidence; factor-side fixes boundary coordinate but excludes that variable's evidence.
    G={i:set() for i in range(n+len(f))}
    for v,j in E:G[v].add(n+j);G[n+j].add(v)
    def side(start,cut,pinned):
        reach={start};queue=[start]
        for u in queue:
            for v in G[u]:
                if {u,v}==set(cut) or v in reach:continue
                reach.add(v);queue.append(v)
        variables=sorted(v for v in reach if v<n and v!=pinned);factors=sorted(v-n for v in reach if v>=n);out=[]
        for label in range(domains[pinned]):
            total=0
            for values in states(domains,variables):
                a=dict(zip(variables,values));a[pinned]=label
                if any(a[v]!=value for v,value in e.items() if v in reach):continue
                total+=math.prod(weights(f[j],domains)[tuple(a[v] for v in f[j]['scope'])] for j in factors)
            out.append(total)
        return wire(norm(out))
    msg=[dict(variable=v,factor=j,variable_to_factor=side(v,(v,n+j),v),factor_to_variable=side(n+j,(v,n+j),v)) for v,j in E]
    beliefs=[wire([F(sum(w for a,w in rows if a[v]==u),z) for u in range(domains[v])]) for v in range(n)]
    return dict(messages=msg,beliefs=beliefs,partition=str(z))
def loopy(d):
    domains=d['domains'];f=d['factors'];e=ev(d);E=edges(d);vf={x:[F(1,domains[x[0]])]*domains[x[0]] for x in E};fv=copy.deepcopy(vf)
    def vmsg(v,j,old):
        return norm([math.prod(old[v,h][k] for u,h in E if u==v and h!=j)*(v not in e or e[v]==k) for k in range(domains[v])])
    def fmsg(v,j,old):
        s=f[j]['scope'];a=weights(f[j],domains);out=[]
        for i in range(domains[v]):
            out.append(sum(w*math.prod(old[u,j][k] for u,k in zip(s,st) if u!=v) for st,w in a.items() if st[s.index(v)]==i))
        return norm(out)
    for _ in range(d['rounds']):
        vf,fv={x:vmsg(*x,fv) for x in E},{x:fmsg(*x,vf) for x in E}
    return dict(messages=[dict(variable=v,factor=j,variable_to_factor=wire(vf[v,j]),factor_to_variable=wire(fv[v,j])) for v,j in E],beliefs=[wire(vmsg(v,-1,fv)) for v in range(len(domains))])
def gradient(d):
    z=sum(w for a,w in joint(d));g=[]
    # Exact unit finite differences of a multilinear cell parameter.
    for i,f in enumerate(d['factors']):
        row=[]
        for j in range(len(f['weights'])):
            t=copy.deepcopy(d);t['factors'][i]['weights'][j]+=1;row.append(str(sum(w for a,w in joint(t))-z))
        g.append(row)
    return dict(partition=str(z),cell_gradients=g)
def cnf(d):
    p=[F(v,d['scale']) for v in d['true_weights']];rows=[]
    for a in itertools.product((False,True),repeat=len(p)):
        if all(any(a[abs(v)-1]==(v>0) for v in c) for c in d['clauses']):
            rows.append((a,math.prod(q if x else 1-q for x,q in zip(a,p))))
    z=sum(w for a,w in rows);return dict(satisfaction_probability=str(z),conditional_true_probabilities=wire([sum(w for a,w in rows if a[i])/z for i in range(len(p))]) if z else None)
def em(d):
    c=d['counts'];p=norm(d['component_weights']);q=[norm(r) for r in d['category_weights']]
    def likelihood(p,q):return math.prod(sum(p[i]*q[i][j] for i in range(len(p)))**n for j,n in enumerate(c))
    resp=[];exp=[[F(0) for j in c] for i in p]
    for j,n in enumerate(c):
        joint=[p[i]*q[i][j] for i in range(len(p))]
        if sum(joint)==0:assert n==0;resp.append(None);continue
        z=norm(joint);resp.append(wire(z))
        for i in range(len(p)):exp[i][j]=n*z[i]
    pp=norm([sum(r) for r in exp]);qq=[norm(r) for r in exp];old,new=likelihood(p,q),likelihood(pp,qq);assert new>=old
    return dict(responsibilities_by_category=resp,component_probabilities=wire(pp),category_probabilities=[wire(r) for r in qq],old_ordered_likelihood=str(old),new_ordered_likelihood=str(new))
def ds(d):
    def mass(x):return {r['mask']:F(r['weight'],sum(s['weight'] for s in x)) for r in x}
    a,b=mass(d['left']),mass(d['right']);p={}
    for i,w in a.items():
        for j,v in b.items():p[i&j]=p.get(i&j,F(0))+w*v
    K=p.pop(0,F(0));z={i:v/(1-K) for i,v in p.items()};out=[]
    for q in d['queries']:out.append(dict(mask=q,belief=str(sum(v for i,v in z.items() if i&q==i)),plausibility=str(sum(v for i,v in z.items() if i&q))))
    return dict(conflict=str(K),combined=[dict(mask=i,mass=str(z[i])) for i in sorted(z)],queries=out)
def coupling(d):
    p,q=norm(d['left']),norm(d['right']);shared=[min(a,b) for a,b in zip(p,q)];tv=sum(abs(a-b) for a,b in zip(p,q))/2;n=len(p)
    z=[[shared[i] if i==j else F(0) for j in range(n)] for i in range(n)]
    if tv:
        for i in range(n):
            for j in range(n):z[i][j]+=(p[i]-shared[i])*(q[j]-shared[j])/tv
    assert list(map(sum,z))==p and list(map(sum,zip(*z)))==q and sum(z[i][i] for i in range(n))==1-tv
    return dict(joint=[wire(r) for r in z],equality_probability=str(1-tv),total_variation=str(tv))
def credal(d):
    rows=d['intervals'];scale=d['scale'];n=len(rows);scores=[]
    def posterior(w):
        p=[F(v,scale) for v in w];mass=[]
        for m in range(1<<n):mass.append(F(d['likelihood'][m],scale)*math.prod(v if m&(1<<i) else 1-v for i,v in enumerate(p)))
        return sum(v for v,flag in zip(mass,d['event']) if flag)/sum(mass)
    for m in range(1<<n):
        w=[r['upper'] if m&(1<<i) else r['lower'] for i,r in enumerate(rows)];scores.append((posterior(w),m,w))
    lo,_,a=min(scores);hi,_,b=min(scores,key=lambda x:(-x[0],x[1]))
    for w in itertools.product(*[range(r['lower'],r['upper']+1) for r in rows]):assert lo<=posterior(w)<=hi
    return dict(minimum=str(lo),maximum=str(hi),minimum_prior_weights=a,maximum_prior_weights=b)
ORACLE=dict(eliminate=eliminate,schedule=schedule,map=map_top,tree=tree,loopy=loopy,gradient=gradient,cnf=cnf,em=em,ds=ds,coupling=coupling,credal=credal)
def factor(s,w):return dict(scope=s,weights=w)
def model(i=0):
    return dict(domains=[2,3,2],factors=[factor([1,0],[1,2,3,4,5,6]),factor([1,2],[2,1,1,3,1,2]),factor([0],[i+1,2])],evidence=[] if i%2==0 else [dict(variable=2,value=1)])
def mass(m,w):return dict(mask=m,weight=w)
def cases():
    rng=random.Random(86001)
    for i in range(8):
        d=model(i);yield 'eliminate',dict(d,eliminate=[i%3]);yield 'schedule',dict(domains=d['domains'],scopes=[f['scope'] for f in d['factors']]);yield 'map',dict(d,count=1+i);yield 'tree',d
        dd=copy.deepcopy(d);dd['factors'].append(factor([0,2],[2,1,1,2]));yield 'loopy',dict(dd,rounds=1+i%4);dd['factors'][0]['weights'][0]=0;yield 'gradient',dd
        yield 'cnf',dict(true_weights=[i,4,7],scale=10,clauses=[[1,-2],[2,3],[-1,3]])
        yield 'em',dict(counts=[2+i,3,1],component_weights=[1,2],category_weights=[[2,3,4],[4,1,2]])
        yield 'ds',dict(frame_size=3,left=[mass(1,1+i),mass(7,2)],right=[mass(2,1),mass(3,2),mass(7,1)],queries=[0,1,2,3,7])
        yield 'coupling',dict(left=[i,3,2],right=[1,2+i,0])
        yield 'credal',dict(intervals=[dict(lower=1,upper=3),dict(lower=0,upper=i%4)],scale=4,likelihood=[1,2,3,4],event=[False,True,False,True])
    yield 'eliminate',dict(model(),eliminate=[0,1,2])
    yield 'schedule',dict(domains=[2,2,2],scopes=[[0,1],[1,2],[0,2]])
    yield 'map',dict(domains=[2],factors=[factor([], [1])],evidence=[],count=5)
    yield 'tree',dict(domains=[2],factors=[factor([0],[1,3])],evidence=[dict(variable=0,value=1)])
    yield 'loopy',dict(domains=[2],factors=[factor([0],[1,3])],evidence=[],rounds=1)
    yield 'gradient',dict(domains=[2],factors=[factor([0],[0,0]),factor([0],[2,3])],evidence=[])
    yield 'cnf',dict(true_weights=[1],scale=2,clauses=[[1],[-1]])
    yield 'cnf',dict(true_weights=[1],scale=2,clauses=[])
    yield 'em',dict(counts=[1,2,0],component_weights=[1,1],category_weights=[[1,1,0],[2,1,0]])
    yield 'ds',dict(frame_size=1,left=[mass(1,1)],right=[mass(1,2)],queries=[1,0])
    yield 'coupling',dict(left=[1,1],right=[1,1])
    yield 'credal',dict(intervals=[dict(lower=0,upper=4)],scale=4,likelihood=[1,1],event=[False,True])
BAD=[
 ('eliminate',dict(domains=[2],factors=[factor([0],[0,0])],evidence=[],eliminate=[])),
 ('schedule',dict(domains=[2,2],scopes=[[0,0]])),
 ('map',dict(model(),count=0)),
 ('tree',dict(domains=[2,2],factors=[factor([0,1],[1]*4),factor([0,1],[1]*4)],evidence=[])),
 ('loopy',dict(model(),rounds=5)),
 ('gradient',dict(domains=[2],factors=[factor([0],[1])],evidence=[])),
 ('cnf',dict(true_weights=[1],scale=2,clauses=[[0]])),
 ('em',dict(counts=[1,0],component_weights=[1,1],category_weights=[[1,0],[0,1]])),
 ('ds',dict(frame_size=2,left=[mass(1,1)],right=[mass(2,1)],queries=[1])),
 ('coupling',dict(left=[0,0],right=[1,1])),
 ('credal',dict(intervals=[dict(lower=0,upper=1)],scale=1,likelihood=[0,1],event=[False,True])),
]
def field(key,k):return key+'_'+k
def fixture():
    d=json.loads((root/'input.json').read_bytes());e=json.loads((root/'expected.json').read_bytes())
    for key,_,ports in OPS:exact(ORACLE[key]({k:d[field(key,k)] for k in ports}),e[key])
    exact(e['eliminate']['partition'],'10')
    exact(e['tree']['beliefs'],[['3/10','7/10'],['2/5','3/5']])
    exact(e['gradient']['cell_gradients'],[['1','1','1','1']])
    exact(e['coupling']['total_variation'],'1/2')
def run():
    fixture();positive=list(cases())
    for key,d in positive:ORACLE[key](d)
    if sys.argv[1:]==['--oracle-only']:print(f'PASS independent factor/probability fixture and {len(positive)} case oracles; native not executed');return
    binary=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(binary.read_bytes()).hexdigest()==sys.argv[2]
    def cli(cmd,f,i,ok):
        p=subprocess.run([str(binary),cmd,str(f),'--input',str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
        if ok:assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr);return p.stdout
        assert p.returncode!=0 and not p.stdout,(p.returncode,p.stdout)
    a,b=[cli(cmd,root/f,root/'input.json',True) for cmd,f in [('run','formula.json'),('run-text','formula.loom')]];assert a==b;exact(json.loads(a),json.loads((root/'expected.json').read_bytes()))
    defs={k:(op,ps) for k,op,ps in OPS}
    with tempfile.TemporaryDirectory(prefix='atomloom-factor86-') as t:
        p=Path(t);j=p/'f.json';l=p/'f.loom';i=p/'input.json'
        def check(key,d,ok):
            op,ps=defs[key];j.write_text(json.dumps(dict(schema=1,name='factor_demo',inputs=ps,steps=[dict(id='answer',use=op+'@1.0.0',**{'with':{k:{'ref':'inputs.'+k} for k in ps}})],outputs={'answer':{'ref':'steps.answer'}})))
            l.write_text('loom 1; formula factor_demo; '+' '.join(f'input {k}: {v};' for k,v in ps.items())+' let answer = '+op+'@1.0.0('+','.join(k+'=$inputs.'+k for k in ps)+'); output answer=$steps.answer;')
            i.write_text(json.dumps(d));a,b=[cli(cmd,f,i,ok) for cmd,f in [('run',j),('run-text',l)]]
            if ok:assert a==b;exact(json.loads(a),dict(answer=ORACLE[key](d)))
        for key,d in positive:check(key,d,True)
        for key,d in BAD:check(key,d,False)
    print(f'PASS exact 11-op fixture, {len(positive)} dual-DSL positive and {len(BAD)} whole refusals')
if __name__=='__main__':run()
