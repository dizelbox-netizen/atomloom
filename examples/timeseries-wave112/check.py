"""Independent finite exact time-series references; no actual data or model claims."""
from pathlib import Path
from fractions import Fraction as F
from itertools import permutations,product
from statistics import median
import json,sys,tempfile,hashlib,subprocess,random
ROOT=Path(__file__).resolve().parent
OPS=[
 ('quad','metrics.masked_local_quadratic_derivatives_int',dict(samples='array',centers='array',radius='int64'),'t112Quadratic'),
 ('season','metrics.training_phase_median_holdout_int',dict(samples='array',period='int64',split='int64'),'t112Season'),
 ('holt','metrics.missing_aware_holt_replay_int',dict(samples='array',initial_level='int64',initial_trend='int64',alpha='int64',beta='int64',scale='int64'),'t112Holt'),
 ('ar','metrics.fixed_recursive_ar_holdout_int',dict(samples='array',split='int64',intercept='int64',coefficients='array',scale='int64'),'t112AR'),
 ('nested','metrics.nested_lag_regression_holdout_int',dict(target='array',predictor='array',order='int64',split='int64'),'t112Nested'),
 ('hinge','metrics.training_continuous_hinge_holdout_int',dict(samples='array',breakpoints='array',split='int64'),'t112Hinge'),
 ('analog','metrics.training_analog_successor_int',dict(samples='array',pattern='array',split='int64',neighbors='int64'),'t112Analog'),
 ('tv','metrics.masked_grid_total_variation_l1_int',dict(samples='array',levels='array',penalty='int64'),'t112TV'),
 ('held','metrics.overlapping_held_interval_covariance_int',dict(left='records',right='records'),'t112Held'),
 ('clip','metrics.causal_clipped_innovation_replay_int',dict(samples='array',initial='int64',clip='int64',gain='int64',scale='int64'),'t112Clip'),
 ('bridge','metrics.bounded_increment_missing_bridge_int',dict(samples='array',increment='int64'),'t112Bridge')]
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys()
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def w(x):return None if x is None else str(x)
def wire(x):return list(map(w,x))
def det(m):
    n=len(m);z=0
    for p in permutations(range(n)):
        a=(-1)**sum(p[i]>p[j] for i in range(n) for j in range(i+1,n))
        for i,k in enumerate(p):a*=m[i][k]
        z+=a
    return z
def fit(x,y,p):
    # Cramer's rule over exact integer Gram, independent from Go pivot elimination.
    if len(y)<p:return None
    a=[[sum(r[i]*r[j] for r in x) for j in range(p)] for i in range(p)]
    b=[sum(r[i]*v for r,v in zip(x,y)) for i in range(p)]
    d=det(a)
    if not d:return None
    return [F(det([[b[i] if j==k else a[i][j] for j in range(p)] for i in range(p)]),d) for k in range(p)]
def dot(x,b):return sum(a*c for a,c in zip(x,b))
def sse(x,y,b):return sum((a-dot(r,b))**2 for r,a in zip(x,y))
def quad(d):
    s=d['samples'];rows=[]
    for c in d['centers']:
        pairs=[(i-c,v) for i,v in enumerate(s) if v is not None and abs(i-c)<=d['radius']]
        b=fit([[1,i,i*i] for i,v in pairs],[v for i,v in pairs],3)
        rows.append(dict(center=c,observations=len(pairs),level=w(b[0] if b else None),slope=w(b[1] if b else None),curvature=w(2*b[2] if b else None)))
    return dict(rows=rows)
def season(d):
    s=d['samples'];sp=d['split'];p=d['period'];g=[[F(v) for i,v in enumerate(s[:sp]) if i%p==k and v is not None] for k in range(p)]
    m=[median(z) if z else None for z in g];rows=[];errs=[]
    for i in range(sp,len(s)):
        v=s[i];b=m[i%p];a=abs(v-b) if v is not None and b is not None else None
        if a is not None:errs.append(a)
        rows.append(dict(index=i,baseline=w(b),actual=w(v),absolute_error=w(a)))
    return dict(phase_medians=wire(m),training_counts=list(map(len,g)),holdout=rows,scored=len(errs),mae=w(sum(errs)/len(errs) if errs else None))
