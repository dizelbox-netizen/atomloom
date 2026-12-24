"""Independent finite ML reference oracles, exact Fraction."""
from fractions import Fraction as F
from pathlib import Path
import hashlib,itertools,json,random,subprocess,sys,tempfile
root=Path(__file__).resolve().parent
OPS=[
 ('kmeans','ml.deterministic_lloyd_kmeans_int',dict(points='array',seeds='array',iterations='int64')),
 ('medoids','ml.exact_kmedoids_squared_int',dict(points='array',k='int64')),
 ('ch','metrics.calinski_harabasz_cluster_scatter_int',dict(points='array',labels='array')),
 ('dunn','metrics.dunn_cluster_index_squared_int',dict(points='array',labels='array')),
 ('bcubed','metrics.bcubed_partition_agreement_int',dict(rows='records')),
 ('silhouette','metrics.squared_dissimilarity_silhouette_int',dict(points='array',labels='array')),
 ('stump','ml.optimal_weighted_gini_stump_int',dict(rows='records')),
 ('nb','ml.bernoulli_naive_bayes_fit_predict_int',dict(training='records',queries='array',pseudocount='int64')),
 ('lda','ml.equal_prior_linear_discriminant_int',dict(training='records',queries='array')),
 ('conformal','metrics.split_conformal_multiclass_set_int',dict(calibration='records',probabilities='array',scale='int64',alpha_numerator='int64',alpha_denominator='int64')),
 ('importance','metrics.exact_linear_permutation_feature_importance_int',dict(rows='records',coefficients='array',intercept='int64',features='array')),
]
def field(key,k):
    if k=='rows':return dict(bcubed='agreement_rows',stump='stump_rows',importance='importance_rows').get(key,k)
    if key in ('nb','lda') and k in ('training','queries'):return key+'_'+k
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
def mean(x):return F(sum(x),len(x))
def center(x):return tuple(mean(v) for v in zip(*x))
def dist(a,b):return sum((x-y)**2 for x,y in zip(a,b))
def product(xs):
    p=1
    for x in xs:p*=x
    return p
def kmeans(d):
    p=d['points'];cs=[tuple(map(F,p[i])) for i in d['seeds']];old=None;converged=False
    for step in range(1,d['iterations']+1):
        labels=[min(range(len(cs)),key=lambda i:(dist(x,cs[i]),i)) for x in p]
        groups=[[x for x,j in zip(p,labels) if j==i] for i in range(len(cs))]
        cs=[center(g) if g else c for g,c in zip(groups,cs)]
        if old==labels:converged=True;break
        old=labels
    return dict(assignments=labels,clusters=[dict(cluster=i,center=[str(v) for v in c],count=len(g)) for i,(c,g) in enumerate(zip(cs,groups))],objective_sse=str(sum(dist(x,cs[i]) for x,i in zip(p,labels))),iterations=step,converged=converged)
def medoids(d):
    p=d['points'];k=d['k'];options=[]
    for s in itertools.combinations(range(len(p)),k):
        assignments=[min(s,key=lambda i:(dist(x,p[i]),i)) for x in p];options.append((sum(dist(x,p[i]) for x,i in zip(p,assignments)),s,assignments))
    v,s,a=min(options);return dict(medoids=list(s),assignments=a,objective_squared=str(v))
def groups(d):
    p,l=d['points'],d['labels'];return {k:[x for x,v in zip(p,l) if v==k] for k in set(l)}
def ch(d):
    gs=groups(d);p=d['points'];k,n=len(gs),len(p);grand=center(p)
    # Pairwise scatter identity, rather than centering each group.
    within=sum(F(sum(dist(x,y) for x,y in itertools.combinations(g,2)),len(g)) for g in gs.values())
    between=sum(len(g)*dist(center(g),grand) for g in gs.values())
    return dict(within_scatter=str(within),between_scatter=str(between),index=str(between*(n-k)/(within*(k-1))) if within else None)
def dunn(d):
    p,l=d['points'],d['labels'];pairs=[(i,j,dist(p[i],p[j])) for i,j in itertools.combinations(range(len(p)),2)];cross=min(v for i,j,v in pairs if l[i]!=l[j]);within=max([v for i,j,v in pairs if l[i]==l[j]]+[0])
    return dict(minimum_cross_squared=str(cross),maximum_within_squared=str(within),dunn_squared=str(F(cross,within)) if within else None)
