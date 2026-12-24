"""Independent bounded planning witnesses, direct small exhaustive checks and dual DSL native runner."""
import itertools as it
import json
import random
import subprocess
import sys
import tempfile
from pathlib import Path

OPS = [
 "minimum_unrelated_machine_makespan_int", "minimum_release_weighted_completion_int",
 "minimum_no_wait_flow_shop_makespan_int", "minimum_parallel_batch_completion_int",
 "minimum_project_mode_cost_int", "schedule_calendar_preemptive_deadlines_int",
 "minimum_periodic_service_gap_int", "minimum_worker_continuity_switches_int",
]
OPS = ["optimization."+x for x in OPS]
PORTS = [
 dict(durations="array"), dict(jobs="records",start_tick="int64"),
 dict(jobs="records"),dict(jobs="records",capacity="int64"),
 dict(tasks="records",arcs="records",deadline="int64"),dict(jobs="records",availability="records"),
 dict(ticks="array",period="int64",k="int64"),dict(availability="array",demand="array")]
def unavailable():return dict(feasible=False)
def unrelated(durations):
 n,m=len(durations),len(durations[0]);poss=[]
 for order in it.product(range(m),repeat=n):
  if any(durations[i][j] is None for i,j in enumerate(order)):continue
  loads=[sum(durations[i][j] for i in range(n) if order[i]==j) for j in range(m)]
  poss.append((max(loads),order,loads))
 if not poss:return unavailable()
 peak,order,loads=min(poss);return dict(feasible=True,makespan=str(peak),assignment=list(order),loads=list(map(str,loads)))
def release(jobs,start_tick):
 poss=[]
 for order in it.permutations(range(len(jobs))):
  t=start_tick;s=[];score=0
  for i in order:
   j=jobs[i];start=max(t,j["release"]);t=start+j["duration"];score+=(t-start_tick)*j["weight"]
   s.append(dict(job=i,start=str(start),end=str(t)))
  poss.append((score,order,s))
 score,order,s=min(poss);return dict(objective=str(score),order=list(order),schedule=s)
def no_wait(jobs):
 poss=[]
 for order in it.permutations(range(len(jobs))):
  a_end=b_end=0;s=[]
  for i in order:
   a,b=jobs[i]["first"],jobs[i]["second"]
   # Independent inequality witness, no time-step scan at signed extremes.
   start=a_end if a_end+a>=b_end else b_end-a
   a_end=start+a;b_end=a_end+b
   s.append(dict(job=i,first_start=str(start),second_start=str(a_end),end=str(b_end)))
  poss.append((b_end,order,s))
 span,order,s=min(poss);return dict(makespan=str(span),order=list(order),schedule=s)
def batch(jobs,capacity):
 n=len(jobs);poss=[]
 # Enumerate every ordered set partition via all job permutations and cuts;
 # duplicates intentionally retained to avoid reproducing subset DP.
 for order in it.permutations(range(n)):
  for cuts in range(1<<(n-1)):
   groups=[[]]
   for pos,i in enumerate(order):
    groups[-1].append(i)
    if cuts&(1<<pos):groups.append([])
   if any(sum(jobs[i]["size"] for i in g)>capacity for g in groups):continue
   t=0;score=0;s=[];masks=[]
   for g in groups:
    begin=t;t+=max(jobs[i]["duration"] for i in g)
    score+=t*sum(jobs[i]["weight"] for i in g);masks.append(sum(1<<i for i in g))
    s.append(dict(jobs=sorted(g),start=str(begin),end=str(t)))
   poss.append((score,tuple(masks),s))
 if not poss:return unavailable()
 score,_,s=min(poss);return dict(feasible=True,objective=str(score),batches=s)
def project(tasks,arcs,deadline):
 n=len(tasks);poss=[]
 for modes in it.product(*(range(len(t["modes"])) for t in tasks)):
  # Longest-path relaxations in arbitrary arc order (not Kahn DP).
  durations=[t["modes"][m]["duration"] for t,m in zip(tasks,modes)]
  starts=[0]*n
  for _ in range(n):
   for edge in arcs:
    i,j=edge["from"],edge["to"];starts[j]=max(starts[j],starts[i]+durations[i])
  ends=[starts[i]+durations[i] for i in range(n)];span=max(ends)
  if span<=deadline:
   cost=sum(t["modes"][m]["cost"] for t,m in zip(tasks,modes))
   s=[dict(task=i,mode=modes[i],start=str(starts[i]),end=str(ends[i])) for i in range(n)]
   poss.append((cost,modes,span,s))
 if not poss:return unavailable()
 cost,modes,span,s=min(poss);return dict(feasible=True,cost=str(cost),makespan=str(span),modes=list(modes),schedule=s)
