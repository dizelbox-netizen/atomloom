"""Independent finite synthetic scheduling references; no real resources."""
from pathlib import Path
from itertools import product, permutations, combinations
from math import lcm
import hashlib,json,random,subprocess,sys,tempfile
ROOT=Path(__file__).resolve().parent
OPS=[
('support','optimization.enumerate_resource_calendar_start_support_int',dict(tasks='records',capacity='array'),'p105Support'),
('overtime','optimization.minimum_resource_calendar_overtime_cost_int',dict(tasks='records',base='array',extra='array',rates='array'),'p105Overtime'),
('early','optimization.minimum_weighted_earliness_tardiness_calendar_int',dict(jobs='records',horizon='int64'),'p105EarlyLate'),
('open','optimization.minimum_open_shop_makespan_int',dict(durations='array'),'p105Open'),
('blocking','optimization.minimum_blocking_flow_shop_permutation_makespan_int',dict(durations='array'),'p105Blocking'),
('regret','optimization.minimum_job_sequence_scenario_regret_int',dict(durations='array',weights='array'),'p105Regret'),
('batch','optimization.minimum_family_batch_changeover_completion_int',dict(jobs='records',capacity='int64',initial_setup='array',setup='array'),'p105Batch'),
('periodic','optimization.find_periodic_phase_collision_free_int',dict(tasks='records'),'p105Periodic'),
('replan','optimization.minimum_replanning_start_deviation_int',dict(tasks='records',capacity='array',baseline='array',weights='array',frozen='array'),'p105Replan'),
('conflict','optimization.find_deletion_minimal_calendar_task_conflict_int',dict(tasks='records',capacity='array'),'p105Conflict'),
('restart','optimization.minimum_preemptive_slot_restart_cost_int',dict(jobs='records',slot_costs='array'),'p105Restart')]
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys()
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def plans(tasks,capacity,active=None):
    active=set(range(len(tasks))) if active is None else set(active)
    domains=[range(t['earliest'],t['latest']+1) if i in active else [-1] for i,t in enumerate(tasks)]
    for s in product(*domains):
        if any(s[j]+tasks[j]['duration']>s[i] for i in active for j in tasks[i]['predecessors'] if j in active):continue
        load=[[sum(tasks[i]['demands'][r] for i in active if s[i]<=t<s[i]+tasks[i]['duration']) for t in range(len(capacity[r]))] for r in range(len(capacity))]
        if all(x<=y for a,b in zip(load,capacity) for x,y in zip(a,b)):yield list(s),load
def support(d):
    z=list(plans(d['tasks'],d['capacity']));n=len(d['tasks'])
    return dict(feasible=bool(z),schedule_count=len(z),supports=[sorted({s[i] for s,_ in z}) for i in range(n)],witness=z[0][0] if z else None)
def overtime(d):
    cap=[[x+y for x,y in zip(a,b)] for a,b in zip(d['base'],d['extra'])];z=[]
    for s,L in plans(d['tasks'],cap):
        O=[[max(x-y,0) for x,y in zip(a,b)] for a,b in zip(L,d['base'])];cost=sum(x*y for a,b in zip(O,d['rates']) for x,y in zip(a,b));z.append((cost,s,O))
    if not z:return dict(feasible=False,cost=None,starts=None,overtime=None)
    cost,s,o=min(z);return dict(feasible=True,cost=cost,starts=s,overtime=o)
def early(d):
    jobs=d['jobs'];h=d['horizon'];z=[]
    for s in product(*(range(j['release'],h-j['duration']+1) for j in jobs)):
        sets=[set(range(t,t+j['duration'])) for t,j in zip(s,jobs)]
        if any(a&b for a,b in combinations(sets,2)):continue
        cost=sum(max(j['due']-t-j['duration'],0)*j['early_cost']+max(t+j['duration']-j['due'],0)*j['late_cost'] for t,j in zip(s,jobs));z.append((cost,s))
    if not z:return dict(feasible=False,cost=None,starts=None)
    c,s=min(z);return dict(feasible=True,cost=c,starts=list(s))