def bcubed(d):
    rows=d['rows'];pr,re=[],[]
    for r in rows:
        a={i for i,x in enumerate(rows) if x['reference']==r['reference']};b={i for i,x in enumerate(rows) if x['predicted']==r['predicted']};pr.append(F(len(a&b),len(b)));re.append(F(len(a&b),len(a)))
    p,r=mean(pr),mean(re);return dict(precision=str(p),recall=str(r),f1_of_macro_precision_recall=str(2*p*r/(p+r)))
def silhouette(d):
    p,l=d['points'],d['labels'];out=[]
    for i,x in enumerate(p):
        own=[dist(x,v) for j,v in enumerate(p) if j!=i and l[j]==l[i]];a=mean(own) if own else F(0)
        b,k=min((mean([dist(x,v) for v,z in zip(p,l) if z==c]),c) for c in set(l) if c!=l[i]);s=(b-a)/max(a,b) if own and max(a,b)>0 else F(0)
        out.append(dict(ordinal=i,own_mean_squared=str(a),nearest_other_mean_squared=str(b),nearest_other_label=k,silhouette_squared_dissimilarity=str(s)))
    return dict(rows=out,mean_silhouette_squared_dissimilarity=str(mean([F(r['silhouette_squared_dissimilarity']) for r in out])))
def stump(d):
    rows=d['rows'];n=len(rows[0]['features'])
    def w(rs):return sum(r['weight'] for r in rs)
    def gini(rs):return sum((F(a['weight']*b['weight'],w(rs)**2) for a in rs for b in rs if a['label']!=b['label']),F(0))
    def label(rs):return min({r['label'] for r in rs},key=lambda l:(-sum(r['weight'] for r in rs if r['label']==l),l))
    parent=gini(rows);options=[]
    for f in range(n):
        for cut in sorted({r['features'][f] for r in rows})[:-1]:
            l=[r for r in rows if r['features'][f]<=cut];r=[r for r in rows if r['features'][f]>cut];v=(gini(l)*w(l)+gini(r)*w(r))/w(rows)
            options.append((v,f,cut,l,r))
    v,f,cut,l,r=min(options,key=lambda x:x[:3])
    return dict(feature=f,threshold_inclusive=cut,parent_impurity=str(parent),weighted_child_impurity=str(v),gain=str(parent-v),left_weight=str(w(l)),right_weight=str(w(r)),left_label=label(l),right_label=label(r))
def nb(d):
    rows=d['training'];queries=d['queries'];a=d['pseudocount'];labels=sorted({r['label'] for r in rows});out=[]
    for i,x in enumerate(queries):
        probs=[]
        for l in labels:
            g=[r['features'] for r in rows if r['label']==l];prior=F(len(g)+a,len(rows)+a*len(labels))
            likelihood=product(F(sum(v[j]==b for v in g)+a,len(g)+2*a) for j,b in enumerate(x));probs.append((l,prior*likelihood))
        total=sum(v for _,v in probs);winner=min(probs,key=lambda t:(-t[1],t[0]))[0]
        out.append(dict(ordinal=i,prediction=winner,posterior=[dict(label=l,probability=str(v/total)) for l,v in probs]))
    return out
def determinant(a):
    n=len(a)
    return sum((-1)**sum(p[i]>p[j] for i in range(n) for j in range(i+1,n))*product(a[i][p[i]] for i in range(n)) for p in itertools.permutations(range(n)))
def lda(d):
    rows=d['training'];labels=sorted({r['label'] for r in rows});gs={k:[r['features'] for r in rows if r['label']==k] for k in labels};m={k:center(v) for k,v in gs.items()};dim=len(rows[0]['features']);df=len(rows)-len(labels)
    # Pooled scatter via pairwise differences; inverse via cofactors.
    cov=[[sum(F(sum((a[i]-b[i])*(a[j]-b[j]) for a,b in itertools.combinations(g,2)),len(g)) for g in gs.values())/df for j in range(dim)] for i in range(dim)]
    det=determinant(cov);assert det
    inv=[[(-1)**(i+j)*determinant([[cov[a][b] for b in range(dim) if b!=i] for a in range(dim) if a!=j])/det for j in range(dim)] for i in range(dim)]
    out=[]
    for k,x in enumerate(d['queries']):
        scores=[]
        for l in labels:
            z=[a-b for a,b in zip(x,m[l])];v=sum(z[i]*inv[i][j]*z[j] for i in range(dim) for j in range(dim));scores.append((l,v))
        out.append(dict(ordinal=k,prediction=min(scores,key=lambda x:(x[1],x[0]))[0],scores=[dict(label=l,mahalanobis_squared=str(v)) for l,v in scores]))
    return out
