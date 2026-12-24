"""Independent finite synthetic queue/model references. No actual dispatch."""
from pathlib import Path
from fractions import Fraction as F
from itertools import product
from collections import defaultdict
import random,json,sys,subprocess,tempfile,hashlib
ROOT=Path(__file__).resolve().parent
OPS=[
 ('mlf','queue.replay_multilevel_feedback_ticks_int',dict(jobs='records',quanta='array',horizon='int64'),'q111MLF'),
 ('srpt','queue.replay_shortest_remaining_ticks_int',dict(jobs='records',horizon='int64'),'q111SRPT'),
 ('fork','queue.replay_fork_join_fifo_branches_int',dict(jobs='records',branches='int64'),'q111Fork'),
 ('poll','queue.replay_gated_cyclic_polling_int',dict(jobs='records',queues='int64',switch_ticks='int64',horizon='int64'),'q111Poll'),
 ('bulk','queue.replay_bulk_service_timeout_int',dict(arrivals='array',capacity='int64',timeout='int64',service='int64',horizon='int64'),'q111Bulk'),
 ('hedge','queue.replay_hedged_fifo_cancel_int',dict(jobs='records',horizon='int64'),'q111Hedge'),
 ('age','queue.delivered_age_sawtooth_integral_int',dict(deliveries='records',initial_generation='int64',horizon='int64'),'q111Age'),
 ('buffer','queue.finite_batch_buffer_distribution_int',dict(arrivals='array',capacity='int64',service='int64',initial='int64',steps='int64'),'q111Buffer'),
 ('renew','probability.alternating_renewal_availability_int',dict(uptime='array',downtime='array',horizon='int64'),'q111Renew'),
 ('repair','probability.shared_repair_pool_count_distribution_int',dict(components='int64',repairers='int64',initial_failed='int64',failure_weight='int64',repair_weight='int64',scale='int64',steps='int64'),'q111Repair'),
 ('spare','probability.ordered_cold_spare_mission_int',dict(lifetimes='array',switch_weights='array',scale='int64',horizon='int64'),'q111Spare')]
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys()
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def job(a,s):return dict(arrival=a,service=s)
def clockresult(d,trace,done,work):
    return dict(timeline=trace,jobs=[dict(ordinal=i,completion=done[i],remaining=j['service']-work[i]) for i,j in enumerate(d['jobs'])])
def mlf(d):
    # Global ordered tickets rather than queue lists: reconsider all arrived jobs each tick.
    j=d['jobs'];n=len(j);ticket=[None]*n;level=[0]*n;used=[0]*n;work=[0]*n;done=[None]*n;trace=[];serial=0
    for t in range(d['horizon']):
        for i,z in enumerate(j):
            if z['arrival']==t:ticket[i]=serial;serial+=1
        choices=[i for i in range(n) if ticket[i] is not None and done[i] is None]
        if not choices:trace.append(None);continue
        i=min(choices,key=lambda i:(level[i],ticket[i]));trace.append(dict(ordinal=i,level=level[i]));work[i]+=1;used[i]+=1
        if work[i]==j[i]['service']:done[i]=t+1
        elif used[i]==d['quanta'][level[i]]:
            level[i]=min(level[i]+1,len(d['quanta'])-1);used[i]=0;ticket[i]=serial;serial+=1
    return clockresult(d,trace,done,work)
def srpt(d):
    j=d['jobs'];trace=[];work=[0]*len(j);done=[None]*len(j)
    for t in range(d['horizon']):
        z=sorted((x['service']-work[i],x['arrival'],i) for i,x in enumerate(j) if x['arrival']<=t and work[i]<x['service'])
        i=z[0][2] if z else None;trace.append(i)
        if i is not None:
            work[i]+=1
            if work[i]==j[i]['service']:done[i]=t+1
    return clockresult(d,trace,done,work)
def fork(d):
    j=d['jobs'];order=sorted(range(len(j)),key=lambda i:(j[i]['arrival'],i));out=[]
    # Lindley max-over-prefix expression rather than recursive free clocks.
    for i,x in enumerate(j):
        pos=order.index(i);c=[]
        for k in range(d['branches']):
            c.append(max(j[order[l]]['arrival']+sum(j[u]['services'][k] for u in order[l:pos+1]) for l in range(pos+1)))
        out.append(dict(ordinal=i,starts=[b-a for a,b in zip(x['services'],c)],completions=c,join=max(c)))
    return dict(jobs=out)