def holt(d):
    l=F(d['initial_level']);t=F(d['initial_trend']);a=F(d['alpha'],d['scale']);b=F(d['beta'],d['scale']);out=[]
    for i,x in enumerate(d['samples']):
        pred=l+t;r=None if x is None else x-pred
        next=pred if x is None else a*x+(1-a)*pred
        t=t if x is None else b*(next-l)+(1-b)*t;l=next
        out.append(dict(index=i,prior=w(pred),residual=w(r),level=w(l),trend=w(t)))
    return dict(rows=out)
def ar(d):
    s=d['samples'];sp=d['split'];k=d['coefficients'];sc=d['scale'];memo={i:F(v) for i,v in enumerate(s[:sp]) if v is not None}
    # Recursive lag expression memoized by index, never actual holdout value.
    def predict(i):
        if i not in memo:memo[i]=(d['intercept']+sum(b*predict(i-j-1) for j,b in enumerate(k)))/sc
        return memo[i]
    return dict(rows=[dict(index=i,prediction=w(predict(i)),residual=w(None if s[i] is None else s[i]-predict(i))) for i in range(sp,len(s))])
def nested(d):
    s=d['target'];p=d['predictor'];o=d['order'];sp=d['split'];allrows=[]
    for i in range(o,len(s)):
        a=list(reversed(s[i-o:i]));b=list(reversed(p[i-o:i]));v=s[i]
        if v is not None and None not in a+b:allrows.append((i,[1]+a,[1]+a+b,v))
    tr=[z for z in allrows if z[0]<sp];ho=[z for z in allrows if z[0]>=sp]
    def model(j):
        x=[z[j] for z in tr];y=[z[3] for z in tr];b=fit(x,y,len(x[0]));assert b is not None
        return wire(b),str(sse(x,y,b)),w(sse([z[j] for z in ho],[z[3] for z in ho],b) if ho else None)
    u,us,uh=model(1);v,vs,vh=model(2)
    return dict(training_indices=[z[0] for z in tr],holdout_indices=[z[0] for z in ho],restricted=u,augmented=v,training_restricted_sse=us,training_augmented_sse=vs,holdout_restricted_sse=uh,holdout_augmented_sse=vh)
def hinge(d):
    s=d['samples'];sp=d['split'];c=[]
    def x(i,k):return [1,i,max(0,i-k)]
    for k in d['breakpoints']:
        xx=[x(i,k) for i,v in enumerate(s[:sp]) if v is not None];yy=[v for v in s[:sp] if v is not None];b=fit(xx,yy,3)
        if b is not None:c.append((sse(xx,yy,b),k,b))
    cost,k,b=min(c,key=lambda z:(z[0],z[1]))
    return dict(breakpoint=k,coefficients=wire(b),training_sse=w(cost),holdout=[dict(index=i,prediction=w(dot(x(i,k),b)),residual=w(None if s[i] is None else s[i]-dot(x(i,k),b))) for i in range(sp,len(s))])
def analog(d):
    s=d['samples'];p=d['pattern'];a=[]
    for i in range(d['split']-len(p)):
        window=s[i:i+len(p)+1]
        if None not in window:a.append((sum((x-y)**2 for x,y in zip(window,p)),i,window[-1]))
    a.sort();z=a[:d['neighbors']]
    return dict(eligible=len(a),neighbors=[dict(start=i,distance_squared=str(x),successor=str(v)) for x,i,v in z],mean_successor=w(F(sum(v for _,_,v in z),len(z)) if z else None))
def tv(d):
    s=d['samples'];p=d['penalty'];L=d['levels']
    def objective(path):return sum(abs(x-v) for x,v in zip(s,path) if x is not None)+p*sum(abs(x-y) for x,y in zip(path,path[1:]))
    a,z=min((objective(path),path) for path in product(L,repeat=len(s)))
    return dict(objective=a,levels=list(z))