def calendar_brute(jobs,availability):
 # Every allowed integer tick can be idle or assigned to one released job;
 # exhaustive reachable remaining-work tuples, independent of EDF.
 ticks=[t for r in availability for t in range(r["start"],r["end"])]
 rem={tuple(j["duration"] for j in jobs)}
 for t in sorted(ticks):
  states=set(rem)
  for row in rem:
   for i,j in enumerate(jobs):
    if row[i]>0 and j["release"]<=t<j["deadline"]:
     next_=list(row);next_[i]-=1;states.add(tuple(next_))
  rem=states
 return tuple(0 for _ in jobs) in rem
def calendar_validate(jobs,availability,out):
 assert set(out)=={"feasible","missed_job","segments"} and type(out["feasible"]) is bool and type(out["segments"]) is list
 assert out["feasible"]==calendar_brute(jobs,availability)
 if not out["feasible"]:
  assert out["segments"]==[] and type(out["missed_job"]) is int and 0<=out["missed_job"]<len(jobs);return
 assert out["missed_job"] is None
 used=[0]*len(jobs);last=None
 for s in out["segments"]:
  assert set(s)=={"job","start","end"} and all(type(s[k]) is int for k in s)
  i,a,b=s["job"],s["start"],s["end"];assert 0<=i<len(jobs);j=jobs[i]
  assert 0<=i<len(jobs) and j["release"]<=a<b<=j["deadline"]
  assert any(r["start"]<=a<b<=r["end"] for r in availability)
  assert last is None or a>=last
  used[i]+=b-a;last=b
 assert used==[j["duration"] for j in jobs]
def periodic(ticks,period,k):
 poss=[]
 for selected in it.combinations(sorted(ticks),k):
  gaps=[b-a for a,b in zip(selected,selected[1:])]+[period-selected[-1]+selected[0]]
  poss.append((max(gaps),selected))
 peak,choice=min(poss);return dict(max_gap=peak,selected=list(choice))
def continuity(availability,demand):
 n=len(availability[0]);options=[]
 for row,d in zip(availability,demand):
  options.append([tuple(s) for s in it.combinations([i for i,x in enumerate(row) if x],d)])
 all_=[]
 for path in it.product(*options):
  seq=[()]+list(path)+[()];score=sum(len(set(a)^set(b)) for a,b in zip(seq,seq[1:]))
  masks=tuple(sum(1<<i for i in s) for s in path)
  all_.append((score,masks,path))
 if not all_:return unavailable()
 score,_,path=min(all_);return dict(feasible=True,switches=score,assignments=[list(s) for s in path])
ORACLES=[unrelated,release,no_wait,batch,project,None,periodic,continuity]
SAMPLES=[
 dict(durations=[[4,2],[3,None],[2,3]]),
 dict(start_tick=0,jobs=[dict(release=0,duration=4,weight=1),dict(release=1,duration=1,weight=10)]),
 dict(jobs=[dict(first=4,second=1),dict(first=1,second=4)]),
 dict(capacity=3,jobs=[dict(size=2,duration=3,weight=1),dict(size=1,duration=1,weight=5)]),
 dict(deadline=5,tasks=[dict(modes=[dict(duration=4,cost=0),dict(duration=2,cost=3)]),dict(modes=[dict(duration=3,cost=0),dict(duration=1,cost=8)])],arcs=[{"from":0,"to":1}]),
 dict(jobs=[dict(release=0,deadline=7,duration=4),dict(release=1,deadline=3,duration=1)],availability=[dict(start=0,end=2),dict(start=4,end=7)]),
 dict(ticks=[8,0,4,5],period=10,k=2),
 dict(availability=[[True,True],[False,True],[True,True]],demand=[1,1,1])]
CALENDAR_EXPECTED=dict(feasible=True,missed_job=None,segments=[dict(job=0,start=0,end=1),dict(job=1,start=1,end=2),dict(job=0,start=4,end=7)])
calendar_validate(**SAMPLES[5],out=CALENDAR_EXPECTED)
def strict(a,b):
 assert type(a)==type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys(),(a,b)
  for k in a:strict(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b),(a,b)
  for x,y in zip(a,b):strict(x,y)
 else:assert a==b,(a,b)
