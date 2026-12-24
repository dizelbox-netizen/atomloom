"""Independent finite time-series reference oracles."""
from pathlib import Path
from fractions import Fraction as F
from functools import lru_cache
import hashlib,itertools,json,random,subprocess,sys,tempfile
root=Path(__file__).resolve().parent
OPS=[
 ('dtw','metrics.banded_dynamic_time_warp_int',dict(left='array',right='array',radius='int64')),
 ('frechet','metrics.banded_discrete_frechet_int',dict(left='array',right='array',radius='int64')),
 ('recurrence','metrics.recurrence_quantification_int',dict(samples='array',tolerance='int64',theiler='int64',minimum_run='int64')),
 ('variance_ratio','metrics.overlapping_variance_ratio_profile_int',dict(increments='array',lags='array')),
 ('seasonal','metrics.classical_additive_seasonal_decomposition_int',dict(samples='array',period='int64')),
 ('segments','metrics.optimal_piecewise_constant_sse_int',dict(samples='array',segments='int64',minimum_size='int64')),
 ('ar','metrics.conditional_autoregression_ols_int',dict(samples='array',order='int64')),
 ('stability','math.audit_ar_strict_schur_stability_int',dict(coefficients='array',denominator='int64')),
 ('kalman','metrics.scalar_kalman_rts_smoothing_int',dict(samples='array',transition='object',process_variance='object',observation_variance='object',initial_mean='int64',initial_variance='object')),
 ('hp','metrics.hodrick_prescott_decomposition_int',dict(samples='array',lambda_='object')),
 ('dfa','metrics.detrended_fluctuation_squared_profile_int',dict(samples='array',scales='array')),
]
# Input port aliases only for the composed lab; hp's actual port is lambda.
OPS[-2]=(OPS[-2][0],OPS[-2][1],dict(samples='array',**{'lambda':'object'}))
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
def ratio(x):return F(x['numerator'],x['denominator'])
def align(d,frechet=False):
    x,y,r=d['left'],d['right'],d['radius']
    @lru_cache(None)
    def prefix(i,j):
        if i<0 or j<0 or abs(i-j)>r:return None
        v=(x[i]-y[j])**2
        if i==j==0:return v,[(0,0)]
        options=[]
        for a,b in ((i-1,j-1),(i-1,j),(i,j-1)):
            p=prefix(a,b)
            if p:options.append((max(p[0],v) if frechet else p[0]+v,p[1]+[(i,j)]))
        return min(options,key=lambda z:z[0]) if options else None
    cost,path=prefix(len(x)-1,len(y)-1)
    # Independent exhaustive path enumeration checks the optimal objective on tiny input.
    def paths(i,j,values):
        if i>=len(x) or j>=len(y) or abs(i-j)>r:return
        values=values+[(x[i]-y[j])**2]
        if i==len(x)-1 and j==len(y)-1:yield max(values) if frechet else sum(values);return
        for di,dj in ((1,1),(1,0),(0,1)):yield from paths(i+di,j+dj,values)
    if max(len(x),len(y))<=6:exact(cost,min(paths(0,0,[])))
    return dict(cost_squared=str(cost),path=[dict(left_ordinal=i,right_ordinal=j) for i,j in path])
def recurrence(d):
    x,t,h,k=d['samples'],d['tolerance'],d['theiler'],d['minimum_run'];n=len(x)
    eligible={(i,j) for i,j in itertools.product(range(n),repeat=2) if abs(i-j)>h}
    rec={(i,j) for i,j in eligible if abs(x[i]-x[j])<=t}
    diag=set();vert=set()
    # Union cells in every length-k recurrent window (equivalent to maximal runs).
    for i,j in rec:
        q={(i+a,j+a) for a in range(k)}
        if q<=rec:diag|=q
        q={(i+a,j) for a in range(k)}
        if q<=rec:vert|=q
    return dict(eligible_cells=len(eligible),recurrence_cells=len(rec),diagonal_run_cells=len(diag),vertical_run_cells=len(vert),recurrence_rate=str(F(len(rec),len(eligible))),determinism=str(F(len(diag),len(rec))) if rec else None,laminarity=str(F(len(vert),len(rec))) if rec else None)
def vr(d):
    x=d['increments'];m=mean(x);v=mean([(a-m)**2 for a in x]);out=[]
    for k in d['lags']:
        sums=[sum(x[i:i+k]) for i in range(len(x)-k+1)];ratio_=mean([(s-k*m)**2 for s in sums])/(k*v)
        out.append(dict(lag=k,window_count=len(sums),variance_ratio=str(ratio_)))
    return out