def held(d):
    def expand(a):return {t:x['value'] for x in a for t in range(x['start'],x['end'])}
    a=expand(d['left']);b=expand(d['right']);k=set(a)&set(b);n=len(k)
    if not n:return dict(overlap_ticks=0,left_mean=None,right_mean=None,covariance=None)
    x=F(sum(a[i] for i in k),n);y=F(sum(b[i] for i in k),n)
    return dict(overlap_ticks=n,left_mean=w(x),right_mean=w(y),covariance=w(sum((a[i]-x)*(b[i]-y) for i in k)/n))
def clip(d):
    m=F(d['initial']);out=[];count=0;g=F(d['gain'],d['scale']);c=d['clip']
    for i,x in enumerate(d['samples']):
        prior=m;r=None if x is None else x-prior;z=None if r is None else max(-c,min(c,r));flag=r!=z;count+=flag
        if z is not None:m=prior+g*z
        out.append(dict(index=i,prior=w(prior),residual=w(r),used=w(z),clipped=flag,center=w(m)))
    return dict(clipped_count=count,rows=out)
def bridge(d):
    s=d['samples'];inc=d['increment'];known=[(i,v) for i,v in enumerate(s) if v is not None]
    if not known:return dict(rows=[dict(index=i,lower=None,upper=None) for i in range(len(s))])
    # Independently enumerate feasible integer walks around known support for small fixture.
    low=min(v for _,v in known)-inc*len(s);high=max(v for _,v in known)+inc*len(s)
    choices=[{v} if v is not None else set(range(low,high+1)) for v in s]
    front=[choices[0]]
    for c in choices[1:]:front.append({v for v in c if any(abs(v-u)<=inc for u in front[-1])})
    back=[choices[-1]]
    for c in reversed(choices[:-1]):back.append({v for v in c if any(abs(v-u)<=inc for u in back[-1])})
    return dict(rows=[dict(index=i,lower=min(a&b),upper=max(a&b)) for i,(a,b) in enumerate(zip(front,reversed(back)))])
FNS=[quad,season,holt,ar,nested,hinge,analog,tv,held,clip,bridge]
def iv(a,b,v):return dict(start=a,end=b,value=v)
FIX=[
 dict(samples=[1,4,None,16,25],centers=[0,2,4],radius=2),
 dict(samples=[1,10,3,None,5,20,None,30],period=2,split=5),
 dict(samples=[3,None,7,1],initial_level=0,initial_trend=1,alpha=1,beta=1,scale=2),
 dict(samples=[2,4,None,12,20],split=2,intercept=0,coefficients=[2],scale=1),
 dict(target=[0,2,1,4,0,3,1,None,3],predictor=[1,0,2,1,3,0,2,1,2],order=1,split=6),
 dict(samples=[0,1,2,5,8,None,14,17],breakpoints=[1,2,3],split=5),
 dict(samples=[1,2,4,1,2,8,None,99,100],pattern=[1,2],split=7,neighbors=2),
 dict(samples=[0,None,3,3],levels=[0,1,3],penalty=1),
 dict(left=[iv(0,3,1),iv(4,6,3)],right=[iv(1,2,2),iv(2,5,4)]),
 dict(samples=[8,None,-7,2],initial=0,clip=2,gain=1,scale=2),
 dict(samples=[None,0,None,None,3,None],increment=2)]