def bundle():
 inp={};data={};steps=[];out={};expected={};lines=[]
 def step(id,op,bindings,want):
  ref=lambda x:isinstance(x,str) and x.startswith(("steps.","inputs."))
  args={k:dict(ref=v) if ref(v) else dict(value=v) for k,v in bindings.items()}
  steps.append(dict(id=id,use=op+"@1.0.0",**{"with":args}));out[id]=dict(ref="steps."+id);expected[id]=want
  lines.append("let "+id+" = "+op+"@1.0.0("+",".join(k+"="+("$"+v if ref(v) else json.dumps(v)) for k,v in bindings.items())+");")
 ids=["machine","release","flow","batch","project","calendar","periodic","continuity"]
 for i,id in enumerate(ids):
  args={}
  for k,v in SAMPLES[i].items():
   key=id+"_"+k;inp[key]=PORTS[i][k];data[key]=v;args[k]="inputs."+key
  want=CALENDAR_EXPECTED if i==5 else ORACLES[i](**SAMPLES[i]);step(id,OPS[i],args,want)
 selected=expected["periodic"]["selected"];bound=expected["periodic"]["max_gap"]
 step("selected_ticks","object.get_array",dict(object="steps.periodic",field="selected"),selected)
 step("gap_bound","object.get_int64",dict(object="steps.periodic",field="max_gap"),bound)
 step("internal_gap_violations","time.event_gaps",dict(ticks="steps.selected_ticks",max_gap="steps.gap_bound"),[dict(after=a,before=b,gap=b-a) for a,b in zip(selected,selected[1:]) if b-a>bound])
 text="loom 1;\nformula planning57;\n"+"".join(f"input {k}: {v};\n" for k,v in inp.items())+"\n".join(lines)+"\n"+"".join(f"output {k}=$steps.{k};\n" for k in out)
 return dict(schema=1,name="planning57",inputs=inp,steps=steps,outputs=out),text,data,expected
