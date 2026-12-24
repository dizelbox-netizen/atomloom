"""Independent finite multiobjective/decision reference oracles."""
from pathlib import Path
from fractions import Fraction as F
import hashlib,itertools,json,random,subprocess,sys,tempfile
root=Path(__file__).resolve().parent
OPS=[
 ('hypervolume','metrics.dominated_hypervolume_contributions_int',dict(points='array',reference_point='array')),
 ('epsilon','metrics.directed_additive_epsilon_indicator_int',dict(approximation='array',reference='array')),
 ('igd','metrics.inverted_generational_distance_squared_int',dict(approximation='array',reference='array')),
 ('attainment','metrics.empirical_attainment_query_int',dict(runs='array',queries='array')),
 ('chebyshev','decision.weighted_chebyshev_compromise_int',dict(costs='array',weights='array',ideal='array')),
 ('topsis','decision.topsis_vector_normalized_int',dict(costs='array',weights='array')),
 ('promethee','decision.promethee_linear_net_flows_int',dict(costs='array',weights='array',indifference='array',preference='array')),
 ('electre','decision.electre_concordance_veto_int',dict(costs='array',weights='array',veto='array',concordance_numerator='int64',concordance_denominator='int64')),
 ('weight_grid','decision.finite_weight_grid_winner_robustness_int',dict(costs='array',units='int64')),
 ('evsi','decision.expected_value_sample_information_int',dict(payoffs='array',prior_weights='array',signal_weights='array',scale='int64',information_cost='int64')),
 ('profiles','metrics.dolan_more_performance_profiles_int',dict(costs='array',thresholds='records')),
]
def field(key,k):return 'performance_costs' if key=='profiles' and k=='costs' else k
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys(),(a,b)
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def product(x):
    p=1
    for v in x:p*=v
    return p
def hypervolume(d):
    p,r=d['points'],d['reference_point']
    # Inclusion-exclusion on small point sets, not coordinate compression.
    def union(x):
        return sum((-1)**(k+1)*product(r[j]-max(v[j] for v in group) for j in range(len(r))) for k in range(1,len(x)+1) for group in itertools.combinations(x,k))
    total=union(p);return dict(hypervolume=str(total),contributions=[dict(ordinal=i,exclusive_volume=str(total-union(p[:i]+p[i+1:]))) for i in range(len(p))])
def epsilon(d):
    a,b=d['approximation'],d['reference'];rows=[]
    for i,r in enumerate(b):
        v,j=min((max(x-y for x,y in zip(p,r)),j) for j,p in enumerate(a));rows.append((v,i,j))
    v,i,j=min(rows,key=lambda x:(-x[0],x[1]))
    return dict(additive_epsilon=str(v),reference_ordinal=i,approximation_ordinal=j)
def igd(d):
    a,b=d['approximation'],d['reference'];rows=[]
    for i,r in enumerate(b):
        v,j=min((sum((x-y)**2 for x,y in zip(p,r)),j) for j,p in enumerate(a));rows.append(dict(reference_ordinal=i,approximation_ordinal=j,distance_squared=str(v)))
    return dict(mean_nearest_squared_distance=str(F(sum(int(r['distance_squared']) for r in rows),len(rows))),matches=rows)
def attainment(d):
    runs=d['runs'];out=[]
    for i,q in enumerate(d['queries']):
        ids=[j for j,r in enumerate(runs) if any(all(a<=b for a,b in zip(p,q)) for p in r)]
        out.append(dict(query_ordinal=i,attaining_runs=ids,attainment_fraction=str(F(len(ids),len(runs)))))
    return out
def chebyshev(d):
    w=[F(v,sum(d['weights'])) for v in d['weights']];ideal=d['ideal'];v=[max(a*(b-c) for a,b,c in zip(w,row,ideal)) for row in d['costs']];m=min(v)
    return dict(best_score=str(m),best_ordinals=[i for i,x in enumerate(v) if x==m],scores=[dict(ordinal=i,score=str(x)) for i,x in enumerate(v)])
def ranks(values):
    unique=sorted({v for v in values if v is not None},reverse=True);return [1+unique.index(v) if v is not None else None for v in values]