def open_shop(d):
    p=d['durations'];n=len(p);m=len(p[0]);h=sum(map(sum,p));best=None
    # Tiny oracle: enumerate actual operation start times, not resource/job orders.
    for H in range(max(max(map(sum,p)),max(sum(p[i][j] for i in range(n)) for j in range(m))),h+1):
        for starts in product(*(range(H-p[i][j]+1) for i in range(n) for j in range(m))):
            slots=[set(range(starts[i*m+j],starts[i*m+j]+p[i][j])) for i in range(n) for j in range(m)]
            if any(slots[a]&slots[b] for a,b in combinations(range(n*m),2) if a//m==b//m or a%m==b%m):continue
            best=starts;break
        if best is not None:return dict(makespan=H,starts=[list(best[i*m:(i+1)*m]) for i in range(n)])
def blocking_sim(p,order):
    n,m=len(p),len(p[0]);s=[[None]*m for _ in p];d=[[None]*m for _ in p];active=[None]*m;end=[None]*m;pos=0;t=0
    # Discrete event tick reference: release last then transfer from right to left;
    # upstream holds completed operation until downstream becomes free.
    while any(v is None for v in (d[j][-1] for j in range(n))):
        for k in range(m-1,-1,-1):
            j=active[k]
            if j is None or end[k]>t:continue
            if k+1==m or active[k+1] is None:
                d[j][k]=t;active[k]=None
                if k+1<m:active[k+1]=j;s[j][k+1]=t;end[k+1]=t+p[j][k+1]
        if active[0] is None and pos<n:
            j=order[pos];pos+=1;active[0]=j;s[j][0]=t;end[0]=t+p[j][0]
        t+=1
        assert t<=sum(map(sum,p))+1
    return max(r[-1] for r in d),s,d
def blocking(d):
    p=d['durations'];z=[]
    for order in permutations(range(len(p))):
        t,s,x=blocking_sim(p,order);z.append((t,order,s,x))
    t,order,s,x=min(z);return dict(makespan=t,order=list(order),starts=s,departures=x)
def regret(d):
    durations=d['durations'];weights=d['weights'];N=len(weights)
    def cost(seq,row):
        return sum(weights[j]*sum(row[k] for k in seq[:i+1]) for i,j in enumerate(seq))
    orders=list(permutations(range(N)));opt=[min(cost(o,p) for o in orders) for p in durations]
    z=[]
    for o in orders:
        r=[cost(o,p)-c for p,c in zip(durations,opt)];z.append((max(r),o,r))
    a,o,r=min(z);return dict(order=list(o),scenario_optima=opt,regrets=r,worst_regret=a)
def batch(d):
    jobs=d['jobs'];n=len(jobs);cand=[]
    def rec(remaining,last,t,rows,masks):
        if not remaining:cand.append((t,tuple(masks),rows));return
        for k in range(1,min(d['capacity'],len(remaining))+1):
            for ids in combinations(sorted(remaining),k):
                f=jobs[ids[0]]['family']
                if any(jobs[i]['family']!=f for i in ids):continue
                start=t+(d['initial_setup'][f] if last is None else d['setup'][last][f]);end=start+max(jobs[i]['duration'] for i in ids)
                rec(remaining-set(ids),f,end,rows+[dict(jobs=list(ids),family=f,setup_start=t,start=start,end=end)],masks+[sum(1<<i for i in ids)])
    rec(set(range(n)),None,0,[],[]);t,_,rows=min(cand,key=lambda z:z[:2]);return dict(makespan=t,batches=rows)
def periodic(d):
    tasks=d['tasks'];h=lcm(*(t['period'] for t in tasks));valid=[]
    for phases in product(*(sorted(t['phases']) for t in tasks)):
        # Construct repeated half-open intervals including one wrap-around occurrence.
        busy=[]
        for ph,t in zip(phases,tasks):
            slots={q%h for k in range(h//t['period']) for q in range(ph+k*t['period'],ph+k*t['period']+t['duration'])};busy.append(slots)
        if not any(a&b for a,b in combinations(busy,2)):valid.append(list(phases))
    return dict(feasible=bool(valid),assignment_count=len(valid),hyperperiod=h,phases=valid[0] if valid else None)
def replan(d):
    z=[]
    for s,_ in plans(d['tasks'],d['capacity']):
        if any(f and x!=y for f,x,y in zip(d['frozen'],s,d['baseline'])):continue
        z.append((sum(abs(x-y)*w for x,y,w in zip(s,d['baseline'],d['weights'])),s))
    if not z:return dict(feasible=False,cost=None,starts=None)
    c,s=min(z);return dict(feasible=True,cost=c,starts=s)
def conflict(d):
    tasks=d['tasks'];cap=d['capacity'];ids=set(range(len(tasks)))
    if next(plans(tasks,cap,ids),None) is not None:return dict(feasible=True,conflict=[])
    for i in range(len(tasks)):
        if next(plans(tasks,cap,ids-{i}),None) is None:ids.remove(i)
    assert next(plans(tasks,cap,ids),None) is None
    assert all(next(plans(tasks,cap,ids-{i}),None) is not None for i in ids)
    return dict(feasible=False,conflict=sorted(ids))
def restart(d):
    jobs=d['jobs'];h=len(d['slot_costs']);z=[]
    for s in product(range(-1,len(jobs)),repeat=h):
        if any(s.count(j)!=x['work'] or any(not x['release']<=t<x['deadline'] for t,a in enumerate(s) if a==j) for j,x in enumerate(jobs)):continue
        seg=[sum(a==j and (t==0 or s[t-1]!=j) for t,a in enumerate(s)) for j in range(len(jobs))]
        c=sum(d['slot_costs'][t] for t,a in enumerate(s) if a>=0)+sum(n*x['activation_cost'] for n,x in zip(seg,jobs));z.append((c,s,seg))
    if not z:return dict(feasible=False,cost=None,timeline=None,segments=None)
    c,s,seg=min(z);return dict(feasible=True,cost=c,timeline=list(s),segments=seg)
FNS=[support,overtime,early,open_shop,blocking,regret,batch,periodic,replan,conflict,restart]
def task(d,lo,hi,needs,pred=()):return dict(duration=d,earliest=lo,latest=hi,demands=needs,predecessors=list(pred))
T=[task(2,0,2,[1,1]),task(1,0,3,[1,0]),task(1,1,3,[0,1],[0])]
C=[[1,1,1,1],[1,0,1,1]]
def ej(d,r,due,a,b):return dict(duration=d,release=r,due=due,early_cost=a,late_cost=b)
def bj(f,d):return dict(family=f,duration=d)
def pj(p,d,ph):return dict(period=p,duration=d,phases=ph)
def rj(w,a,b,c):return dict(work=w,release=a,deadline=b,activation_cost=c)
FIX=[
 dict(tasks=T,capacity=C),dict(tasks=T,base=[[1,0,1,1],[1,0,1,1]],extra=[[1]*4,[1]*4],rates=[[3,2,1,3],[3,4,2,1]]),
 dict(jobs=[ej(1,0,4,4,3),ej(2,0,2,1,2)],horizon=5),
 dict(durations=[[2,1],[1,2]]),dict(durations=[[2,1,2],[1,3,1],[2,2,1]]),
 dict(durations=[[2,1,4],[1,4,1],[2,2,1]],weights=[2,3,1]),
 dict(jobs=[bj(0,2),bj(0,3),bj(1,1)],capacity=2,initial_setup=[1,2],setup=[[0,3],[1,0]]),
 dict(tasks=[pj(4,1,[0,1]),pj(2,1,[0,1])]),
 dict(tasks=[task(1,0,3,[1]),task(1,0,3,[1]),task(1,0,3,[1])],capacity=[[1,1,1,1]],baseline=[0,0,1],weights=[3,1,2],frozen=[True,False,False]),
 dict(tasks=[task(2,0,0,[1]),task(2,1,1,[1]),task(1,3,3,[1])],capacity=[[1,1,1,1]]),
 dict(jobs=[rj(2,0,5,3),rj(1,1,4,1)],slot_costs=[1,7,1,1,7])
]
def generated():
    rng=random.Random(105)
    for j in range(10):
        tasks=[task(1,0,2,[1]),task(1,0,2,[1],[0] if j%2 else [])];cap=[[rng.randrange(2) for _ in range(3)]]
        yield 0,dict(tasks=tasks,capacity=cap)
        yield 1,dict(tasks=tasks,base=cap,extra=[[1,1,1]],rates=[[1,j,2]])
        yield 2,dict(jobs=[ej(1,0,rng.randrange(5),2,1),ej(1,j%2,rng.randrange(5),1,3)],horizon=4)
        yield 3,dict(durations=[[rng.randrange(1,3) for _ in range(2)] for _ in range(2)])
        yield 4,dict(durations=[[rng.randrange(1,4) for _ in range(3)] for _ in range(3)])
        yield 5,dict(durations=[[rng.randrange(1,4) for _ in range(3)] for _ in range(2)],weights=[1,2,j%3])
        yield 6,dict(jobs=[bj(i%2,rng.randrange(1,4)) for i in range(4)],capacity=2,initial_setup=[j%3,1],setup=[[0,1],[2,0]])
        yield 7,dict(tasks=[pj(4,1+j%2,[0,1,2]),pj(2,1,[0,1])])
        yield 8,dict(tasks=tasks,capacity=cap,baseline=[0,1],weights=[1,3],frozen=[bool(j%2),False])
        yield 9,dict(tasks=tasks,capacity=cap)
        yield 10,dict(jobs=[rj(2,0,4,j%3),rj(1,1,4,2)],slot_costs=[rng.randrange(4) for _ in range(4)])
def refusals():
    return [
        (0,dict(tasks=[task(1,0,1,[1],[1]),task(1,0,1,[1],[0])],capacity=[[1,1]])),
        (1,dict(tasks=T,base=C,extra=[[1]],rates=C)),
        (2,dict(jobs=[ej(1,0,1,-1,1)],horizon=2)),
        (3,dict(durations=[[1,0]])),
        (4,dict(durations=[[1]])),
        (5,dict(durations=[[1,2]],weights=[1])),
        (6,dict(jobs=[bj(0,1)],capacity=1,initial_setup=[1],setup=[[0,1]])),
        (7,dict(tasks=[pj(4,1,[0,0])])),
        (8,dict(tasks=[task(1,0,1,[1])],capacity=[[1,1]],baseline=[0],weights=[1],frozen=[1])),
        (9,dict(tasks=[task(1,0,1,[1],[0]),task(1,0,1,[1])],capacity=[[1,1]])),
        (10,dict(jobs=[rj(1,0,1,-1)],slot_costs=[0])),
    ]
def main():
    inp=json.loads((ROOT/'input.json').read_text());expected=json.loads((ROOT/'expected.json').read_text())
    exact(inp,{n+'_'+k:v for (n,_,_,_),d in zip(OPS,FIX) for k,v in d.items()})
    for i,(n,_,_,_) in enumerate(OPS):exact(FNS[i](FIX[i]),expected[n])
    assert expected['support']['schedule_count']==0 and expected['overtime']['cost']==6
    assert expected['early']==dict(feasible=True,cost=0,starts=[3,0])
    assert expected['open']['makespan']==3 and expected['blocking']['makespan']==9
    assert expected['regret']['worst_regret']==4 and expected['batch']['makespan']==7
    assert expected['periodic']['assignment_count']==2 and expected['replan']['cost']==2
    assert expected['conflict']['conflict']==[0,1] and expected['restart']['cost']==10
    refs=[(i,d,FNS[i](d)) for i,d in generated()];assert len(refs)==110
    print('Independent finite synthetic planning oracle: 11 fixture +',len(refs),'generated; 11 native refusal fixtures prepared')
    if sys.argv[1:]==['--oracle-only']:return
    cli=Path(sys.argv[1]).resolve();assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30)
    with tempfile.TemporaryDirectory(prefix='planning105-proof-') as td:
        td=Path(td);i=td/'input.json';j=td/'formula.json';l=td/'formula.loom'
        a=call('run-text',ROOT/'formula.loom','--input',ROOT/'input.json');b=call('run',ROOT/'formula.json','--input',ROOT/'input.json')
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a,b);exact(json.loads(a.stdout),expected)
        for ix,d,w,bad in [(ix,d,w,False) for ix,d,w in refs]+[(ix,d,None,True) for ix,d in refusals()]:
            n,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='planning_'+n,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
            l.write_text('loom 1; formula planning_'+n+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
            a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
            if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
            else:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
    print('Native dual DSL PASS')
if __name__=='__main__':main()
