"""Independent exact finite uncertainty and robust-estimation references."""
from pathlib import Path
from fractions import Fraction as F
import hashlib,itertools,json,random,subprocess,sys,tempfile
root=Path(__file__).resolve().parent
OPS=[
 ('variance','metrics.sharp_interval_sample_variance_bounds_int',dict(intervals='records')),
 ('covariance','metrics.sharp_interval_sample_covariance_bounds_int',dict(pairs='records')),
 ('kendall','metrics.finite_interval_kendall_tau_a_bounds_int',dict(pairs='records')),
 ('mom','metrics.explicit_group_median_of_means_int',dict(groups='array')),
 ('scales','metrics.unscaled_robust_pair_distance_scales_int',dict(samples='array')),
 ('mcd','metrics.minimum_covariance_determinant_subset_int',dict(points='array',keep='int64')),
 ('lts','metrics.least_trimmed_squares_line_int',dict(pairs='records',keep='int64')),
 ('quantile','metrics.affine_quantile_regression_exact_int',dict(pairs='records',tau_numerator='int64',tau_denominator='int64')),
 ('minimax','metrics.minimax_absolute_residual_line_int',dict(pairs='records')),
 ('consensus','metrics.observed_pair_consensus_line_int',dict(pairs='records',tolerance='int64')),
 ('deletion','metrics.delete_k_sample_variance_envelope_int',dict(samples='array',delete_count='int64')),
]
def field(key,k):
    if k=='pairs':return 'interval_pairs' if key in ('covariance','kendall') else 'line_pairs'
    if k=='keep':return key+'_keep'
    return k
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys()
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def mean(x):return F(sum(x),len(x))
def ss(x):return sum((v-mean(x))**2 for v in x)
def var(x):return ss(x)/(len(x)-1)
def cov(x,y):return sum((a-mean(x))*(b-mean(y)) for a,b in zip(x,y))/(len(x)-1)
def wire(x,y):return [dict(x=a,y=b) for a,b in zip(x,y)]
def variance(d):
    intervals=[(v['lower'],v['upper']) for v in d['intervals']];n=len(intervals);candidates=[]
    # Exhaust all active faces for small boxes: fixed lower, upper or
    # free coordinate (all free optimal at common mean of fixed coords).
    for status in itertools.product((0,1,2),repeat=n):
        fixed=[intervals[i][s] for i,s in enumerate(status) if s<2]
        if fixed:m=mean(fixed)
        else:
            m=F(max(a for a,b in intervals))
            if m>min(b for a,b in intervals):continue
        x=[F(intervals[i][s]) if s<2 else m for i,s in enumerate(status)]
        if all(a<=v<=b for v,(a,b) in zip(x,intervals)):candidates.append((var(x),mean(x),x))
    low,_,a=min(candidates)
    vertices=[]
    for mask in range(1<<n):
        x=[r[(mask>>i)&1] for i,r in enumerate(intervals)];vertices.append((var(x),mask,x))
    high,_,b=min(vertices,key=lambda x:(-x[0],x[1]))
    return dict(minimum_variance=str(low),minimum_witness=[str(v) for v in a],maximum_variance=str(high),maximum_witness=b)
def interval_pairs(d):return [(r['x_lower'],r['x_upper'],r['y_lower'],r['y_upper']) for r in d['pairs']]
def covariance(d):
    z=interval_pairs(d);options=[]
    for mask in range(1<<(2*len(z))):
        x=[v[(mask>>(2*i))&1] for i,v in enumerate(z)];y=[v[2+((mask>>(2*i+1))&1)] for i,v in enumerate(z)]
        options.append((cov(x,y),mask,wire(x,y)))
    lo,_,a=min(options,key=lambda x:(x[0],x[1]));hi,_,b=min(options,key=lambda x:(-x[0],x[1]))
    return dict(minimum_covariance=str(lo),minimum_witness=a,maximum_covariance=str(hi),maximum_witness=b)