def main():
 oracle_only=sys.argv[1]=="--oracle-only";cli=None if oracle_only else Path(sys.argv[1]).resolve(strict=True);rng=random.Random(572048);good=bad=0
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);fj=p/"f.json";ft=p/"f.loom";fi=p/"input.json"
  def run(i,data,reject=False,want=None):
   nonlocal good,bad
   if oracle_only:
    if reject:return
    if i==5:
     # Independent finite calendar oracle only for small cases. The signed
     # extreme has an explicitly supplied witness; validate interval math
     # without expanding its enormous tick range.
     if want is None:calendar_brute(**data)
     elif max((r["end"]-r["start"] for r in data["availability"]),default=0)<100:calendar_validate(**data,out=want)
     else:
      assert sum(s["end"]-s["start"] for s in want["segments"])==sum(j["duration"] for j in data["jobs"])
    else:
     got=ORACLES[i](**data)
     if want is not None:strict(got,want)
    good+=1;return
   op=OPS[i]+"@1.0.0";ports=PORTS[i]
   fj.write_text(json.dumps(dict(schema=1,name="probe",inputs=ports,steps=[dict(id="r",use=op,**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.r")))))
   ft.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+"let r="+op+"("+",".join(k+"=$inputs."+k for k in ports)+");\noutput result=$steps.r;\n")
   fi.write_text(json.dumps(data))
   rs=[subprocess.run([cli,cmd,fp,"--input",fi],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,fp in [("run",fj),("run-text",ft)]]
   if reject:
    assert all(x.returncode==1 and not x.stdout.strip() for x in rs),(i,data,[(x.returncode,x.stderr) for x in rs]);bad+=1;return
   assert all(x.returncode==0 and not x.stderr for x in rs),(i,data,[(x.returncode,x.stderr) for x in rs]);assert rs[0].stdout==rs[1].stdout
   got=json.loads(rs[0].stdout)["result"]
   if i==5:
    if want is not None:strict(got,want)
    else:calendar_validate(**data,out=got)
   else:strict(got,ORACLES[i](**data) if want is None else want)
   good+=1
  for i,s in enumerate(SAMPLES):run(i,s,want=CALENDAR_EXPECTED if i==5 else None)
  for _ in range(12):
   n=rng.randrange(1,5);m=rng.randrange(1,4)
   run(0,dict(durations=[[rng.choice([None,1,2,3,4]) for _ in range(m)] for _ in range(n)]))
   run(1,dict(start_tick=rng.randrange(-3,3),jobs=[dict(release=rng.randrange(-3,5),duration=rng.randrange(1,5),weight=rng.randrange(1,5)) for _ in range(n)]))
   run(2,dict(jobs=[dict(first=rng.randrange(1,5),second=rng.randrange(1,5)) for _ in range(n)]))
   run(3,dict(capacity=rng.randrange(1,6),jobs=[dict(size=rng.randrange(1,4),duration=rng.randrange(1,5),weight=rng.randrange(1,5)) for _ in range(n)]))
   tasks=[dict(modes=[dict(duration=rng.randrange(1,6),cost=rng.randrange(0,6)) for _ in range(2)]) for _ in range(n)]
   arcs=[{"from":i,"to":j} for i in range(n) for j in range(i+1,n) if rng.choice([False,True])];rng.shuffle(arcs)
   run(4,dict(tasks=tasks,arcs=arcs,deadline=rng.randrange(0,15)))
   jobs=[dict(release=(a:=rng.randrange(0,4)),deadline=rng.randrange(a+1,7),duration=rng.randrange(1,4)) for _ in range(n)]
   run(5,dict(jobs=jobs,availability=[dict(start=0,end=2),dict(start=3,end=6)]))
   ticks=rng.sample(range(9),rng.randrange(1,7));run(6,dict(ticks=ticks,period=9,k=rng.randrange(1,len(ticks)+1)))
   availability=[[rng.choice([False,True]) for _ in range(m)] for _ in range(n)]
   run(7,dict(availability=availability,demand=[rng.randrange(0,m+1) for _ in range(n)]))
  # Exhaust all 2-job, 2-machine eligibility/duration combinations and
  # three-tick, two-job calendar feasibility including idle slots.
  for vals in it.product([None,1,2],repeat=4):run(0,dict(durations=[list(vals[:2]),list(vals[2:])]))
  for ra,rb,da,db in it.product(range(2),range(2),range(1,3),range(1,3)):
   run(5,dict(jobs=[dict(release=ra,deadline=3,duration=da),dict(release=rb,deadline=3,duration=db)],availability=[dict(start=0,end=1),dict(start=2,end=3)]))
  M=2**63-1;N=-(2**63)
  run(0,dict(durations=[[M],[M]]));run(1,dict(start_tick=N,jobs=[dict(release=M,duration=M,weight=M)]))
  run(2,dict(jobs=[dict(first=M,second=M),dict(first=M,second=M)]))
  run(3,dict(capacity=M,jobs=[dict(size=M,duration=M,weight=M),dict(size=M,duration=M,weight=M)]))
  run(4,dict(tasks=[dict(modes=[dict(duration=1,cost=M)])]*2,arcs=[],deadline=1))
  run(5,dict(jobs=[dict(release=N,deadline=M,duration=M)],availability=[dict(start=N,end=M)]),want=dict(feasible=True,missed_job=None,segments=[dict(job=0,start=N,end=-1)]))
  run(6,dict(ticks=[0,M-1],period=M,k=1));run(7,dict(availability=[[True,True],[True,True],[True,True]],demand=[1,0,1]))
  for i,x in [
   (0,dict(durations=[[0]])),(0,dict(durations=[[1],[1,2]])),(0,dict(durations=[[1]]*11)),
   (1,dict(start_tick=0,jobs=[dict(release=0,duration=1,weight=0)])),(1,dict(start_tick=0,jobs=[dict(release=0,duration=1,weight=1)]*9)),
   (2,dict(jobs=[dict(first=1,second=0)])),(2,dict(jobs=[])),
   (3,dict(capacity=0,jobs=[dict(size=1,duration=1,weight=1)])),
   (4,dict(tasks=[dict(modes=[dict(duration=1,cost=0)])]*2,arcs=[{"from":0,"to":1},{"from":1,"to":0}],deadline=2)),
   (5,dict(jobs=[],availability=[dict(start=0,end=2),dict(start=1,end=3)])),(5,dict(jobs=[dict(release=1,deadline=1,duration=1)],availability=[])),
   (6,dict(ticks=[0,0],period=1,k=1)),(6,dict(ticks=[1],period=1,k=1)),
   (7,dict(availability=[[True],[True,False]],demand=[1,1])),(7,dict(availability=[[True]],demand=[2]))]:run(i,x,True)
  here=Path(__file__).parent;j,t,d,e=bundle()
  strict(json.loads((here/"formula.json").read_text()),j);assert (here/"formula.loom").read_text()==t
  strict(json.loads((here/"input.json").read_text()),d);strict(json.loads((here/"expected.json").read_text()),e)
  if oracle_only:
   print(f"{good} reference-only planned positive cases, fixture exact; no native execution");return
  rs=[subprocess.run([cli,cmd,here/f,"--input",here/"input.json"],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,f in [("run","formula.json"),("run-text","formula.loom")]]
  assert all(x.returncode==0 and not x.stderr for x in rs) and rs[0].stdout==rs[1].stdout
  strict(json.loads(rs[0].stdout),e)
 print(f"{good} positive exact/feasibility cases, {bad} whole refusals, both DSL; 11-step composed planning lab")
if __name__=="__main__":main()