def poll(d):
    j=d['jobs'];h=d['horizon'];trace=[None]*h;work=[0]*len(j);done=[None]*len(j);t=0;q=0
    # Advance whole gated visits and switch intervals, not individual simulated polling ticks.
    while t<h:
        gate=sorted((x['arrival'],i) for i,x in enumerate(j) if x['queue']==q and x['arrival']<=t and done[i] is None)
        for _,i in gate:
            n=min(h-t,j[i]['service']);trace[t:t+n]=[dict(queue=q,ordinal=i)]*n;work[i]+=n;t+=n
            if n==j[i]['service']:done[i]=t
            if t==h:break
        t+=d['switch_ticks'];q=(q+1)%d['queues']
    return clockresult(d,trace,done,work)
def bulk(d):
    a=d['arrivals'];h=d['horizon'];left=sorted(range(len(a)),key=lambda i:(a[i],i));b=[];done=[None]*len(a);free=0
    while left:
        # Next threshold or oldest timeout, constrained by prior completion and arrivals.
        threshold=a[left[d['capacity']-1]] if len(left)>=d['capacity'] else h+300
        start=max(free,min(threshold,a[left[0]]+d['timeout']))
        if start>=h:break
        selected=[i for i in left if a[i]<=start][:d['capacity']];assert selected
        free=start+d['service'];b.append(dict(start=start,end=free,ordinals=selected));left=left[len(selected):]
        for i in selected:
            if free<=h:done[i]=free
    return dict(batches=b,jobs=[dict(ordinal=i,completion=v) for i,v in enumerate(done)])
def hedge(d):
    j=d['jobs'];h=d['horizon'];n=len(j);done=[None]*n;winner=[None]*n;work=[[0,0] for _ in j];trace=[]
    # Each server picks earliest attempt release among unfinished eligible jobs.
    for t in range(h):
        selected=[]
        for k in range(2):
            choices=[(x['arrival']+(x['delay'] if k else 0),i) for i,x in enumerate(j) if done[i] is None and x['arrival']+(x['delay'] if k else 0)<=t]
            i=min(choices)[1] if choices else None;selected.append(i)
            if i is not None:work[i][k]+=1
        trace.append(selected)
        for k,i in enumerate(selected):
            if i is not None and done[i] is None and work[i][k]==j[i][['primary','secondary'][k]]:done[i]=t+1;winner[i]=k
    return dict(jobs=[dict(ordinal=i,completion=done[i],winner=winner[i],work=work[i]) for i in range(n)],timeline=trace)
def age(d):
    h=d['horizon'];j=d['deliveries'];g=d['initial_generation'];fresh=[];stale=[]
    order=sorted(range(len(j)),key=lambda i:(j[i]['delivery'],i))
    for i in order:
        if j[i]['generation']>g:fresh.append(i);g=j[i]['generation']
        else:stale.append(i)
    integral=sum(F(2*t+1,2)-max([d['initial_generation']]+[x['generation'] for x in j if x['delivery']<=t]) for t in range(h))
    return dict(area=str(integral),mean=str(integral/h),end_age=h-g,fresh=fresh,stale=stale)
def pmf(w):return [F(x,sum(w)) for x in w]
def wire(p):return list(map(str,p))
def buffer(d):
    a=pmf(d['arrivals']);c=d['capacity'];s=d['service'];out=[]
    # Enumerate independent arrival histories (small references).
    for t in range(d['steps']+1):
        z=[F(0)]*(c+1);loss=F(0)
        for hist in product(range(len(a)),repeat=t):
            prob=F(1);q=d['initial'];l=0
            for v in hist:prob*=a[v];q=max(0,q-s)+v;l+=max(0,q-c);q=min(c,q)
            z[q]+=prob;loss+=prob*l
        out.append(dict(tick=t,pmf=wire(z),total_expected_loss=str(loss)))
    return dict(timeline=out)
def renew(d):
    u=pmf(d['uptime']);v=pmf(d['downtime']);h=d['horizon'];on=[F(0)]*(h+1)
    def visit(t,up,p):
        a=u if up else v
        for k,m in enumerate(a,1):
            end=t+k;w=p*m
            if up:
                for z in range(t,min(h+1,end)):on[z]+=w
            if end<=h and w:visit(end,not up,w)
    visit(0,True,F(1));return dict(up_probability=wire(on),first_failure_survival=wire([sum(u[t:],F(0)) for t in range(h+1)]),expected_down_ticks=str(sum((1-x for x in on[:-1]),F(0))))