def seasonal(d):
    x,p=d['samples'],d['period'];n=len(x);h=p//2;ma=[mean(x[i:i+p]) for i in range(n-p+1)]
    trend={i:(ma[i-h] if p%2 else (ma[i-h]+ma[i-h+1])/2) for i in range(h,n-h)}
    phase=[mean([x[i]-v for i,v in trend.items() if i%p==j]) for j in range(p)];seas=[v-mean(phase) for v in phase]
    return [dict(ordinal=i,trend=str(trend[i]) if i in trend else None,seasonal=str(seas[i%p]),remainder=str(v-trend[i]-seas[i%p]) if i in trend else None) for i,v in enumerate(x)]
def segments(d):
    x,k,m=d['samples'],d['segments'],d['minimum_size'];n=len(x);options=[]
    for cuts in itertools.combinations(range(1,n),k-1):
        ends=(0,)+cuts+(n,)
        if any(b-a<m for a,b in zip(ends,ends[1:])):continue
        rows=[dict(start=a,end=b,mean=str(mean(x[a:b])),sse=str(ss(x[a:b]))) for a,b in zip(ends,ends[1:])]
        options.append((sum(F(r['sse']) for r in rows),cuts,rows))
    v,_,r=min(options);return dict(total_sse=str(v),segments=r)
def solve(a,b):
    # Independent Gaussian elimination with forward elimination/back substitution.
    n=len(b);z=[[F(v) for v in r]+[F(y)] for r,y in zip(a,b)]
    for k in range(n):
        i=next((i for i in range(k,n) if z[i][k]),None)
        assert i is not None
        z[k],z[i]=z[i],z[k]
        for j in range(k+1,n):
            m=z[j][k]/z[k][k];z[j]=[u-m*v for u,v in zip(z[j],z[k])]
    x=[F(0)]*n
    for i in reversed(range(n)):x[i]=(z[i][-1]-sum(z[i][j]*x[j] for j in range(i+1,n)))/z[i][i]
    return x
def ar(d):
    x,p=d['samples'],d['order'];rows=[[1]+[x[t-j] for j in range(1,p+1)] for t in range(p,len(x))];y=x[p:];cols=list(zip(*rows));beta=solve([[sum(a*b for a,b in zip(u,v)) for v in cols] for u in cols],[sum(a*b for a,b in zip(u,y)) for u in cols])
    errors=[v-sum(a*b for a,b in zip(r,beta)) for r,v in zip(rows,y)]
    assert all(sum(a*b for a,b in zip(c,errors))==0 for c in cols)
    return dict(coefficients_intercept_first=[str(v) for v in beta],residual_sse=str(sum(v*v for v in errors)),observation_count=len(y))
def stability(d):
    # Reflection recursion on normalized rational coefficient vector.
    a=[-F(v,d['denominator']) for v in d['coefficients']]
    while a:
        n=len(a);last=a[-1]
        if abs(last)>=1:return dict(strictly_stable=False,failing_degree=n)
        a=[(a[i]-last*a[n-2-i])/(1-last*last) for i in range(n-1)]
    return dict(strictly_stable=True,failing_degree=None)
def kalman(d):
    x=d['samples'];a,q,r,p=map(ratio,[d['transition'],d['process_variance'],d['observation_variance'],d['initial_variance']]);m=F(d['initial_mean'])
    # Independent batch conditional Gaussian moments via full covariance,
    # each prefix gives the filter; all observations give smoother.
    n=len(x);prior_mean=[a**i*m for i in range(n)]
    cov=[[a**(i+j)*p+sum(a**(i-k+j-k)*q for k in range(1,min(i,j)+1)) for j in range(n)] for i in range(n)]
    def cond(i,count):
        a_=[[cov[j][k]+(r if j==k else 0) for k in range(count)] for j in range(count)]
        z=solve(a_,[cov[i][j] for j in range(count)]) if count else []
        return prior_mean[i]+sum(z[j]*(x[j]-prior_mean[j]) for j in range(count)),cov[i][i]-sum(z[j]*cov[i][j] for j in range(count))
    out=[]
    for i in range(n):
        pm,pv=cond(i,i);fm,fv=cond(i,i+1);sm,sv=cond(i,n)
        out.append(dict(ordinal=i,prior_mean=str(pm),prior_variance=str(pv),filtered_mean=str(fm),filtered_variance=str(fv),smoothed_mean=str(sm),smoothed_variance=str(sv)))
    return out