def conformal(d):
    a,b,s=d['alpha_numerator'],d['alpha_denominator'],d['scale'];rows=d['calibration'];v=F((len(rows)+1)*(b-a),b);rank=-(-v.numerator//v.denominator)
    scores=sorted(s-r['probabilities'][r['actual']] for r in rows);threshold=s if rank>len(scores) else scores[rank-1]
    return dict(rank=rank,threshold_nonconformity=threshold,classes=[i for i,v in enumerate(d['probabilities']) if s-v<=threshold])
def importance(d):
    rows=d['rows'];beta=d['coefficients'];intercept=d['intercept'];n=len(rows)
    def loss(xs):return mean([(intercept+sum(a*b for a,b in zip(x,beta))-r['target'])**2 for x,r in zip(xs,rows)])
    p=[r['features'] for r in rows];before=loss(p);out=[]
    for f in d['features']:
        values=[]
        for perm in itertools.permutations(range(n)):
            x=[v[:] for v in p]
            for i,j in enumerate(perm):x[i][f]=p[j][f]
            values.append(loss(x))
        after=mean(values);out.append(dict(feature=f,permutation_count=len(values),baseline_mse=str(before),mean_permuted_mse=str(after),importance=str(after-before)))
    return out
ORACLE=dict(kmeans=kmeans,medoids=medoids,ch=ch,dunn=dunn,bcubed=bcubed,silhouette=silhouette,stump=stump,nb=nb,lda=lda,conformal=conformal,importance=importance)
def row(x,label,weight=None):return dict(features=x,label=label,**({'weight':weight} if weight is not None else {}))
def cases():
    rng=random.Random(70001);lo=-(1<<63);hi=(1<<63)-1
    for k in range(8):
        p=[[rng.randrange(-6,7),rng.randrange(-6,7)] for _ in range(5+k%2)];labels=[i%2 for i in range(len(p))]
        yield 'kmeans',dict(points=p,seeds=[0,1],iterations=k%4+1)
        yield 'medoids',dict(points=p,k=2+k%2)
        for key in ('ch','dunn','silhouette'):yield key,dict(points=p,labels=labels)
        yield 'bcubed',dict(rows=[dict(reference=i%3,predicted=rng.randrange(3)) for i in range(7)])
        p[0][0]=min(x[0] for x in p)-1
        yield 'stump',dict(rows=[row(x,l,rng.randrange(1,5)) for x,l in zip(p,labels)])
        yield 'nb',dict(training=[row([rng.randrange(2),rng.randrange(2)],i%2) for i in range(6)],queries=[[0,0],[1,1]],pseudocount=k+1)
        # Two classes with full pooled covariance guaranteed by basis perturbations.
        train=[row([0,0],0),row([1,0],0),row([0,1],0),row([k+3,3],1),row([k+4,3],1),row([k+3,4],1)]
        yield 'lda',dict(training=train,queries=[[1,1],[k+3,3]])
        calibration=[dict(probabilities=[v,10-v],actual=i%2) for i,v in enumerate([1,6,4,9,2])]
        yield 'conformal',dict(calibration=calibration,probabilities=[k,10-k],scale=10,alpha_numerator=k+1,alpha_denominator=10)
        yield 'importance',dict(rows=[dict(features=x,target=rng.randrange(-6,7)) for x in p[:4]],coefficients=[2,-1],intercept=1,features=[0,1])
    yield 'kmeans',dict(points=[[5],[5],[5]],seeds=[0,1],iterations=3)
    yield 'medoids',dict(points=[[0],[0],[1]],k=2)
    yield 'ch',dict(points=[[0],[0],[1],[1]],labels=[0,0,1,1])
    yield 'dunn',dict(points=[[0],[0],[1]],labels=[0,0,1])
    yield 'silhouette',dict(points=[[0],[0],[0]],labels=[0,0,1])
    yield 'stump',dict(rows=[row([lo],-1,hi),row([hi],1,hi)])
    yield 'nb',dict(training=[row([0],0),row([1],1)],queries=[[0],[1]],pseudocount=hi)
    yield 'conformal',dict(calibration=[dict(probabilities=[hi,0],actual=0)],probabilities=[0,hi],scale=hi,alpha_numerator=1,alpha_denominator=hi)
    yield 'importance',dict(rows=[dict(features=[lo],target=hi),dict(features=[hi],target=lo)],coefficients=[hi],intercept=lo,features=[0])
BAD=[
 ('kmeans',dict(points=[[0],[1]],seeds=[0,0],iterations=2)),
 ('medoids',dict(points=[[0],[1]],k=3)),
 ('ch',dict(points=[[0],[1]],labels=[0,1])),
 ('dunn',dict(points=[[0],[1]],labels=[0,0])),
 ('bcubed',dict(rows=[dict(reference=0,predicted=True)])),
 ('silhouette',dict(points=[[0],[1]],labels=[0])),
 ('stump',dict(rows=[row([1],0,1),row([1],1,1)])),
 ('stump',dict(rows=[row([0],0,0),row([1],1,1)])),
 ('nb',dict(training=[row([0],0),row([2],1)],queries=[[0]],pseudocount=1)),
 ('lda',dict(training=[row([0],0),row([0],0),row([1],1),row([1],1)],queries=[[0]])),
 ('conformal',dict(calibration=[dict(probabilities=[1,2],actual=0)],probabilities=[1,1],scale=2,alpha_numerator=1,alpha_denominator=2)),
 ('importance',dict(rows=[dict(features=[0],target=0),dict(features=[1],target=1)],coefficients=[1],intercept=0,features=[0,0])),
]
def fixture():
    d=json.loads((root/'input.json').read_bytes());e=json.loads((root/'expected.json').read_bytes())
    for key,_,ports in OPS:exact(ORACLE[key]({k:d[field(key,k)] for k in ports}),e[key])
    exact(e['kmeans']['objective_sse'],'4');exact(e['medoids']['objective_squared'],'8');exact(e['stump']['gain'],'4/9')
    exact(e['conformal']['classes'],[0,1])
def run():
    fixture();positive=list(cases())
    for key,d in positive:ORACLE[key](d)
    if sys.argv[1:]==['--oracle-only']:print(f'PASS independent finite ML fixture and {len(positive)} case oracles; native not executed');return
    binary=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(binary.read_bytes()).hexdigest()==sys.argv[2]
    def cli(cmd,f,i,ok):
        p=subprocess.run([str(binary),cmd,str(f),'--input',str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
        if ok:assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr);return p.stdout
        assert p.returncode!=0 and not p.stdout,(p.returncode,p.stdout)
    a,b=[cli(cmd,root/f,root/'input.json',True) for cmd,f in [('run','formula.json'),('run-text','formula.loom')]];assert a==b;exact(json.loads(a),json.loads((root/'expected.json').read_bytes()))
    defs={k:(op,ps) for k,op,ps in OPS}
    with tempfile.TemporaryDirectory(prefix='atomloom-ml70-') as t:
        p=Path(t);j=p/'f.json';l=p/'f.loom';i=p/'input.json'
        def check(key,d,ok):
            op,ps=defs[key];j.write_text(json.dumps(dict(schema=1,name='ml_demo',inputs=ps,steps=[dict(id='answer',use=op+'@1.0.0',**{'with':{k:{'ref':'inputs.'+k} for k in ps}})],outputs={'answer':{'ref':'steps.answer'}})))
            l.write_text('loom 1; formula ml_demo; '+' '.join(f'input {k}: {v};' for k,v in ps.items())+' let answer = '+op+'@1.0.0('+','.join(k+'=$inputs.'+k for k in ps)+'); output answer=$steps.answer;')
            i.write_text(json.dumps(d));a,b=[cli(cmd,f,i,ok) for cmd,f in [('run',j),('run-text',l)]]
            if ok:assert a==b;exact(json.loads(a),dict(answer=ORACLE[key](d)))
        for key,d in positive:check(key,d,True)
        for key,d in BAD:check(key,d,False)
    print(f'PASS exact 11-op fixture, {len(positive)} dual-DSL positive and {len(BAD)} whole refusals')
if __name__=='__main__':run()