def topsis(d):
    p=d['costs'];w=[F(v,sum(d['weights'])) for v in d['weights']];cols=list(zip(*p));mins=list(map(min,cols));maxs=list(map(max,cols));norms=[sum(v*v for v in c) for c in cols];a=[];b=[];s=[]
    for r in p:
        a.append(sum((F((x-m)**2,n)*q*q for x,m,n,q in zip(r,mins,norms,w) if n),F(0)))
        b.append(sum((F((x-m)**2,n)*q*q for x,m,n,q in zip(r,maxs,norms,w) if n),F(0)))
        s.append(b[-1]/(a[-1]+b[-1]) if a[-1]+b[-1] else None)
    # Independent comparison of conventional closeness: for positive
    # distances, compare b_i*a_j and b_j*a_i (squared odds).
    for i,j in itertools.combinations(range(len(p)),2):
        if s[i] is not None and s[j] is not None:exact((s[i]>s[j])-(s[i]<s[j]),(b[i]*a[j]>b[j]*a[i])-(b[i]*a[j]<b[j]*a[i]))
    return [dict(ordinal=i,ideal_distance_squared=str(x),nadir_distance_squared=str(y),ranking_ratio=str(v) if v is not None else None,dense_rank=k) for i,(x,y,v,k) in enumerate(zip(a,b,s,ranks(s)))]
def promethee(d):
    p=d['costs'];w=[F(x,sum(d['weights'])) for x in d['weights']];q,r=d['indifference'],d['preference'];n=len(p)
    def pref(a,b):return sum(v*max(F(0),min(F(1),F(y-x-l,h-l))) for x,y,l,h,v in zip(a,b,q,r,w))
    pos=[sum(pref(a,b) for j,b in enumerate(p) if i!=j)/(n-1) for i,a in enumerate(p)]
    neg=[sum(pref(b,a) for j,b in enumerate(p) if i!=j)/(n-1) for i,a in enumerate(p)]
    net=[a-b for a,b in zip(pos,neg)];exact(sum(net),F(0))
    return [dict(ordinal=i,positive_flow=str(a),negative_flow=str(b),net_flow=str(c),dense_rank=k) for i,(a,b,c,k) in enumerate(zip(pos,neg,net,ranks(net)))]
def electre(d):
    p,w,v=d['costs'],d['weights'],d['veto'];cut=F(d['concordance_numerator'],d['concordance_denominator']);out=[]
    for i,j in itertools.permutations(range(len(p)),2):
        a,b=p[i],p[j];c=F(sum(x for x,y,z in zip(w,a,b) if y<=z),sum(w));veto=[k for k,(x,y,z) in enumerate(zip(a,b,v)) if x-y>z]
        out.append({'from':i,'to':j,'concordance':str(c),'veto_criteria':veto,'outranks':not veto and c>=cut})
    return out
def weight_grid(d):
    p,u=d['costs'],d['units'];dim=len(p[0]);count=0;strict=[0]*len(p);possible=[0]*len(p);mass=[F(0)]*len(p)
    for w in itertools.product(range(u+1),repeat=dim):
        if sum(w)!=u:continue
        count+=1;v=[sum(F(a*b,u) for a,b in zip(w,row)) for row in p];m=min(v);ids=[i for i,x in enumerate(v) if x==m]
        if len(ids)==1:strict[ids[0]]+=1
        for i in ids:possible[i]+=1;mass[i]+=F(1,len(ids))
    exact(sum(mass),F(count))
    return dict(weight_vectors=count,alternatives=[dict(ordinal=i,strict_wins=a,possible_wins=b,tie_split_win_fraction=str(c/count)) for i,(a,b,c) in enumerate(zip(strict,possible,mass))])
def evsi(d):
    p=d['payoffs'];prior=[F(v,sum(d['prior_weights'])) for v in d['prior_weights']];s=d['scale'];signals=d['signal_weights'];base=[sum(a*b for a,b in zip(r,prior)) for r in p];win=base.index(max(base));out=[];value=F(0)
    for j in range(len(signals[0])):
        joint=[v*F(r[j],s) for v,r in zip(prior,signals)];mass=sum(joint);action=cond=None
        if mass:
            post=[x/mass for x in joint];scores=[sum(a*b for a,b in zip(r,post)) for r in p];action=scores.index(max(scores));cond=str(scores[action]);value+=mass*scores[action]
        out.append(dict(signal_ordinal=j,probability=str(mass),best_action=action,conditional_value=cond))
    e=value-base[win];assert e>=0
    return dict(baseline_action=win,baseline_value=str(base[win]),value_with_sample_information=str(value),evsi=str(e),net_evsi=str(e-d['information_cost']),signals=out)
