"""Independent spatial-statistic oracles; exact Fraction, no external data."""
from pathlib import Path
from fractions import Fraction as F
import hashlib,itertools,json,random,subprocess,sys,tempfile
root=Path(__file__).resolve().parent
OPS=[
 ('local','metrics.local_moran_contributions_int',dict(values='array',edges='records')),
 ('geary','metrics.geary_spatial_autocorrelation_int',dict(values='array',edges='records')),
 ('join_counts','metrics.spatial_binary_join_counts_int',dict(labels='array',edges='records')),
 ('quadrat','metrics.rectangular_quadrat_dispersion_int',dict(points='records',rectangle='object',columns='int64',rows='int64')),
 ('ripley','metrics.ripley_translation_k_int',dict(points='records',rectangle='object',upper_squared='array')),
 ('idw','metrics.planar_inverse_square_interpolation_int',dict(stations='records',queries='records')),
 ('mantel','metrics.mantel_label_permutation_exact_int',dict(left='array',right='array')),
 ('directional','metrics.directional_spatial_semivariogram_int',dict(points='records',upper_squared='array',direction='object',tan_numerator='int64',tan_denominator='int64')),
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
def mean(x):return F(sum(x),len(x))
def sign(x):return (x>0)-(x<0)
def matrix_edges(d,n):
    w=[[0]*n for _ in range(n)]
    for e in d['edges']:w[e['from']][e['to']]=w[e['to']][e['from']]=e['weight']
    return w
def local(d):
    z=[v-mean(d['values']) for v in d['values']];w=matrix_edges(d,len(z));m2=mean([x*x for x in z]);out=[]
    assert m2
    for i,v in enumerate(z):
        lag=sum(a*b for a,b in zip(w[i],z))
        out.append(dict(ordinal=i,centered=str(v),weighted_lag=str(lag),weight_sum=str(sum(w[i])),local_moran=str(v*lag/m2)))
    return out
def geary(d):
    x=d['values'];n=len(x);w=matrix_edges(d,n);weights=sum(map(sum,w));ss=sum((v-mean(x))**2 for v in x)
    numerator=sum(w[i][j]*(x[i]-x[j])**2 for i in range(n) for j in range(n))
    return dict(geary_c=str(F(n-1,2*weights)*numerator/ss),undirected_weight_sum=str(weights//2))
def join_counts(d):
    x=d['labels'];w=matrix_edges(d,len(x));out={}
    for name,c in [('zero_zero',0),('mixed',1),('one_one',2)]:
        vals=[w[i][j] for i,j in itertools.combinations(range(len(x)),2) if w[i][j] and x[i]+x[j]==c]
        out[name+'_count']=len(vals);out[name+'_weight']=str(sum(vals))
    return out
def rectangle(d):r=d['rectangle'];return r['xmin'],r['ymin'],r['xmax'],r['ymax']
def quadrat(d):
    l,b,r,t=rectangle(d);c,n=d['columns'],d['rows'];out=[]
    # Independent cell-by-cell interval membership with Fraction boundaries.
    for j,i in itertools.product(range(n),range(c)):
        a,h=F(l)+F((r-l)*i,c),F(b)+F((t-b)*j,n)
        out.append(sum(a<=p['x']<a+F(r-l,c) and h<=p['y']<h+F(t-b,n) for p in d['points']))
    assert sum(out)==len(d['points'])
    mu=mean(out);q=sum((v-mu)**2/mu for v in out)
    return dict(counts_row_major=out,pearson_dispersion=str(q),variance_to_mean=str(q/(len(out)-1)))
def dist(a,b):return (a['x']-b['x'])**2+(a['y']-b['y'])**2
def ripley(d):
    l,b,r,t=rectangle(d);w,h=r-l,t-b;area=w*h;n=len(d['points']);out=[]
    for cutoff in d['upper_squared']:
        pairs=[(p,q) for i,p in enumerate(d['points']) for j,q in enumerate(d['points']) if i!=j and dist(p,q)<=cutoff]
        # Explicit intersection W∩(W+displacement), not overlap shortcut.
        overlaps=[]
        for p,q in pairs:
            dx,dy=p['x']-q['x'],p['y']-q['y']
            overlap=(min(r,r+dx)-max(l,l+dx))*(min(t,t+dy)-max(b,b+dy))
            overlaps.append(overlap)
        k=F(area*area,n*(n-1))*sum((F(1,x) for x in overlaps),F(0))
        out.append(dict(upper_squared=cutoff,ordered_pair_count=len(pairs),translation_k=str(k)))
    return out
def idw(d):
    out=[]
    for i,q in enumerate(d['queries']):
        ds=[dist(q,s) for s in d['stations']]
        if 0 in ds:j=ds.index(0);v=F(d['stations'][j]['value'])
        else:
            j=None
            # Normalize by common product of integer squared distances.
            weights=[product(ds[:k]+ds[k+1:]) for k in range(len(ds))]
            v=F(sum(w*s['value'] for w,s in zip(weights,d['stations'])),sum(weights))
        out.append(dict(ordinal=i,prediction=str(v),coincident_station=j))
    return out
def product(x):
    r=1
    for v in x:r*=v
    return r
def mantel(d):
    a,b=d['left'],d['right'];n=len(a);pairs=list(itertools.combinations(range(n),2));x=[a[i][j] for i,j in pairs]
    y=[b[i][j] for i,j in pairs];cx=[v-mean(x) for v in x];cy=[v-mean(y) for v in y]
    observed=sum(u*v for u,v in zip(cx,cy));den=sum(v*v for v in cx)*sum(v*v for v in cy);assert den
    tail=total=0
    for p in itertools.permutations(range(n)):
        z=[b[p[i]][p[j]] for i,j in pairs];score=sum((u-mean(x))*(v-mean(z)) for u,v in zip(x,z));total+=1;tail+=abs(score)>=abs(observed)
    return dict(correlation_squared=str(observed**2/den),correlation_sign=sign(observed),permutation_count=total,absolute_tail_count=tail,absolute_tail_fraction=str(F(tail,total)))
def directional(d):
    p=d['points'];vx,vy=d['direction']['x'],d['direction']['y'];ta=F(d['tan_numerator'],d['tan_denominator']);bounds=d['upper_squared'];arr=[[] for _ in bounds];co=ang=rad=0
    for a,b in itertools.combinations(p,2):
        dx,dy=b['x']-a['x'],b['y']-a['y'];norm=dist(a,b)
        if not norm:co+=1;continue
        dot=dx*vx+dy*vy
        # cos² criterion from Lagrange identity; independent of cross product.
        if F(dot*dot*(1+ta*ta))<norm*(vx*vx+vy*vy):ang+=1;continue
        ix=next((k for k,v in enumerate(bounds) if norm<=v),None)
        if ix is None:rad+=1;continue
        arr[ix].append((a['value']-b['value'])**2)
    return dict(bins=[dict(upper_squared=t,pair_count=len(v),semivariance=str(mean(v)/2) if v else None) for t,v in zip(bounds,arr)],coincident_pair_count=co,angular_excluded_pair_count=ang,radial_excluded_pair_count=rad)
ORACLE=dict(local=local,geary=geary,join_counts=join_counts,quadrat=quadrat,ripley=ripley,idw=idw,mantel=mantel,directional=directional)
def p(x,y,v=None):return dict(x=x,y=y,**({'value':v} if v is not None else {}))
def edge(i,j,w):return {'from':i,'to':j,'weight':w}
def rect(l,b,r,t):return dict(xmin=l,ymin=b,xmax=r,ymax=t)
def symmetric(n,rng):
    a=[[0]*n for _ in range(n)]
    for i,j in itertools.combinations(range(n),2):a[i][j]=a[j][i]=rng.randrange(12)
    return a
def cases():
    rng=random.Random(64091);lo=-(1<<63);hi=(1<<63)-1
    for k in range(10):
        n=4+k%3;es=[edge(i,j,rng.randrange(1,10)) for i,j in itertools.combinations(range(n),2) if rng.randrange(2)]
        if not es:es=[edge(0,1,1)]
        x=[rng.randrange(-10,11) for i in range(n)];x[0]=min(x)-1
        for key in ('local','geary'):yield key,dict(values=x,edges=es)
        yield 'join_counts',dict(labels=[rng.randrange(2) for _ in x],edges=es)
        points=[p(a,b) for a,b in rng.sample(list(itertools.product(range(6),range(6))),n)]
        yield 'quadrat',dict(points=points,rectangle=rect(0,0,6,6),columns=2+k%3,rows=2)
        yield 'ripley',dict(points=points,rectangle=rect(0,0,6,6),upper_squared=[1,4,9,25])
        st=[dict(q,value=rng.randrange(-10,11)) for q in points]
        yield 'idw',dict(stations=st,queries=[points[0],p(1,-1),p(10,4)])
        yield 'mantel',dict(left=symmetric(3+k%3,rng),right=symmetric(3+k%3,rng))
        yield 'directional',dict(points=st+[dict(st[0],value=0)],upper_squared=[1,4,16],direction=p(1,k%2),tan_numerator=k%3,tan_denominator=1)
    for key in ('local','geary'):yield key,dict(values=[lo,hi,lo],edges=[edge(0,1,hi),edge(1,2,hi)])
    yield 'join_counts',dict(labels=[0,1,0],edges=[edge(0,1,hi),edge(1,2,hi)])
    yield 'quadrat',dict(points=[p(lo,lo),p(0,0),p(hi-1,hi-1)],rectangle=rect(lo,lo,hi,hi),columns=2,rows=2)
    yield 'quadrat',dict(points=[p(1,1),p(1,1),p(3,2)],rectangle=rect(0,0,6,4),columns=2,rows=2)
    yield 'ripley',dict(points=[p(lo,lo),p(lo+1,lo)],rectangle=rect(lo,lo,hi,hi),upper_squared=[1])
    yield 'idw',dict(stations=[p(lo,lo,lo),p(hi,hi,hi)],queries=[p(0,0),p(lo,lo)])
    yield 'directional',dict(points=[p(lo,0,lo),p(hi,0,hi),p(0,0,0)],upper_squared=[hi],direction=p(hi,0),tan_numerator=0,tan_denominator=1)
    yield 'mantel',dict(left=[[0,1,2],[1,0,3],[2,3,0]],right=[[0,3,2],[3,0,1],[2,1,0]])
BAD=[
 ('local',dict(values=[1,1],edges=[edge(0,1,1)])),
 ('geary',dict(values=[0,1],edges=[edge(0,1,1),edge(0,1,1)])),
 ('join_counts',dict(labels=[False,1],edges=[edge(0,1,1)])),
 ('quadrat',dict(points=[p(4,1)],rectangle=rect(0,0,4,4),columns=2,rows=2)),
 ('ripley',dict(points=[p(0,0),p(0,0)],rectangle=rect(0,0,4,4),upper_squared=[1])),
 ('ripley',dict(points=[p(0,0),p(1,0)],rectangle=rect(0,0,4,4),upper_squared=[16])),
 ('idw',dict(stations=[p(0,0,1),p(0,0,2)],queries=[p(1,0)])),
 ('mantel',dict(left=[[0,1,1],[1,0,1],[1,1,0]],right=[[0,1,2],[1,0,3],[2,3,0]])),
 ('mantel',dict(left=[[0,1,2],[2,0,3],[2,3,0]],right=[[0,1,2],[1,0,3],[2,3,0]])),
 ('directional',dict(points=[p(0,0,0),p(1,0,1)],upper_squared=[1],direction=p(0,0),tan_numerator=1,tan_denominator=1)),
 ('directional',dict(points=[p(0,0,0),p(1,0,1)],upper_squared=[1,1],direction=p(1,0),tan_numerator=1,tan_denominator=1)),
]
def fixture():
    d=json.loads((root/'input.json').read_bytes());e=json.loads((root/'expected.json').read_bytes())
    for key,_,ports in OPS:
        x={k:d['valued_points' if key=='directional' and k=='points' else k] for k in ports};exact(ORACLE[key](x),e[key])
    exact(e['quadrat']['counts_row_major'],[1,1,1,0])
    exact(e['ripley'][1]['ordered_pair_count'],4)
    exact(e['idw'][0],dict(ordinal=0,prediction='2',coincident_station=0))
    exact(e['directional']['bins'][1],dict(upper_squared=4,pair_count=1,semivariance='2'))
def run():
    fixture();positive=list(cases())
    for key,d in positive:ORACLE[key](d)
    if sys.argv[1:]==['--oracle-only']:print(f'PASS independent spatial fixture and {len(positive)} case oracles; native not executed');return
    binary=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(binary.read_bytes()).hexdigest()==sys.argv[2]
    def cli(cmd,f,i,ok):
        p=subprocess.run([str(binary),cmd,str(f),'--input',str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
        if ok:assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr);return p.stdout
        assert p.returncode!=0 and not p.stdout,(p.returncode,p.stdout)
    a,b=[cli(cmd,root/f,root/'input.json',True) for cmd,f in [('run','formula.json'),('run-text','formula.loom')]]
    assert a==b;exact(json.loads(a),json.loads((root/'expected.json').read_bytes()))
    defs={k:(op,ps) for k,op,ps in OPS}
    with tempfile.TemporaryDirectory(prefix='atomloom-spatial64-') as t:
        p=Path(t);j=p/'f.json';l=p/'f.loom';i=p/'input.json'
        def check(key,d,ok):
            op,ps=defs[key];j.write_text(json.dumps(dict(schema=1,name='spatial_demo',inputs=ps,steps=[dict(id='answer',use=op+'@1.0.0',**{'with':{k:{'ref':'inputs.'+k} for k in ps}})],outputs={'answer':{'ref':'steps.answer'}})))
            l.write_text('loom 1; formula spatial_demo; '+' '.join(f'input {k}: {v};' for k,v in ps.items())+' let answer = '+op+'@1.0.0('+','.join(k+'=$inputs.'+k for k in ps)+'); output answer=$steps.answer;')
            i.write_text(json.dumps(d));a,b=[cli(cmd,f,i,ok) for cmd,f in [('run',j),('run-text',l)]]
            if ok:assert a==b;exact(json.loads(a),dict(answer=ORACLE[key](d)))
        for key,d in positive:check(key,d,True)
        for key,d in BAD:check(key,d,False)
    print(f'PASS exact 8-op fixture, {len(positive)} dual-DSL positive and {len(BAD)} whole refusals')
if __name__=='__main__':run()