def repair(d):
    # Label every component, fix first r failed labels for repair and enumerate individual coin outcomes.
    n=d['components'];r=d['repairers'];p=F(d['failure_weight'],d['scale']);q=F(d['repair_weight'],d['scale']);states={tuple(i<d['initial_failed'] for i in range(n)):F(1)};out=[]
    for t in range(d['steps']+1):
        mass=[F(0)]*(n+1)
        for a,w in states.items():mass[sum(a)]+=w
        out.append(wire(mass));next=defaultdict(F)
        for a,w in states.items():
            active=[i for i,x in enumerate(a) if not x];fixed=[i for i,x in enumerate(a) if x][:r]
            for bits in product([False,True],repeat=len(active)+len(fixed)):
                b=list(a);m=w
                for i,on in zip(active,bits):b[i]=on;m*=p if on else 1-p
                for i,on in zip(fixed,bits[len(active):]):b[i]=not on;m*=q if on else 1-q
                if m:next[tuple(b)]+=m
        states=next
    return dict(failed_count_pmf=out)
def spare(d):
    h=d['horizon'];p=[pmf(w) for w in d['lifetimes']];s=[F(w,d['scale']) for w in d['switch_weights']];live=[F(0)]*(h+1);failed=[F(0)]*(h+1)
    # Enumerate all durations and switch outcomes, then determine first termination time.
    for life in product(*(range(1,len(x)+1) for x in p)):
        for bits in product([False,True],repeat=len(s)):
            w=F(1)
            for i,x in enumerate(life):w*=p[i][x-1]
            for k,x in enumerate(bits):w*=s[k] if x else 1-s[k]
            fail=next((i for i,x in enumerate(bits) if not x),None);end=sum(life[:fail+1]) if fail is not None else sum(life)
            for t in range(h+1):
                if t<end:live[t]+=w
                elif fail is not None:failed[t]+=w
    return dict(survival=wire(live),failed_switch_cdf=wire(failed))
FNS=[mlf,srpt,fork,poll,bulk,hedge,age,buffer,renew,repair,spare]
FIX=[
 dict(jobs=[job(0,5),job(2,1),job(1,3)],quanta=[1,2],horizon=9),
 dict(jobs=[job(0,5),job(2,1),job(1,3)],horizon=9),
 dict(jobs=[dict(arrival=0,services=[3,1]),dict(arrival=1,services=[1,3])],branches=2),
 dict(jobs=[dict(arrival=0,service=2,queue=0),dict(arrival=1,service=1,queue=0),dict(arrival=1,service=1,queue=1)],queues=2,switch_ticks=1,horizon=7),
 dict(arrivals=[0,1,2,3],capacity=2,timeout=1,service=3,horizon=7),
 dict(jobs=[dict(arrival=0,primary=5,secondary=1,delay=2),dict(arrival=1,primary=1,secondary=3,delay=0)],horizon=6),
 dict(deliveries=[dict(generation=1,delivery=2),dict(generation=0,delivery=3),dict(generation=4,delivery=4)],initial_generation=0,horizon=5),
 dict(arrivals=[1,1,1],capacity=2,service=1,initial=1,steps=3),
 dict(uptime=[1,1],downtime=[1],horizon=5),
 dict(components=2,repairers=1,initial_failed=1,failure_weight=1,repair_weight=1,scale=2,steps=3),
 dict(lifetimes=[[1,1],[0,1]],switch_weights=[1],scale=2,horizon=5)]