def hp(d):
    x=d['samples'];n=len(x);lam=ratio(d['lambda']);rows=[[int(j==i)-2*int(j==i+1)+int(j==i+2) for j in range(n)] for i in range(n-2)];cols=list(zip(*rows));a=[[F(i==j)+lam*sum(u*v for u,v in zip(cols[i],cols[j])) for j in range(n)] for i in range(n)]
    t=solve(a,x);assert all(sum(u*v for u,v in zip(row,t))==w for row,w in zip(a,x))
    return [dict(ordinal=i,trend=str(v),cycle=str(x[i]-v)) for i,v in enumerate(t)]
def dfa(d):
    x=d['samples'];mu=mean(x);p=[sum(v-mu for v in x[:i+1]) for i in range(len(x))];out=[]
    for k in d['scales']:
        blocks=len(x)//k;den=ss(list(range(k)));s=F(0)
        for i in range(blocks):
            y=p[i*k:(i+1)*k];cov=sum((j-mean(list(range(k))))*(v-mean(y)) for j,v in enumerate(y));s+=ss(y)-cov**2/den
        out.append(dict(scale=k,blocks=blocks,covered=blocks*k,fluctuation_squared=str(s/(blocks*k))))
    return out
ORACLE=dict(dtw=align,frechet=lambda d:align(d,True),recurrence=recurrence,variance_ratio=vr,seasonal=seasonal,segments=segments,ar=ar,stability=stability,kalman=kalman,hp=hp,dfa=dfa)
def rat(n,d=1):return dict(numerator=n,denominator=d)
def cases():
    rng=random.Random(68031);hi=(1<<63)-1;lo=-(1<<63)
    for k in range(8):
        x=[rng.randrange(-8,9) for _ in range(4+k%3)];y=[rng.randrange(-8,9) for _ in range(3+k%3)]
        for key in ('dtw','frechet'):yield key,dict(left=x,right=y,radius=1+k%3)
        yield 'recurrence',dict(samples=x,tolerance=k%3,theiler=k%2,minimum_run=2)
        z=x+[rng.randrange(-8,9),rng.randrange(-8,9)];z[0]=min(z)-1
        yield 'variance_ratio',dict(increments=z,lags=[2,3])
        p=2+k%3;yield 'seasonal',dict(samples=[rng.randrange(-8,9) for _ in range(3*p)],period=p)
        yield 'segments',dict(samples=z,segments=3,minimum_size=1+k%2)
        # Quadratic increment forced by fixed irregular first values avoids singular lag design.
        arx=[0,1,4,2,-1,5]+[rng.randrange(-8,9) for _ in range(4)]
        yield 'ar',dict(samples=arx,order=1+k%2)
        yield 'stability',dict(coefficients=[rng.randrange(-5,6),rng.randrange(-5,6)],denominator=4)
        yield 'kalman',dict(samples=x,transition=rat((-1 if k%2 else 1)*(k+1),4),process_variance=rat(k%3,2),observation_variance=rat(3,2),initial_mean=-1,initial_variance=rat(2))
        yield 'hp',dict(samples=x,**{'lambda':rat(k,3)})
        yield 'dfa',dict(samples=z+z,scales=[3,4])
    for key in ('dtw','frechet'):yield key,dict(left=[lo,hi],right=[hi,lo],radius=1)
    yield 'segments',dict(samples=[5,5,5,5],segments=2,minimum_size=1)
    yield 'variance_ratio',dict(increments=[lo,hi,lo],lags=[2])
    yield 'recurrence',dict(samples=[0,1,2,3],tolerance=0,theiler=0,minimum_run=2)
    yield 'stability',dict(coefficients=[1],denominator=1)
    # Polynomial roots 1/2, -1/2, 1/3 -> z³-(1/3)z²-(1/4)z+1/12.
    yield 'stability',dict(coefficients=[4,3,-1],denominator=12)
    # z²+1 has unit-circle roots.
    yield 'stability',dict(coefficients=[0,-1],denominator=1)
    yield 'kalman',dict(samples=[lo,hi],transition=rat(0),process_variance=rat(2),observation_variance=rat(1),initial_mean=0,initial_variance=rat(1))
    yield 'hp',dict(samples=[lo,0,hi],**{'lambda':rat(0)})
    yield 'dfa',dict(samples=[4]*6,scales=[3])