def profiles(d):
    p=d['costs'];alg=len(p[0]);n=len(p);out=[];all_failed=sum(all(v is None for v in r) for r in p)
    for i,t in enumerate(d['thresholds']):
        q=F(t['numerator'],t['denominator']);rows=[]
        for j in range(alg):
            # Direct threshold inequality avoids ratio division.
            count=sum(r[j] is not None and r[j]<=q*min(v for v in r if v is not None) for r in p)
            rows.append(dict(algorithm_ordinal=j,problem_count=count,fraction=str(F(count,n))))
        out.append(dict(threshold_ordinal=i,threshold=str(q),algorithms=rows))
    return dict(problem_count=n,all_failed_problems=all_failed,profiles=out)
ORACLE=dict(hypervolume=hypervolume,epsilon=epsilon,igd=igd,attainment=attainment,chebyshev=chebyshev,topsis=topsis,promethee=promethee,electre=electre,weight_grid=weight_grid,evsi=evsi,profiles=profiles)
def rat(n,d):return dict(numerator=n,denominator=d)
def cases():
    rng=random.Random(74001);lo=-(1<<63);hi=(1<<63)-1
    for k in range(8):
        dim=2+k%2;p=[[rng.randrange(-4,5) for _ in range(dim)] for _ in range(4)];q=[[rng.randrange(-4,5) for _ in range(dim)] for _ in range(3)]
        yield 'hypervolume',dict(points=p+[p[0]],reference_point=[5]*dim)
        yield 'epsilon',dict(approximation=p,reference=q)
        yield 'igd',dict(approximation=p,reference=q)
        yield 'attainment',dict(runs=[p,q,[]],queries=p+q)
        w=[1+i for i in range(dim)];yield 'chebyshev',dict(costs=p,weights=w,ideal=[-5]*dim)
        yield 'topsis',dict(costs=p,weights=w)
        yield 'promethee',dict(costs=p,weights=w,indifference=[0]*dim,preference=[2]*dim)
        yield 'electre',dict(costs=p,weights=w,veto=[3]*dim,concordance_numerator=1,concordance_denominator=2)
        yield 'weight_grid',dict(costs=p,units=4)
        yield 'evsi',dict(payoffs=[[rng.randrange(-5,6) for _ in range(3)] for _ in range(3)],prior_weights=[1,2,3],signal_weights=[[k,8-k,0],[2,2,4],[0,4,4]],scale=8,information_cost=1)
        yield 'profiles',dict(costs=[[rng.randrange(1,8),None],[rng.randrange(1,8),rng.randrange(1,8)],[None,None]],thresholds=[rat(1,1),rat(2,1),rat(5,1)])
    yield 'hypervolume',dict(points=[[lo,lo],[lo,lo]],reference_point=[hi,hi])
    yield 'hypervolume',dict(points=[[0,0,0],[1,1,1],[2,2,2]],reference_point=[2,2,2])
    yield 'epsilon',dict(approximation=[[lo,lo]],reference=[[hi,hi]])
    yield 'igd',dict(approximation=[[lo,lo]],reference=[[hi,hi]])
    yield 'attainment',dict(runs=[[],[]],queries=[[0,0]])
    yield 'chebyshev',dict(costs=[[hi,lo],[lo,hi]],weights=[hi,hi],ideal=[lo,lo])
    yield 'topsis',dict(costs=[[0,1],[0,1]],weights=[1,1])
    yield 'promethee',dict(costs=[[0,0],[0,0]],weights=[1,1],indifference=[0,0],preference=[1,1])
    yield 'electre',dict(costs=[[lo,hi],[hi,lo]],weights=[1,1],veto=[hi,hi],concordance_numerator=1,concordance_denominator=2)
    yield 'weight_grid',dict(costs=[[1,1],[1,1],[2,2]],units=2)
    yield 'evsi',dict(payoffs=[[lo,hi],[hi,lo]],prior_weights=[hi,hi],signal_weights=[[hi,0],[0,hi]],scale=hi,information_cost=hi)
    yield 'profiles',dict(costs=[[hi,1],[None,None]],thresholds=[rat(1,1),rat(hi,1)])