def generated():
    r=random.Random(112)
    for j in range(10):
        s=[r.choice([None,-2,-1,0,1,2]) for _ in range(6)]
        yield 0,dict(samples=s,centers=[0,2,5],radius=j%3+1)
        yield 1,dict(samples=s,period=j%4+1,split=j%5+1)
        yield 2,dict(samples=s,initial_level=0,initial_trend=1,alpha=j%3,beta=(j+1)%3,scale=2)
        yield 3,dict(samples=[0,1]+s[2:],split=2,intercept=j%3,coefficients=[j%3-1,1],scale=2)
        # Always retain full-rank training core; vary holdout observations independently.
        yield 4,dict(FIX[4],target=FIX[4]['target'][:6]+s[:3],predictor=FIX[4]['predictor'][:6]+s[3:])
        yield 5,dict(FIX[5],samples=FIX[5]['samples'][:5]+s[:3],breakpoints=[1,2,3])
        yield 6,dict(samples=s,pattern=[0],split=5,neighbors=j%3+1)
        yield 7,dict(samples=s[:4],levels=[-2,0,2],penalty=j%3)
        yield 8,dict(left=[iv(0,2,j%3),iv(3,5,2)],right=[iv(j%3,3,1),iv(4,6,j%4)])
        yield 9,dict(samples=s,initial=j%3,clip=j%3,gain=(j+1)%3,scale=2)
        yield 10,dict(samples=[None,0,None,j%3,None],increment=2)
    yield 0,dict(samples=[None,None,3],centers=[1],radius=1)
    yield 1,dict(samples=[None,1,2],period=3,split=1)
    yield 6,dict(samples=[None,None,9],pattern=[1],split=2,neighbors=2)
    yield 7,dict(samples=[None,None],levels=[-2,0,2],penalty=0)
    yield 10,dict(samples=[None,None],increment=0)
def refusals():
    c=[dict(centers=[5]),dict(split=0),dict(scale=0),dict(samples=[2,None,None]),dict(target=[1]*9),dict(breakpoints=[2,2]),dict(pattern=[None]),dict(levels=[0,0]),dict(left=[iv(0,3,1),iv(2,4,2)]),dict(clip=-1),dict(samples=[0,None,7],increment=2)]
    return [(i,dict(FIX[i],**z)) for i,z in enumerate(c)]
def main():
    inp=json.loads((ROOT/'input.json').read_text());expected=json.loads((ROOT/'expected.json').read_text())
    exact(inp,{n+'_'+k:v for (n,_,_,_),d in zip(OPS,FIX) for k,v in d.items()})
    for i,(n,_,_,_) in enumerate(OPS):exact(FNS[i](FIX[i]),expected[n])
    assert expected['quad']['rows'][1]['slope']=='6'
    assert expected['season']['phase_medians']==['3','10']
    assert expected['holt']['rows'][1]['residual'] is None
    assert expected['ar']['rows'][2]['prediction']=='32'
    assert expected['hinge']['breakpoint']==2 and expected['hinge']['training_sse']=='0'
    assert expected['analog']['mean_successor']=='6'
    assert expected['tv']['objective']==3
    assert expected['held']['overlap_ticks']==3
    assert expected['bridge']['rows'][2]['lower']==-1 and expected['bridge']['rows'][2]['upper']==2
    refs=[(i,d,FNS[i](d)) for i,d in generated()];assert len(refs)==115
    print('Independent finite time-series references: 11 fixture +',len(refs),'generated; 11 native refusal fixtures prepared')
    if sys.argv[1:]==['--oracle-only']:return
    cli=Path(sys.argv[1]).resolve();assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30)
    with tempfile.TemporaryDirectory(prefix='timeseries112-proof-') as td:
        td=Path(td);i=td/'input.json';j=td/'formula.json';l=td/'formula.loom'
        a=call('run-text',ROOT/'formula.loom','--input',ROOT/'input.json');b=call('run',ROOT/'formula.json','--input',ROOT/'input.json')
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a,b);exact(json.loads(a.stdout),expected)
        for ix,d,w,bad in [(ix,d,w,False) for ix,d,w in refs]+[(ix,d,None,True) for ix,d in refusals()]:
            n,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='timeseries112_'+n,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
            l.write_text('loom 1; formula timeseries112_'+n+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
            a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
            if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
            else:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
    print('Native dual DSL PASS')
if __name__=='__main__':main()