def generated():
    r=random.Random(111)
    for z in range(10):
        j=[job(r.randrange(5),r.randrange(1,5)) for _ in range(z%5)]
        yield 0,dict(jobs=j,quanta=[1,z%3+1],horizon=8)
        yield 1,dict(jobs=j,horizon=8)
        yield 2,dict(jobs=[dict(arrival=x['arrival'],services=[x['service'],r.randrange(1,4)]) for x in j],branches=2)
        yield 3,dict(jobs=[dict(**x,queue=r.randrange(2)) for x in j],queues=2,switch_ticks=z%3+1,horizon=8)
        yield 4,dict(arrivals=[r.randrange(7) for _ in j],capacity=z%3+1,timeout=z%3,service=z%4+1,horizon=7)
        yield 5,dict(jobs=[dict(arrival=x['arrival'],primary=x['service'],secondary=r.randrange(1,5),delay=r.randrange(4)) for x in j],horizon=8)
        yields=[dict(generation=r.randrange(-2,t+1),delivery=t) for t in [r.randrange(8) for _ in j]]
        yield 6,dict(deliveries=yields,initial_generation=-1,horizon=7)
        yield 7,dict(arrivals=[1,z%3,1],capacity=z%4,service=z%3,initial=0,steps=z%4)
        yield 8,dict(uptime=[1,z%3],downtime=[1,z%2],horizon=z%5+1)
        yield 9,dict(components=3,repairers=z%4,initial_failed=z%4,failure_weight=z%3,repair_weight=(z+1)%3,scale=2,steps=z%4)
        yield 10,dict(lifetimes=[[1,z%2],[z%2,1],[1]],switch_weights=[z%3,(z+1)%3],scale=2,horizon=z%5+1)
    yield 0,dict(jobs=[job(0,6),job(2,1)],quanta=[2,3],horizon=8)
    yield 5,dict(jobs=[dict(arrival=0,primary=1,secondary=1,delay=0)],horizon=2)
    yield 6,dict(deliveries=[dict(generation=1,delivery=2),dict(generation=2,delivery=2)],initial_generation=-2,horizon=2)
    yield 8,dict(uptime=[0,1],downtime=[0,1],horizon=5)
    yield 10,dict(lifetimes=[[1]],switch_weights=[],scale=1,horizon=2)
def refusals():
    changes=[dict(quanta=[1]),dict(jobs=[job(0,0)]),dict(branches=3),dict(switch_ticks=0),dict(capacity=0),dict(jobs=[dict(arrival=0,primary=0,secondary=1,delay=0)]),dict(deliveries=[dict(generation=2,delivery=1)]),dict(arrivals=[0,0]),dict(downtime=[0]),dict(scale=0),dict(switch_weights=[])]
    return [(i,dict(FIX[i],**w)) for i,w in enumerate(changes)]
def main():
    inp=json.loads((ROOT/'input.json').read_text());expected=json.loads((ROOT/'expected.json').read_text())
    exact(inp,{n+'_'+k:v for (n,_,_,_),d in zip(OPS,FIX) for k,v in d.items()})
    for i,(n,_,_,_) in enumerate(OPS):exact(FNS[i](FIX[i]),expected[n])
    assert expected['srpt']['timeline']==[0,2,1,2,2,0,0,0,0]
    assert expected['fork']['jobs'][1]['join']==4
    assert expected['poll']['jobs'][1]['completion']==6
    assert expected['bulk']['batches']==[dict(start=1,end=4,ordinals=[0,1]),dict(start=4,end=7,ordinals=[2,3])]
    assert expected['hedge']['jobs'][0]['winner']==0 and expected['hedge']['jobs'][0]['completion']==5 and expected['hedge']['jobs'][0]['work']==[5,1]
    assert expected['age']['area']=='13/2' and expected['age']['mean']=='13/10'
    assert expected['renew']['first_failure_survival']==['1','1/2','0','0','0','0']
    assert expected['repair']['failed_count_pmf'][1]==['1/4','1/2','1/4']
    assert expected['spare']['failed_switch_cdf']==['0','1/4','1/2','1/2','1/2','1/2']
    refs=[(i,d,FNS[i](d)) for i,d in generated()];assert len(refs)==115
    print('Independent queue/model references: 11 fixture +',len(refs),'generated; 11 native refusal fixtures prepared')
    if sys.argv[1:]==['--oracle-only']:return
    cli=Path(sys.argv[1]).resolve();assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30)
    with tempfile.TemporaryDirectory(prefix='queue111-proof-') as td:
        td=Path(td);i=td/'input.json';j=td/'formula.json';l=td/'formula.loom'
        a=call('run-text',ROOT/'formula.loom','--input',ROOT/'input.json');b=call('run',ROOT/'formula.json','--input',ROOT/'input.json')
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a,b);exact(json.loads(a.stdout),expected)
        for ix,d,w,bad in [(ix,d,w,False) for ix,d,w in refs]+[(ix,d,None,True) for ix,d in refusals()]:
            n,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='queue111_'+n,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
            l.write_text('loom 1; formula queue111_'+n+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
            a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
            if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
            else:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
    print('Native dual DSL PASS')
if __name__=='__main__':main()
