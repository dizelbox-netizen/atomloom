"""Independent finite survival and reliability oracles."""
from pathlib import Path
from fractions import Fraction as F
import hashlib,itertools,json,random,subprocess,sys,tempfile
from functools import lru_cache
root=Path(__file__).resolve().parent
OPS=[
 ('truncated','metrics.left_truncated_product_limit_int',dict(observations='records')),
 ('mcf','metrics.recurrent_event_mean_cumulative_int',dict(subjects='records')),
 ('multistate','metrics.multistate_aalen_johansen_int',dict(histories='records',state_count='int64')),
 ('actuarial','metrics.grouped_actuarial_life_table_int',dict(initial='int64',intervals='records')),
 ('trend','metrics.laplace_repair_event_trend_int',dict(ticks='array',horizon='int64')),
 ('renewal','probability.discrete_renewal_count_pmf_int',dict(lifetimes='records',horizon='int64')),
 ('replacement','optimization.minimum_age_replacement_cost_rate_int',dict(lifetimes='records',ages='array',preventive_cost='int64',failure_cost='int64')),
 ('network','probability.common_cause_network_reliability_int',dict(node_count='int64',source='int64',target='int64',edges='records',common_causes='records',scale='int64')),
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
def product(x):
    r=1
    for v in x:r*=v
    return r
def truncated(d):
    a=d['observations'];ticks=sorted({r['exit'] for r in a});factors=[];out=[]
    for t in ticks:
        risk=[r for r in a if r['entry']<t<=r['exit']];events=[r for r in risk if r['exit']==t and r['event']];c=sum(r['exit']==t and not r['event'] for r in risk)
        factors.append(F(len(risk)-len(events),len(risk)))
        out.append(dict(tick=t,at_risk=len(risk),events=len(events),censored=c,survival=str(product(factors))))
    return out
def mcf(d):
    a=d['subjects'];ticks=sorted({t for r in a for t in r['events']}|{r['end'] for r in a});out=[]
    for t in ticks:
        risk=sum(r['end']>=t for r in a);events=sum(r['events'].count(t) for r in a);c=sum(r['end']==t for r in a)
        value=sum((F(1,sum(u['end']>=v for u in a)) for r in a for v in r['events'] if v<=t),F(0))
        out.append(dict(tick=t,at_risk=risk,events=events,censored=c,mean_cumulative=str(value)))
    return out
def multistate(d):
    n=d['state_count'];a=d['histories'];ticks=sorted({r['tick'] for h in a for r in h['transitions']});out=[];p=[[F(i==j) for j in range(n)] for i in range(n)]
    for t in ticks:
        risk=[h for h in a if h['end']>=t];before=[]
        for h in risk:
            prev=[r['to'] for r in h['transitions'] if r['tick']<t];before.append(prev[-1] if prev else h['start_state'])
        counts=[before.count(i) for i in range(n)];events=[[0]*n for _ in range(n)]
        for i,h in zip(before,risk):
            for r in h['transitions']:
                if r['tick']==t:events[i][r['to']]+=1
        # Flow update directly, not matrix multiplication.
        q=[row[:] for row in p]
        for i in range(n):
            for j in range(n):
                if i==j or not events[i][j]:continue
                for start in range(n):
                    moved=p[start][i]*F(events[i][j],counts[i]);q[start][i]-=moved;q[start][j]+=moved
        p=q
        assert all(sum(row)==1 for row in p)
        out.append(dict(tick=t,at_risk_by_state=counts,transitions=events,product=[[str(v) for v in row] for row in p]))
    return out
def actuarial(d):
    r=d['initial'];intervals=d['intervals'];last=0;factors=[];out=[]
    for j,row in enumerate(intervals):
        risk=r-sum(x['events']+x['censored'] for x in intervals[:j]);effective=risk-F(row['censored'],2);f=1-F(row['events'])/effective;factors.append(f)
        out.append(dict(start=last,end=row['end'],at_risk=risk,effective_at_risk=str(effective),interval_survival=str(f),survival=str(product(factors))));last=row['end']
    return out
def trend(d):
    x,h=d['ticks'],d['horizon'];mean=F(sum(x),len(x));v=F(h*h,12*len(x));deviation=mean-F(h,2)
    return dict(sign=(deviation>0)-(deviation<0),statistic_squared=str(deviation**2/v),mean_tick=str(mean))
def renewal(d):
    h=d['horizon'];z=d['lifetimes'];s=sum(x['weight'] for x in z);a=[(x['duration'],F(x['weight'],s)) for x in z];minimum=min(t for t,w in a)
    @lru_cache(None)
    def count(t):
        # First lifetime conditioning; terminal tail determines zero count.
        out=[F(0)]*(t//minimum+1)
        for v,w in a:
            if v>t:out[0]+=w
            else:
                for i,p in enumerate(count(t-v)):out[i+1]+=w*p
        return tuple(out)
    pmf=count(h);exact(sum(pmf),F(1));return dict(pmf=[dict(count=k,probability=str(p)) for k,p in enumerate(pmf)],expected_count=str(sum(k*p for k,p in enumerate(pmf))))
def replacement(d):
    z=d['lifetimes'];s=sum(x['weight'] for x in z);a=[(x['duration'],F(x['weight'],s)) for x in z];out=[];best=None
    for age in sorted(d['ages']):
        f=sum((w for t,w in a if t<=age),F(0));cost=f*d['failure_cost']+(1-f)*d['preventive_cost'];dt=sum(min(t,age)*w for t,w in a);rate=cost/dt
        out.append(dict(age=age,failure_probability=str(f),expected_cycle_cost=str(cost),expected_cycle_duration=str(dt),cost_rate=str(rate)))
        if best is None or (rate,age)<best:best=(rate,age)
    return dict(best_age=best[1],best_cost_rate=str(best[0]),candidates=out)
def network(d):
    es,sh,s=d['edges'],d['common_causes'],d['scale'];n=d['node_count'];mass=F(0);total=F(0);count=0
    for el in itertools.product((0,1),repeat=len(es)):
        for shock in itertools.product((0,1),repeat=len(sh)):
            count+=1;w=product(F(x['up_weight'] if b else s-x['up_weight'],s) for x,b in zip(es,el))*product(F(x['failure_weight'] if b else s-x['failure_weight'],s) for x,b in zip(sh,shock));total+=w
            failed={i for c,b in zip(sh,shock) if b for i in c['edges']};active=[(e['from'],e['to']) for i,e in enumerate(es) if el[i] and i not in failed]
            def path(cur,visited):
                if cur==d['target']:return True
                return any(path(v,visited|{v}) for v in range(n) if v not in visited and ((cur,v) in active or (v,cur) in active))
            if path(d['source'],{d['source']}):mass+=w
    exact(total,F(1));return dict(reliability=str(mass),enumerated_states=count)
ORACLE=dict(truncated=truncated,mcf=mcf,multistate=multistate,actuarial=actuarial,trend=trend,renewal=renewal,replacement=replacement,network=network)
def obs(a,b,e):return dict(entry=a,exit=b,event=e)
def sub(end,*ticks):return dict(end=end,events=list(ticks))
def hist(start,end,*tr):return dict(start_state=start,end=end,transitions=[dict(tick=t,to=s) for t,s in tr])
def life(*xs):return [dict(duration=t,weight=w) for t,w in xs]
def edge(a,b,w):return {'from':a,'to':b,'up_weight':w}
def shock(w,*es):return dict(failure_weight=w,edges=list(es))
def cases():
    rng=random.Random(66001);hi=(1<<63)-1
    for k in range(10):
        o=[obs(a,b,bool(rng.randrange(2))) for a,b in [(0,3),(1,3),(2,4),(3,5),(0,5),(2,7)]]
        yield 'truncated',dict(observations=o)
        subjects=[sub(end,*sorted(rng.randrange(end+1) for _ in range(k%4))) for end in [2,4,5,7]]
        yield 'mcf',dict(subjects=subjects)
        histories=[]
        for i in range(4):
            s=i%3;tr=[];state=s
            for t in sorted(rng.sample(range(1,6),k%4)):
                state=(state+rng.randrange(1,3))%3;tr.append((t,state))
            histories.append(hist(s,5+i%2,*tr))
        yield 'multistate',dict(histories=histories,state_count=3)
        yield 'actuarial',dict(initial=20,intervals=[dict(end=j+1,events=rng.randrange(0,3),censored=rng.randrange(0,3)) for j in range(4)])
        yield 'trend',dict(ticks=sorted(rng.randrange(11) for _ in range(1+k%5)),horizon=10)
        z=life((1,1+k%3),(3,2),(5,1))
        yield 'renewal',dict(lifetimes=z,horizon=k)
        yield 'replacement',dict(lifetimes=z,ages=[5,1,3,2],preventive_cost=k%4,failure_cost=4)
        yield 'network',dict(node_count=4,source=0,target=3,edges=[edge(0,1,rng.randrange(5)),edge(1,3,rng.randrange(5)),edge(0,2,rng.randrange(5)),edge(2,3,rng.randrange(5))],common_causes=[shock(rng.randrange(5),0,2),shock(rng.randrange(5),1,2)],scale=4)
    yield 'truncated',dict(observations=[obs(0,1,True),obs(1,hi,False),obs(0,hi,True)])
    yield 'mcf',dict(subjects=[sub(0,0,0),sub(hi,hi)])
    yield 'multistate',dict(histories=[hist(0,1,(1,1)),hist(1,1,(1,0)),hist(0,2,(2,1))],state_count=2)
    yield 'actuarial',dict(initial=hi,intervals=[dict(end=hi,events=1,censored=hi-1)])
    yield 'trend',dict(ticks=[0,hi],horizon=hi)
    yield 'renewal',dict(lifetimes=life((1,hi),(hi,hi)),horizon=4)
    yield 'renewal',dict(lifetimes=life((hi,hi)),horizon=0)
    yield 'replacement',dict(lifetimes=life((hi,hi),(1,hi)),ages=[hi,1],preventive_cost=hi,failure_cost=hi)
    yield 'replacement',dict(lifetimes=life((2,1)),ages=[5,2],preventive_cost=0,failure_cost=0)
    yield 'network',dict(node_count=2,source=0,target=1,edges=[edge(0,1,4)],common_causes=[shock(4,0)],scale=4)
    yield 'network',dict(node_count=2,source=0,target=1,edges=[],common_causes=[],scale=1)
BAD=[
 ('truncated',dict(observations=[obs(1,1,True)])),
 ('truncated',dict(observations=[obs(0,1,1)])),
 ('mcf',dict(subjects=[sub(2,1,0)])),
 ('mcf',dict(subjects=[sub(2,3)])),
 ('multistate',dict(histories=[hist(0,2,(1,1),(1,0))],state_count=2)),
 ('multistate',dict(histories=[hist(0,2,(1,0))],state_count=2)),
 ('actuarial',dict(initial=2,intervals=[dict(end=1,events=1,censored=2)])),
 ('trend',dict(ticks=[1],horizon=0)),
 ('renewal',dict(lifetimes=life((0,1)),horizon=1)),
 ('renewal',dict(lifetimes=life((1,1)),horizon=129)),
 ('replacement',dict(lifetimes=life((1,1)),ages=[2,2],preventive_cost=1,failure_cost=2)),
 ('network',dict(node_count=2,source=0,target=1,edges=[edge(0,1,1)],common_causes=[shock(1,1)],scale=1)),
]
def fixture():
    d=json.loads((root/'input.json').read_bytes());e=json.loads((root/'expected.json').read_bytes())
    for key,_,ports in OPS:exact(ORACLE[key]({k:d[k] for k in ports}),e[key])
    exact(e['truncated'][0]['at_risk'],2);exact(e['truncated'][0]['survival'],'1/2')
    exact(e['mcf'][-1]['mean_cumulative'],'5/2')
    exact(e['renewal']['pmf'],[dict(count=0,probability='0'),dict(count=1,probability='3/4'),dict(count=2,probability='1/8'),dict(count=3,probability='1/8')])
    exact(e['network']['reliability'],'3/8')
def run():
    fixture();positive=list(cases())
    for key,d in positive:ORACLE[key](d)
    if sys.argv[1:]==['--oracle-only']:print(f'PASS independent survival/reliability fixture and {len(positive)} case oracles; native not executed');return
    binary=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(binary.read_bytes()).hexdigest()==sys.argv[2]
    def cli(cmd,f,i,ok):
        p=subprocess.run([str(binary),cmd,str(f),'--input',str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
        if ok:assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr);return p.stdout
        assert p.returncode!=0 and not p.stdout,(p.returncode,p.stdout)
    a,b=[cli(cmd,root/f,root/'input.json',True) for cmd,f in [('run','formula.json'),('run-text','formula.loom')]];assert a==b;exact(json.loads(a),json.loads((root/'expected.json').read_bytes()))
    defs={k:(op,ps) for k,op,ps in OPS}
    with tempfile.TemporaryDirectory(prefix='atomloom-reliability66-') as t:
        p=Path(t);j=p/'f.json';l=p/'f.loom';i=p/'input.json'
        def check(key,d,ok):
            op,ps=defs[key];j.write_text(json.dumps(dict(schema=1,name='reliability_demo',inputs=ps,steps=[dict(id='answer',use=op+'@1.0.0',**{'with':{k:{'ref':'inputs.'+k} for k in ps}})],outputs={'answer':{'ref':'steps.answer'}})))
            l.write_text('loom 1; formula reliability_demo; '+' '.join(f'input {k}: {v};' for k,v in ps.items())+' let answer = '+op+'@1.0.0('+','.join(k+'=$inputs.'+k for k in ps)+'); output answer=$steps.answer;')
            i.write_text(json.dumps(d));a,b=[cli(cmd,f,i,ok) for cmd,f in [('run',j),('run-text',l)]]
            if ok:assert a==b;exact(json.loads(a),dict(answer=ORACLE[key](d)))
        for key,d in positive:check(key,d,True)
        for key,d in BAD:check(key,d,False)
    print(f'PASS exact 8-op fixture, {len(positive)} dual-DSL positive and {len(BAD)} whole refusals')
if __name__=='__main__':run()
