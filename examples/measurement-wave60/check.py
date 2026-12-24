"""Independent exact measurement oracles; no external services."""
from fractions import Fraction as F
from pathlib import Path
import hashlib,itertools,json,random,subprocess,sys,tempfile

root=Path(__file__).resolve().parent
OPS=[
 ('cross','metrics.crossed_gauge_random_effects_int',{'measurements':'array'}),
 ('nested','metrics.nested_gauge_random_effects_int',{'measurements':'array'}),
 ('uncertainty','metrics.linear_covariance_uncertainty_int',{'coefficients':'array','covariance':'array'}),
 ('guard','metrics.guarded_tolerance_decisions_int',{'rows':'records','lower':'int64','upper':'int64'}),
 ('capability','metrics.process_capability_squared_int',{'samples':'array','lower':'int64','upper':'int64'}),
 ('mandel','metrics.mandel_interlaboratory_diagnostics_int',{'groups':'array'}),
 ('cochran','metrics.cochran_variance_concentration_int',{'groups':'array'}),
 ('deming','metrics.deming_fit_algebraic_int',{'pairs':'records','lambda_numerator':'int64','lambda_denominator':'int64'}),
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

def mean(x):return F(sum(x),len(x))
def ss(x):return sum(F(v)**2 for v in x)-F(sum(x)**2,len(x))
def sign(x):return (x>0)-(x<0)
def txt(v):return str(v) if v is not None else None
def strs(d):return {k:txt(v) for k,v in d.items()}
def tensor(d,nested=False):
    z=d['measurements'];p,q,n=len(z),len(z[0]),len(z[0][0])
    allv=[v for row in z for cell in row for v in cell];ct=F(sum(allv)**2,len(allv))
    pa=sum(F(sum(v for cell in row for v in cell)**2,q*n) for row in z)-ct
    cell=sum(F(sum(c)**2,n) for row in z for c in row)-ct
    err=ss(allv)-cell
    me=err/(p*q*(n-1))
    if nested:
        ml=pa/(p-1);mp=(cell-pa)/(p*(q-1))
        return strs(dict(lab_mean_square=ml,nested_part_mean_square=mp,repeat_mean_square=me,lab_variance=(ml-mp)/(q*n),nested_part_variance=(mp-me)/n,repeat_variance=me))
    op=sum(F(sum(v for row in z for v in row[j])**2,p*n) for j in range(q))-ct
    mp=pa/(p-1);mq=op/(q-1);mi=(cell-pa-op)/((p-1)*(q-1))
    return strs(dict(part_mean_square=mp,operator_mean_square=mq,interaction_mean_square=mi,repeat_mean_square=me,part_variance=(mp-mi)/(q*n),operator_variance=(mq-mi)/(p*n),interaction_variance=(mi-me)/n,repeat_variance=me))

def determinant(a):
    # Direct Leibniz expansion, small oracle matrices only.
    n=len(a)
    return sum((-1)**sum(p[i]>p[j] for i in range(n) for j in range(i+1,n))*product(a[i][p[i]] for i in range(n)) for p in itertools.permutations(range(n)))
def product(x):
    r=1
    for v in x:r*=v
    return r
def uncertainty(d):
    c,a=d['coefficients'],d['covariance'];n=len(c)
    def minor(indices):return determinant([[a[i][j] for j in indices] for i in indices])
    assert all(minor(s)>=0 for k in range(1,n+1) for s in itertools.combinations(range(n),k))
    retained=[];prev=1;pivots=[]
    for k in range(n):
        det=minor(retained+[k]);pivots.append(str(F(det,prev)))
        if det:retained.append(k);prev=det
    return dict(variance=str(sum(c[i]*a[i][j]*c[j] for i in range(n) for j in range(n))),rank=len(retained),ldl_pivots=pivots)
def guard(d):
    out=[];l,u=d['lower'],d['upper']
    for i,r in enumerate(d['rows']):
        a,b=r['value']-r['uncertainty'],r['value']+r['uncertainty']
        x='inside' if l<=a<=b<=u else ('outside' if max(a,l)>min(b,u) else 'indeterminate')
        out.append(dict(ordinal=i,interval_lower=str(a),interval_upper=str(b),decision=x))
    return out
def capability(d):
    x=d['samples'];m=mean(x);v=ss(x)/(len(x)-1);l,u=d['lower'],d['upper'];gap=min(m-l,u-m)
    return dict(mean=str(m),sample_variance=str(v),cp_squared=txt(F((u-l)**2,36)/v if v else None),cpk_squared=txt(gap**2/(9*v) if v else None),cpk_sign=sign(gap) if v else None)
def labs(d):
    groups=d['groups'];m=[mean(x) for x in groups];v=[ss(x)/(len(x)-1) for x in groups];return m,v
def mandel(d):
    m,v=labs(d);g=mean(m);bv=ss(m)/(len(m)-1);sv=mean(v)
    return [dict(ordinal=i,h_squared=txt((x-g)**2/bv if bv else None),h_sign=sign(x-g) if bv else None,k_squared=txt(v[i]/sv if sv else None)) for i,x in enumerate(m)]
def cochran(d):
    _,v=labs(d);s=sum(v);m=max(v);return dict(ratio=txt(m/s if s else None),largest_variance=str(m),largest_ordinals=[i for i,x in enumerate(v) if x==m])
def deming(d):
    pairs=d['pairs'];x=[p['x'] for p in pairs];y=[p['y'] for p in pairs];n=len(x);lam=F(d['lambda_numerator'],d['lambda_denominator']);xy=sum(a*b for a,b in zip(x,y))-F(sum(x)*sum(y),n)
    assert xy
    delta=ss(y)-lam*ss(x)
    return strs(dict(x_mean=mean(x),y_mean=mean(y),slope_offset=delta,slope_radicand=delta**2+4*lam*xy**2,slope_divisor=2*xy))
ORACLES=dict(cross=tensor,nested=lambda d:tensor(d,True),uncertainty=uncertainty,guard=guard,capability=capability,mandel=mandel,cochran=cochran,deming=deming)
def fixture():
    d=json.loads((root/'input.json').read_bytes());expected=json.loads((root/'expected.json').read_bytes())
    for key,op,ports in OPS:exact(ORACLES[key]({p:d[p] for p in ports}),expected[key])
    # Explicit independent hand checks: singular PSD covariance propagates
    # exactly; slope 2 on y=2x+1; crossed and nested components differ.
    exact(expected['uncertainty'],dict(variance='1',rank=1,ldl_pivots=['1','0']))
    exact(expected['deming'],dict(x_mean='1',y_mean='3',slope_offset='6',slope_radicand='100',slope_divisor='8'))
    exact(expected['cross']['part_variance'],'60')
    exact(expected['nested']['lab_variance'],'58')
    exact(expected['guard'][0]['decision'],'inside')
    exact(expected['guard'][1]['decision'],'indeterminate')
    exact(expected['guard'][2]['decision'],'outside')

def cases():
    rng=random.Random(60017);lo=-(1<<63);hi=(1<<63)-1
    for i in range(8):
        z=[[[rng.randrange(-8,9) for k in range(2+i%2)] for j in range(2+i%3)] for p in range(2+i%2)]
        for key in ('cross','nested'):yield key,dict(measurements=z)
        # Gram matrices ensure PSD; a zero first row exercises semidefinite handling.
        g=[[rng.randrange(-3,4) if (j or i%2) else 0 for j in range(3)] for k in range(2+i%2)]
        a=[[sum(row[j]*row[k] for row in g) for k in range(3)] for j in range(3)]
        yield 'uncertainty',dict(coefficients=[rng.randrange(-4,5) for j in range(3)],covariance=a)
        yield 'guard',dict(lower=-3,upper=3,rows=[dict(value=rng.randrange(-8,9),uncertainty=rng.randrange(0,5)) for _ in range(8)])
        yield 'capability',dict(lower=-3,upper=3,samples=[rng.randrange(-8,9) for _ in range(6)])
        groups=[[rng.randrange(-9,10) for j in range(2+i%3)] for k in range(2+i%2)]
        for key in ('mandel','cochran'):yield key,dict(groups=groups)
        yield 'deming',dict(pairs=[dict(x=j,y=(1 if i%2 else -1)*j*2+rng.randrange(0,2)) for j in range(5)],lambda_numerator=i+1,lambda_denominator=3)
    yield 'guard',dict(lower=lo,upper=hi,rows=[dict(value=lo,uncertainty=hi),dict(value=hi,uncertainty=hi),dict(value=hi,uncertainty=0)])
    yield 'capability',dict(lower=lo,upper=hi,samples=[lo,hi])
    yield 'capability',dict(lower=0,upper=1,samples=[2,2])
    yield 'uncertainty',dict(coefficients=[lo,hi],covariance=[[0,0],[0,hi]])
    yield 'cross',dict(measurements=[[[lo,hi],[lo,hi]],[[lo,hi],[lo,hi]]])
    yield 'nested',dict(measurements=[[[lo,hi],[lo,hi]],[[lo,hi],[lo,hi]]])
    for key in ('mandel','cochran'):yield key,dict(groups=[[0,0],[0,0]])
    for key in ('mandel','cochran'):yield key,dict(groups=[[lo,hi],[hi,lo]])
    yield 'deming',dict(pairs=[dict(x=lo,y=hi),dict(x=hi,y=lo)],lambda_numerator=1,lambda_denominator=1)
BAD=[
 ('cross',dict(measurements=[[[0,1],[0,1]],[[0,1],[0]]])),
 ('nested',dict(measurements=[[[0,1],[0,1]],[[0,1],[True,1]]])),
 ('uncertainty',dict(coefficients=[1,1],covariance=[[0,1],[1,2]])),
 ('uncertainty',dict(coefficients=[1,1],covariance=[[1,2],[2,1]])),
 ('uncertainty',dict(coefficients=[1,1],covariance=[[1,0],[1,1]])),
 ('guard',dict(lower=0,upper=1,rows=[dict(value=1,uncertainty=-1)])),
 ('guard',dict(lower=0,upper=0,rows=[dict(value=1,uncertainty=0)])),
 ('capability',dict(lower=0,upper=1,samples=[1])),
 ('mandel',dict(groups=[[0,1],[0,1,2]])),
 ('cochran',dict(groups=[[0,1],[0,False]])),
 ('deming',dict(pairs=[dict(x=0,y=1),dict(x=1,y=1)],lambda_numerator=1,lambda_denominator=1)),
 ('deming',dict(pairs=[dict(x=0,y=0),dict(x=1,y=2)],lambda_numerator=0,lambda_denominator=1)),
]
def run():
    fixture();positive=list(cases())
    for key,d in positive:ORACLES[key](d)
    if sys.argv[1:]==['--oracle-only']:
        print(f'PASS independent fixture and {len(positive)} case oracles; native not executed');return
    binary=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(binary.read_bytes()).hexdigest()==sys.argv[2]
    def cli(cmd,path,inp,ok=True):
        p=subprocess.run([str(binary),cmd,str(path),'--input',str(inp)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
        if ok:assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr);return p.stdout
        assert p.returncode!=0 and not p.stdout,(p.returncode,p.stdout)
    results=[cli(cmd,root/file,root/'input.json') for cmd,file in [('run','formula.json'),('run-text','formula.loom')]]
    assert results[0]==results[1];exact(json.loads(results[0]),json.loads((root/'expected.json').read_bytes()))
    bykey={k:(op,ports) for k,op,ports in OPS}
    with tempfile.TemporaryDirectory(prefix='atomloom-measurement60-') as t:
        p=Path(t);j=p/'f.json';l=p/'f.loom';i=p/'input.json'
        def check(key,d,ok):
            op,ports=bykey[key];j.write_text(json.dumps(dict(schema=1,name='measure',inputs=ports,steps=[dict(id='answer',use=op+'@1.0.0',**{'with':{k:{'ref':'inputs.'+k} for k in ports}})],outputs={'answer':{'ref':'steps.answer'}})))
            l.write_text('loom 1; formula measure; '+' '.join(f'input {k}: {v};' for k,v in ports.items())+' let answer = '+op+'@1.0.0('+','.join(k+'=$inputs.'+k for k in ports)+'); output answer=$steps.answer;')
            i.write_text(json.dumps(d));a,b=[cli(cmd,path,i,ok) for cmd,path in [('run',j),('run-text',l)]]
            if ok:assert a==b;exact(json.loads(a),dict(answer=ORACLES[key](d)))
        for key,d in positive:check(key,d,True)
        for key,d in BAD:check(key,d,False)
    print(f'PASS exact 8-op fixture, {len(positive)} dual-DSL positive and {len(BAD)} whole refusals')
if __name__=='__main__':run()
