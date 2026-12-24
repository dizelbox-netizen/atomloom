"""Independent exact finite sampling/design references."""
from pathlib import Path
from fractions import Fraction as F
import hashlib,itertools,json,random,subprocess,sys,tempfile,math
root=Path(__file__).resolve().parent
OPS=[
 ('rejective','design.product_weight_fixed_size_inclusion_int',dict(weights='array',count='int64')),
 ('pps','design.systematic_pps_inclusion_int',dict(sizes='array',count='int64')),
 ('twostage','design.two_stage_srs_total_int',dict(population='array',draws='array',units_per_cluster='int64')),
 ('hh','metrics.hansen_hurwitz_total_int',dict(values='array',weights='array',draws='array')),
 ('difference','metrics.srs_difference_total_int',dict(sample='records',population_size='int64',auxiliary_total='int64',coefficient_numerator='int64',coefficient_denominator='int64')),
 ('calibration','design.linear_chi_square_calibration_int',dict(features='array',base_weights='array',target='array',allow_negative='bool')),
 ('rr','metrics.binary_randomized_response_prevalence_int',dict(positive_count='int64',sample_count='int64',yes_if_true='int64',yes_if_false='int64',scale='int64',true_prevalence='int64')),
 ('aoptimal','design.a_optimal_subset_int',dict(candidates='array',count='int64')),
 ('coptimal','design.c_optimal_subset_int',dict(candidates='array',count='int64',contrast='array')),
 ('lhs','design.latin_hypercube_centered_discrepancy_int',dict(ranks='array')),
 ('oa','design.orthogonal_array_strength_audit_int',dict(runs='array',levels='int64',strength='int64')),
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
def mean(x):return sum(x,F(0))/len(x)
def variance(x):return sum((v-mean(x))**2 for v in x)/(len(x)-1)
def inclusion(n,outcomes):
    total=sum(w for _,w in outcomes)
    matrix=[[F(sum(w for ids,w in outcomes if i in ids and j in ids),total) for j in range(n)] for i in range(n)]
    return dict(first=[str(matrix[i][i]) for i in range(n)],joint=[[str(v) for v in r] for r in matrix])
def rejective(d):
    w=d['weights'];return inclusion(len(w),[(s,math.prod(w[i] for i in s)) for s in itertools.combinations(range(len(w)),d['count'])])
def pps(d):
    w=d['sizes'];k=d['count'];N=sum(w);bounds=list(itertools.accumulate(w,initial=0))
    # Independent midpoint in original units; enumerate each legal microinterval.
    o=[]
    for u in range(N):
        positions=[F(2*u+1,2*k)+F(j*N,k) for j in range(k)]
        ids=[next(i for i in range(len(w)) if bounds[i]<=x<bounds[i+1]) for x in positions]
        assert len(set(ids))==k;o.append((ids,1))
    return inclusion(len(w),o)
def twostage(d):
    pop=d['population'];draws=d['draws'];N=len(pop);k=len(draws);m=d['units_per_cluster']
    def estimator(draws):return F(N,k)*sum(F(len(pop[r[0]]),m)*sum(pop[r[0]][i] for i in r[1:]) for r in draws)
    # Exhaust equally likely cluster sets; conditional sample combinations may have unequal probabilities across sets.
    E=F(0);Q=F(0);T=sum(map(sum,pop));sets=list(itertools.combinations(range(N),k))
    for selected in sets:
        possibilities=list(itertools.product(*(list(itertools.combinations(range(len(pop[i])),m)) for i in selected)))
        for units in possibilities:
            estimate=estimator([(i,)+u for i,u in zip(selected,units)])
            mass=F(1,len(sets)*len(possibilities));E+=mass*estimate;Q+=mass*(estimate-T)**2
    assert E==T
    return dict(population_total=str(T),estimated_total=str(estimator(draws)),design_variance=str(Q))
def hh(d):
    w=d['weights'];z=[F(d['values'][i]*sum(w),w[i]) for i in d['draws']]
    v=sum((a-b)**2 for a,b in itertools.combinations(z,2))/ (len(z)**2*(len(z)-1))
    return dict(estimated_total=str(mean(z)),estimated_variance=str(v))
def difference(d):
    N=d['population_size'];n=len(d['sample']);b=F(d['coefficient_numerator'],d['coefficient_denominator'])
    ys=[r['y'] for r in d['sample']];xs=[r['x'] for r in d['sample']];z=[y-b*x for x,y in zip(xs,ys)]
    return dict(estimated_total=str(N*mean(ys)+b*(d['auxiliary_total']-N*mean(xs))),estimated_variance=str(F(N*(N-n),n)*variance(z)))
def det(a):
    n=len(a);return sum(((-1)**sum(p[i]>p[j] for i in range(n) for j in range(i+1,n))*math.prod(a[i][p[i]] for i in range(n)) for p in itertools.permutations(range(n))),F(0))
def solve(a,b):
    den=det(a)
    if not den:return None
    return [det([[b[i] if j==k else a[i][j] for j in range(len(a))] for i in range(len(a))])/den for k in range(len(a))]
def gram(x,w):
    return [[sum(wt*r[i]*r[j] for wt,r in zip(w,x)) for j in range(len(x[0]))] for i in range(len(x[0]))]
def calibration(d):
    x=d['features'];w=d['base_weights'];t=d['target'];g=gram(x,w);b=[t[j]-sum(wt*r[j] for wt,r in zip(w,x)) for j in range(len(t))];z=solve(g,b)
    weights=[wt*(1+sum(v*a for v,a in zip(r,z))) for wt,r in zip(w,x)]
    assert [sum(wt*r[j] for wt,r in zip(weights,x)) for j in range(len(t))]==t
    return dict(weights=list(map(str,weights)),chi_square_distance=str(sum((a-b)**2/b for a,b in zip(weights,w))))
def rr(d):
    a,b,p=[F(d[k],d['scale']) for k in ('yes_if_true','yes_if_false','true_prevalence')];n=d['sample_count'];q=p*a+(1-p)*b
    # Two-outcome centered squared error of one response's corrected statistic.
    corrected=F(d['positive_count'],n);v=(q*((1-b)/(a-b)-p)**2+(1-q)*(-b/(a-b)-p)**2)/n
    return dict(corrected_prevalence=str((corrected-b)/(a-b)),model_yes_probability=str(q),model_variance=str(v))
def optimum(d,mode):
    x=d['candidates'];k=d['count'];p=len(x[0]);scores=[]
    for ids in itertools.combinations(range(len(x)),k):
        g=gram([x[i] for i in ids],[F(1,k)]*k)
        if not det(g):continue
        if mode=='c':
            c=d['contrast'];score=sum(v*w for v,w in zip(c,solve(g,c)))
        else:
            score=sum(solve(g,[int(i==j) for i in range(p)])[j] for j in range(p))
        scores.append((score,ids))
    score,ids=min(scores);return dict(selected=list(ids),objective=str(score))
def lhs(d):
    r=d['ranks'];n=len(r);p=len(r[0]);x=[[F(2*v+1,2*n) for v in row] for row in r];h=F(1,2)
    # Expand separable anchored centered discrepancy kernel over all point pairs.
    def kernel(a,b):return 1+(abs(a-h)+abs(b-h)-abs(a-b))/2
    def integral(a):return 1+(abs(a-h)-abs(a-h)**2)/2
    z=F(13,12)**p-2*mean([math.prod(integral(a) for a in row) for row in x])+mean([math.prod(kernel(a,b) for a,b in zip(u,v)) for u in x for v in x])
    return dict(rows=n,dimensions=p,centered_l2_discrepancy_squared=str(z))
def oa(d):
    x=d['runs'];l=d['levels'];t=d['strength'];expected=F(len(x),l**t);p=[];balanced=True
    for ids in itertools.combinations(range(len(x[0])),t):
        count=[sum(tuple(r[i] for i in ids)==v for r in x) for v in itertools.product(range(l),repeat=t)]
        z=max(abs(v-expected) for v in count);balanced &= z==0
        p.append(dict(columns=list(ids),counts=count,max_absolute_imbalance=str(z)))
    return dict(balanced=balanced,expected_count=str(expected),projections=p)
ORACLE=dict(rejective=rejective,pps=pps,twostage=twostage,hh=hh,difference=difference,calibration=calibration,rr=rr,aoptimal=lambda d:optimum(d,'a'),coptimal=lambda d:optimum(d,'c'),lhs=lhs,oa=oa)
def cases():
    rng=random.Random(82001)
    for i in range(8):
        w=[rng.randrange(1,5) for _ in range(5)];yield 'rejective',dict(weights=w,count=1+i%5)
        yield 'pps',dict(sizes=[rng.randrange(2,4) for _ in range(5)],count=1+i%3)
        pop=[[rng.randrange(-3,5) for _ in range(2+j%2)] for j in range(3)]
        yield 'twostage',dict(population=pop,draws=[[0,0],[2,1]][:1+i%2],units_per_cluster=1)
        yield 'hh',dict(values=[rng.randrange(-5,6) for j in w],weights=w,draws=[1,1,2,4])
        yield 'difference',dict(sample=[dict(x=j,y=rng.randrange(-4,6)) for j in range(4)],population_size=4+i,auxiliary_total=12,coefficient_numerator=i-3,coefficient_denominator=3)
        yield 'calibration',dict(features=[[1,0],[1,1],[1,2]],base_weights=[1,2,3],target=[4+i,3+i],allow_negative=True)
        yield 'rr',dict(positive_count=i,sample_count=8,yes_if_true=8,yes_if_false=2,scale=10,true_prevalence=i)
        x=[[1,j] for j in range(5)];yield 'aoptimal',dict(candidates=x,count=2+i%4);yield 'coptimal',dict(candidates=x,count=2+i%4,contrast=[i-4,1])
        a=list(range(3+i%3));b=a[:];rng.shuffle(b);yield 'lhs',dict(ranks=list(map(list,zip(a,b))))
        yield 'oa',dict(runs=[[rng.randrange(2) for _ in range(3)] for _ in range(4+i)],levels=2,strength=1+i%3)
    yield 'rejective',dict(weights=[(1<<63)-1,1,2],count=2)
    yield 'pps',dict(sizes=[1,1,1],count=3)
    yield 'twostage',dict(population=[[1,3],[4,6]],draws=[[0,0,1],[1,0,1]],units_per_cluster=2)
    yield 'hh',dict(values=[-(1<<63),(1<<63)-1],weights=[1,1],draws=[0,1])
    yield 'difference',dict(sample=[dict(y=-(1<<63),x=0),dict(y=(1<<63)-1,x=1)],population_size=(1<<63)-1,auxiliary_total=0,coefficient_numerator=1,coefficient_denominator=2)
    yield 'calibration',dict(features=[[1],[1]],base_weights=[1,1],target=[0],allow_negative=False)
    yield 'rr',dict(positive_count=0,sample_count=2,yes_if_true=0,yes_if_false=1,scale=1,true_prevalence=1)
    yield 'aoptimal',dict(candidates=[[1,0],[0,1],[0,1]],count=2)
    yield 'coptimal',dict(candidates=[[1,0],[0,1],[0,1]],count=2,contrast=[0,0])
    yield 'lhs',dict(ranks=[[0]])
    yield 'oa',dict(runs=[[0,0],[0,1],[1,0],[1,1]],levels=2,strength=2)
BAD=[
 ('rejective',dict(weights=[0,1],count=1)),
 ('pps',dict(sizes=[3,1],count=2)),
 ('twostage',dict(population=[[1,2],[3,4]],draws=[[0,1],[0,0]],units_per_cluster=1)),
 ('hh',dict(values=[1],weights=[1],draws=[0])),
 ('difference',dict(sample=[dict(x=0,y=1),dict(x=1,y=2)],population_size=1,auxiliary_total=0,coefficient_numerator=1,coefficient_denominator=1)),
 ('calibration',dict(features=[[1],[1]],base_weights=[1,1],target=[-1],allow_negative=False)),
 ('rr',dict(positive_count=1,sample_count=2,yes_if_true=1,yes_if_false=1,scale=1,true_prevalence=0)),
 ('aoptimal',dict(candidates=[[1,1],[1,1]],count=2)),
 ('coptimal',dict(candidates=[[1,0],[0,1]],count=2,contrast=[1])),
 ('lhs',dict(ranks=[[0,0],[1,0]])),
 ('oa',dict(runs=[[0,2]],levels=2,strength=1)),
]
def fixture_input():
    return json.loads((root/'input.json').read_bytes())
def field(key,k):return key+'_'+k
def fixture():
    d=fixture_input();e=json.loads((root/'expected.json').read_bytes())
    for key,_,ports in OPS:exact(ORACLE[key]({k:d[field(key,k)] for k in ports}),e[key])
    exact(e['rejective']['first'],['5/11','8/11','9/11'])
    exact(e['pps']['first'],['1/2','1/2','1'])
    exact(e['twostage']['population_total'],'14')
    exact(e['lhs']['centered_l2_discrepancy_squared'],'1/48')
    exact(e['oa']['balanced'],True)
def run():
    fixture();positive=list(cases())
    for key,d in positive:ORACLE[key](d)
    if sys.argv[1:]==['--oracle-only']:print(f'PASS independent sampling/design fixture and {len(positive)} case oracles; native not executed');return
    binary=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(binary.read_bytes()).hexdigest()==sys.argv[2]
    def cli(cmd,f,i,ok):
        p=subprocess.run([str(binary),cmd,str(f),'--input',str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
        if ok:assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr);return p.stdout
        assert p.returncode!=0 and not p.stdout,(p.returncode,p.stdout)
    a,b=[cli(cmd,root/f,root/'input.json',True) for cmd,f in [('run','formula.json'),('run-text','formula.loom')]];assert a==b;exact(json.loads(a),json.loads((root/'expected.json').read_bytes()))
    defs={k:(op,ps) for k,op,ps in OPS}
    with tempfile.TemporaryDirectory(prefix='atomloom-sampling82-') as t:
        p=Path(t);j=p/'f.json';l=p/'f.loom';i=p/'input.json'
        def check(key,d,ok):
            op,ps=defs[key];j.write_text(json.dumps(dict(schema=1,name='sampling_demo',inputs=ps,steps=[dict(id='answer',use=op+'@1.0.0',**{'with':{k:{'ref':'inputs.'+k} for k in ps}})],outputs={'answer':{'ref':'steps.answer'}})))
            l.write_text('loom 1; formula sampling_demo; '+' '.join(f'input {k}: {v};' for k,v in ps.items())+' let answer = '+op+'@1.0.0('+','.join(k+'=$inputs.'+k for k in ps)+'); output answer=$steps.answer;')
            i.write_text(json.dumps(d));a,b=[cli(cmd,f,i,ok) for cmd,f in [('run',j),('run-text',l)]]
            if ok:assert a==b;exact(json.loads(a),dict(answer=ORACLE[key](d)))
        for key,d in positive:check(key,d,True)
        for key,d in BAD:check(key,d,False)
    print(f'PASS exact 11-op fixture, {len(positive)} dual-DSL positive and {len(BAD)} whole refusals')
if __name__=='__main__':run()