BAD=[
 ('hypervolume',dict(points=[[1,0]],reference_point=[0,0])),
 ('epsilon',dict(approximation=[],reference=[[0,0]])),
 ('igd',dict(approximation=[[0,0]],reference=[[1]])),
 ('attainment',dict(runs=[[[0]]],queries=[[0,0]])),
 ('chebyshev',dict(costs=[[0]],weights=[1],ideal=[1])),
 ('topsis',dict(costs=[[0,1],[1,0]],weights=[0,0])),
 ('promethee',dict(costs=[[0],[1]],weights=[1],indifference=[1],preference=[1])),
 ('electre',dict(costs=[[0],[1]],weights=[1],veto=[-1],concordance_numerator=1,concordance_denominator=2)),
 ('weight_grid',dict(costs=[[0,1],[1,0]],units=17)),
 ('evsi',dict(payoffs=[[0,1]],prior_weights=[1,1],signal_weights=[[1,0],[0,2]],scale=2,information_cost=0)),
 ('profiles',dict(costs=[[0,1]],thresholds=[rat(1,1)])),
 ('profiles',dict(costs=[[1,2]],thresholds=[rat(1,1),rat(2,2)])),
]
def fixture():
    d=json.loads((root/'input.json').read_bytes());e=json.loads((root/'expected.json').read_bytes())
    for key,_,ports in OPS:exact(ORACLE[key]({k:d[field(key,k)] for k in ports}),e[key])
    exact(e['hypervolume']['hypervolume'],'12')
    exact(e['hypervolume']['contributions'][0]['exclusive_volume'],'0')
    exact(e['epsilon']['additive_epsilon'],'1')
    exact(e['evsi']['evsi'],'2')
def run():
    fixture();positive=list(cases())
    for key,d in positive:ORACLE[key](d)
    if sys.argv[1:]==['--oracle-only']:print(f'PASS independent decision fixture and {len(positive)} case oracles; native not executed');return
    binary=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(binary.read_bytes()).hexdigest()==sys.argv[2]
    def cli(cmd,f,i,ok):
        p=subprocess.run([str(binary),cmd,str(f),'--input',str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
        if ok:assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr);return p.stdout
        assert p.returncode!=0 and not p.stdout,(p.returncode,p.stdout)
    a,b=[cli(cmd,root/f,root/'input.json',True) for cmd,f in [('run','formula.json'),('run-text','formula.loom')]];assert a==b;exact(json.loads(a),json.loads((root/'expected.json').read_bytes()))
    defs={k:(op,ps) for k,op,ps in OPS}
    with tempfile.TemporaryDirectory(prefix='atomloom-decision74-') as t:
        p=Path(t);j=p/'f.json';l=p/'f.loom';i=p/'input.json'
        def check(key,d,ok):
            op,ps=defs[key];j.write_text(json.dumps(dict(schema=1,name='decision_demo',inputs=ps,steps=[dict(id='answer',use=op+'@1.0.0',**{'with':{k:{'ref':'inputs.'+k} for k in ps}})],outputs={'answer':{'ref':'steps.answer'}})))
            l.write_text('loom 1; formula decision_demo; '+' '.join(f'input {k}: {v};' for k,v in ps.items())+' let answer = '+op+'@1.0.0('+','.join(k+'=$inputs.'+k for k in ps)+'); output answer=$steps.answer;')
            i.write_text(json.dumps(d));a,b=[cli(cmd,f,i,ok) for cmd,f in [('run',j),('run-text',l)]]
            if ok:assert a==b;exact(json.loads(a),dict(answer=ORACLE[key](d)))
        for key,d in positive:check(key,d,True)
        for key,d in BAD:check(key,d,False)
    print(f'PASS exact 11-op fixture, {len(positive)} dual-DSL positive and {len(BAD)} whole refusals')
if __name__=='__main__':run()