def kendall(d):
    z=interval_pairs(d);domains=[range(v,w+1) for r in z for v,w in (r[:2],r[2:])];options=[]
    def sign(x):return (x>0)-(x<0)
    for flat in itertools.product(*domains):
        x,y=flat[::2],flat[1::2];score=sum(sign(x[i]-x[j])*sign(y[i]-y[j]) for i,j in itertools.combinations(range(len(z)),2));options.append((score,flat))
    lo,a=min(options);hi,b=min(options,key=lambda x:(-x[0],x[1]));den=len(z)*(len(z)-1)//2
    return dict(completion_count=len(options),minimum_tau_a=str(F(lo,den)),maximum_tau_a=str(F(hi,den)),minimum_witness=wire(a[::2],a[1::2]),maximum_witness=wire(b[::2],b[1::2]))
def median(x):
    z=sorted(x);return F(z[(len(z)-1)//2]+z[len(z)//2],2)
def mom(d):
    m=[mean(x) for x in d['groups']];return dict(group_means=list(map(str,m)),median_of_means=str(median(m)))
def scales(d):
    x=d['samples'];n=len(x);pairs=sorted(abs(a-b) for a,b in itertools.combinations(x,2));h=n//2+1;k=h*(h-1)//2
    inner=sorted(sorted(abs(a-b) for b in x)[n//2] for a in x)
    return dict(pair_count=len(pairs),qn_order_ordinal_one_based=k,qn_raw=str(pairs[k-1]),sn_raw=str(inner[(n-1)//2]),shamos_raw=str(median(pairs)))
def determinant(a):
    n=len(a)
    return sum((-1)**sum(p[i]>p[j] for i in range(n) for j in range(i+1,n))*product(a[i][p[i]] for i in range(n)) for p in itertools.permutations(range(n)))
def product(x):
    r=1
    for v in x:r*=v
    return r
def mcd(d):
    p=d['points'];h=d['keep'];dim=len(p[0]);options=[]
    for ids in itertools.combinations(range(len(p)),h):
        q=[p[i] for i in ids];m=[mean(x) for x in zip(*q)]
        # Pairwise covariance identity independent of centering.
        c=[[F(sum((a[i]-b[i])*(a[j]-b[j]) for a,b in itertools.combinations(q,2)),h*(h-1)) for j in range(dim)] for i in range(dim)]
        options.append((determinant(c),ids,m,c))
    v,ids,m,c=min(options);return dict(kept_ordinals=list(ids),mean=list(map(str,m)),sample_covariance=[list(map(str,r)) for r in c],determinant=str(v),singular=v==0)
def lts(d):
    p=[(r['x'],r['y']) for r in d['pairs']];h=d['keep'];options=[]
    for ids in itertools.combinations(range(len(p)),h):
        x,y=zip(*(p[i] for i in ids));vx=ss(x);s=sum((a-mean(x))*(b-mean(y)) for a,b in zip(x,y))/vx if vx else F(0);a=mean(y)-s*mean(x)
        loss=ss(y)-s*s*vx;options.append((loss,ids,a,s,bool(vx)))
    v,ids,a,s,rank=min(options);return dict(kept_ordinals=list(ids),intercept=str(a),slope=str(s),trimmed_sse=str(v),subset_slope_identifiable=rank)
def seeds(d):
    p=[(r['x'],r['y']) for r in d['pairs']]
    for i,j in itertools.combinations(range(len(p)),2):
        if p[i][0]!=p[j][0]:
            b=F(p[j][1]-p[i][1],p[j][0]-p[i][0]);yield p,i,j,b
def quantile(d):
    tau=F(d['tau_numerator'],d['tau_denominator']);options=[]
    for p,i,j,b in seeds(d):
        a=p[i][1]-b*p[i][0];r=[y-a-b*x for x,y in p];loss=sum(max(tau*v,(tau-1)*v) for v in r);options.append((loss,i,j,a,b))
    v,i,j,a,b=min(options);return dict(intercept=str(a),slope=str(b),pinball_loss=str(v),seed_pair=[i,j])
def solve3(a,b):
    # Cramer rule via Leibniz determinants for independent Chebyshev LP oracle.
    det=determinant(a)
    if not det:return None
    return [F(determinant([[b[i] if j==k else a[i][j] for j in range(3)] for i in range(3)]),det) for k in range(3)]
def minimax(d):
    options=[]
    for p,i,j,b in seeds(d):
        residual=[y-b*x for x,y in p];a=F(max(residual)+min(residual),2);loss=max(abs(v-a) for v in residual);options.append((loss,i,j,a,b))
    v,i,j,a,b=min(options)
    # Verify optimum against all triple active signed residual constraints.
    if len(p)>=3:
        feasible=[]
        for ids in itertools.combinations(range(len(p)),3):
            for signs in itertools.product((-1,1),repeat=3):
                z=solve3([[1,p[k][0],s] for k,s in zip(ids,signs)],[p[k][1] for k in ids])
                if z and z[2]>=0 and all(abs(y-z[0]-z[1]*x)<=z[2] for x,y in p):feasible.append(z[2])
        if feasible:exact(v,min(feasible))
    return dict(intercept=str(a),slope=str(b),maximum_absolute_residual=str(v),slope_seed_pair=[i,j])
def consensus(d):
    options=[]
    for p,i,j,b in seeds(d):
        a=p[i][1]-b*p[i][0];r=[abs(y-a-b*x) for x,y in p];ids=[k for k,v in enumerate(r) if v<=d['tolerance']];options.append((-len(ids),sum(r[k] for k in ids),i,j,a,b,ids))
    n,v,i,j,a,b,ids=min(options);return dict(intercept=str(a),slope=str(b),inliers=ids,inlier_count=-n,inlier_absolute_residual_sum=str(v),seed_pair=[i,j])
def deletion(d):
    x=d['samples'];h=len(x)-d['delete_count'];options=[(var([x[i] for i in ids]),ids) for ids in itertools.combinations(range(len(x)),h)]
    lo,a=min(options);hi,b=min(options,key=lambda x:(-x[0],x[1]));return dict(subset_count=len(options),minimum_variance=str(lo),maximum_variance=str(hi),minimum_kept_ordinals=list(a),maximum_kept_ordinals=list(b))
ORACLE=dict(variance=variance,covariance=covariance,kendall=kendall,mom=mom,scales=scales,mcd=mcd,lts=lts,quantile=quantile,minimax=minimax,consensus=consensus,deletion=deletion)
def interval(a,b):return dict(lower=a,upper=b)
def pair(a,b,c,d):return dict(x_lower=a,x_upper=b,y_lower=c,y_upper=d)
def point(x,y):return dict(x=x,y=y)
def cases():
    rng=random.Random(80001);lo=-(1<<63);hi=(1<<63)-1
    for k in range(8):
        z=[(rng.randrange(-3,4),rng.randrange(-3,4)) for _ in range(4)]
        yield 'variance',dict(intervals=[interval(min(a,b),max(a,b)) for a,b in z])
        pairs=[pair(a,a+k%2,b,b+1) for a,b in z[:3]]
        yield 'covariance',dict(pairs=pairs)
        yield 'kendall',dict(pairs=pairs)
        yield 'mom',dict(groups=[[rng.randrange(-8,9) for _ in range(2+j)] for j in range(3+k%2)])
        x=[rng.randrange(-8,9) for _ in range(4+k%3)]
        yield 'scales',dict(samples=x)
        yield 'mcd',dict(points=[[rng.randrange(-3,4),rng.randrange(-3,4)] for _ in range(5)],keep=3+k%2)
        p=[point(i%3,rng.randrange(-8,9)) for i in range(6)]
        yield 'lts',dict(pairs=p,keep=3+k%2)
        yield 'quantile',dict(pairs=p,tau_numerator=k+1,tau_denominator=10)
        yield 'minimax',dict(pairs=p)
        yield 'consensus',dict(pairs=p,tolerance=k%3)
        yield 'deletion',dict(samples=x,delete_count=k%3)
    yield 'variance',dict(intervals=[interval(lo,hi),interval(0,0)])
    yield 'variance',dict(intervals=[interval(0,1),interval(4,5),interval(2,3)])
    yield 'covariance',dict(pairs=[pair(lo,hi,lo,hi),pair(0,0,0,0)])
    yield 'kendall',dict(pairs=[pair(lo,lo,hi,hi),pair(hi,hi,lo,lo)])
    yield 'mom',dict(groups=[[lo,hi],[hi]])
    yield 'scales',dict(samples=[lo,hi,lo,hi])
    yield 'mcd',dict(points=[[0,0],[0,0],[1,1],[2,2]],keep=3)
    yield 'lts',dict(pairs=[point(1,1),point(1,1),point(2,5)],keep=2)
    yield 'quantile',dict(pairs=[point(lo,lo),point(hi,hi)],tau_numerator=1,tau_denominator=2)
    yield 'minimax',dict(pairs=[point(0,0),point(1,1),point(2,0)])
    yield 'consensus',dict(pairs=[point(0,0),point(1,1),point(2,0)],tolerance=0)
    yield 'deletion',dict(samples=[5,5,5],delete_count=1)
BAD=[
 ('variance',dict(intervals=[interval(1,0),interval(0,1)])),
 ('covariance',dict(pairs=[pair(1,0,0,1),pair(0,1,0,1)])),
 ('kendall',dict(pairs=[pair(0,65536,0,0),pair(0,0,0,0)])),
 ('mom',dict(groups=[[]])),
 ('scales',dict(samples=[1])),
 ('mcd',dict(points=[[0,0],[1,1]],keep=2)),
 ('lts',dict(pairs=[point(0,0),point(1,0)],keep=1)),
 ('quantile',dict(pairs=[point(0,0),point(0,1)],tau_numerator=1,tau_denominator=2)),
 ('minimax',dict(pairs=[point(0,0),point(0,1)])),
 ('consensus',dict(pairs=[point(0,0),point(1,1)],tolerance=-1)),
 ('deletion',dict(samples=[1,2],delete_count=1)),
]
def fixture():
    d=json.loads((root/'input.json').read_bytes());e=json.loads((root/'expected.json').read_bytes())
    for key,_,ports in OPS:exact(ORACLE[key]({k:d[field(key,k)] for k in ports}),e[key])
    exact(e['variance']['minimum_variance'],'2')
    exact(e['variance']['maximum_variance'],'25/2')
    exact(e['minimax']['maximum_absolute_residual'],'1/2')
def run():
    fixture();positive=list(cases())
    for key,d in positive:ORACLE[key](d)
    if sys.argv[1:]==['--oracle-only']:print(f'PASS independent robust/uncertainty fixture and {len(positive)} case oracles; native not executed');return
    binary=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(binary.read_bytes()).hexdigest()==sys.argv[2]
    def cli(cmd,f,i,ok):
        p=subprocess.run([str(binary),cmd,str(f),'--input',str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
        if ok:assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr);return p.stdout
        assert p.returncode!=0 and not p.stdout,(p.returncode,p.stdout)
    a,b=[cli(cmd,root/f,root/'input.json',True) for cmd,f in [('run','formula.json'),('run-text','formula.loom')]];assert a==b;exact(json.loads(a),json.loads((root/'expected.json').read_bytes()))
    defs={k:(op,ps) for k,op,ps in OPS}
    with tempfile.TemporaryDirectory(prefix='atomloom-robust80-') as t:
        p=Path(t);j=p/'f.json';l=p/'f.loom';i=p/'input.json'
        def check(key,d,ok):
            op,ps=defs[key];j.write_text(json.dumps(dict(schema=1,name='robust_demo',inputs=ps,steps=[dict(id='answer',use=op+'@1.0.0',**{'with':{k:{'ref':'inputs.'+k} for k in ps}})],outputs={'answer':{'ref':'steps.answer'}})))
            l.write_text('loom 1; formula robust_demo; '+' '.join(f'input {k}: {v};' for k,v in ps.items())+' let answer = '+op+'@1.0.0('+','.join(k+'=$inputs.'+k for k in ps)+'); output answer=$steps.answer;')
            i.write_text(json.dumps(d));a,b=[cli(cmd,f,i,ok) for cmd,f in [('run',j),('run-text',l)]]
            if ok:assert a==b;exact(json.loads(a),dict(answer=ORACLE[key](d)))
        for key,d in positive:check(key,d,True)
        for key,d in BAD:check(key,d,False)
    print(f'PASS exact 11-op fixture, {len(positive)} dual-DSL positive and {len(BAD)} whole refusals')
if __name__=='__main__':run()