BAD=[
 ('dtw',dict(left=[0],right=[0,1],radius=0)),
 ('frechet',dict(left=[0],right=[0,1],radius=0)),
 ('recurrence',dict(samples=[0,1],tolerance=0,theiler=1,minimum_run=2)),
 ('variance_ratio',dict(increments=[1,1,1],lags=[2])),
 ('seasonal',dict(samples=[1]*7,period=2)),
 ('segments',dict(samples=[1,2],segments=2,minimum_size=2)),
 ('ar',dict(samples=[1]*6,order=1)),
 ('stability',dict(coefficients=[1],denominator=0)),
 ('kalman',dict(samples=[1],transition=rat(0),process_variance=rat(0),observation_variance=rat(1),initial_mean=0,initial_variance=rat(1))),
 ('hp',dict(samples=[1,2,3],**{'lambda':rat(-1)})),
 ('dfa',dict(samples=[1]*6,scales=[4])),
]
def fixture():
    d=json.loads((root/'input.json').read_bytes());e=json.loads((root/'expected.json').read_bytes())
    for key,_,ports in OPS:exact(ORACLE[key]({k:d[field(key,k)] for k in ports}),e[key])
    exact(e['dtw']['cost_squared'],'1');exact(e['frechet']['cost_squared'],'1')
    # Characteristic roots 1/2, -1/2, 1/3 are known exactly.
    exact(e['stability']['strictly_stable'],True)
    exact(stability(dict(coefficients=[0,-1],denominator=1))['strictly_stable'],False)
    exact(e['ar']['coefficients_intercept_first'],['1','2'])
def field(key,k):
    if k=='samples':
        return {'seasonal':'seasonal_samples','ar':'ar_samples','kalman':'kalman_samples','hp':'hp_samples','dfa':'dfa_samples'}.get(key,k)
    return k
def run():
    fixture();positive=list(cases())
    for key,d in positive:
        result=ORACLE[key](d)
        if key=='stability' and len(d['coefficients'])==2:
            a,b=[F(v,d['denominator']) for v in d['coefficients']]
            # Independent second-order Jury inequalities for z²−az−b.
            exact(result['strictly_stable'],abs(b)<1 and 1-a-b>0 and 1+a-b>0)
    if sys.argv[1:]==['--oracle-only']:print(f'PASS independent time-series fixture and {len(positive)} case oracles; native not executed');return
    binary=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(binary.read_bytes()).hexdigest()==sys.argv[2]
    def cli(cmd,f,i,ok):
        p=subprocess.run([str(binary),cmd,str(f),'--input',str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
        if ok:assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr);return p.stdout
        assert p.returncode!=0 and not p.stdout,(p.returncode,p.stdout)
    a,b=[cli(cmd,root/f,root/'input.json',True) for cmd,f in [('run', 'formula.json'),('run-text','formula.loom')]];assert a==b;exact(json.loads(a),json.loads((root/'expected.json').read_bytes()))
    defs={k:(op,ps) for k,op,ps in OPS}
    with tempfile.TemporaryDirectory(prefix='atomloom-timeseries68-') as t:
        p=Path(t);j=p/'f.json';l=p/'f.loom';i=p/'input.json'
        def check(key,d,ok):
            op,ps=defs[key];j.write_text(json.dumps(dict(schema=1,name='series_demo',inputs=ps,steps=[dict(id='answer',use=op+'@1.0.0',**{'with':{k:{'ref':'inputs.'+k} for k in ps}})],outputs={'answer':{'ref':'steps.answer'}})))
            l.write_text('loom 1; formula series_demo; '+' '.join(f'input {k}: {v};' for k,v in ps.items())+' let answer = '+op+'@1.0.0('+','.join(k+'=$inputs.'+k for k in ps)+'); output answer=$steps.answer;')
            i.write_text(json.dumps(d));a,b=[cli(cmd,f,i,ok) for cmd,f in [('run',j),('run-text',l)]]
            if ok:assert a==b;exact(json.loads(a),dict(answer=ORACLE[key](d)))
        for key,d in positive:check(key,d,True)
        for key,d in BAD:check(key,d,False)
    print(f'PASS exact 11-op fixture, {len(positive)} dual-DSL positive and {len(BAD)} whole refusals')
if __name__=='__main__':run()
