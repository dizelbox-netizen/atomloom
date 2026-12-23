"""Independent exact discrete probability/event-planning checks in both DSLs."""
from fractions import Fraction as F
from itertools import product
from collections import Counter
from math import comb,prod
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1298);lo,hi=-(1<<63),(1<<63)-1
def rat(x):return {"numerator":str(x.numerator),"denominator":str(x.denominator)}
def leaf(p):return dict(kind="leaf",numerator=p.numerator,denominator=p.denominator)
def trial(p):return dict(numerator=p.numerator,denominator=p.denominator)
def gate(m,children):return dict(kind="k_of_n",minimum=m,children=children)
def probs(values,key="ordinal"):return [{key:i,"probability":rat(v)} for i,v in enumerate(values)]
ports={
 "probability.uniform_occupancy_pmf_int":{"boxes":"int64","draws":"int64"},
 "probability.first_success_pmf_int":{"trials":"records"},
 "probability.independent_system_reliability_int":{"nodes":"records"},
 "optimization.maximum_series_reliability_budget_int":{"groups":"records","budget":"int64"},
 "metrics.lagged_state_transition_matrix_int":{"samples":"array","state_count":"int64","lag":"int64"},
 "metrics.cross_event_lag_histogram_int":{"left":"array","right":"array","boundaries":"array"},
}
def transition_expected(samples,n,lag):
 c=Counter(zip(samples,samples[lag:]));counts=[[c[i,j] for j in range(n)] for i in range(n)];s=list(map(sum,counts))
 return dict(transition_count=len(samples)-lag,counts=counts,source_counts=s,conditional_probabilities=[[rat(F(x,s[i])) if s[i] else None for x in row] for i,row in enumerate(counts)])
with tempfile.TemporaryDirectory(prefix="exact-probability-event-") as tmp:
 p=Path(tmp);count=refusals=0
 def run(name,inp,reject=False):
  global count,refusals
  op=name+"@1.0.0";ps=ports[name];j=p/"f.json";t=p/"f.loom";q=p/"input.json"
  j.write_text(json.dumps({"schema":1,"name":"probe","inputs":ps,"steps":[{"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in ps}}],"outputs":{"report":{"ref":"steps.r"}}}))
  t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ps.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ps)+");\noutput report=$steps.r;\n")
  q.write_text(json.dumps(inp))
  rs=[subprocess.run([cli,c,path,"--input",q],capture_output=True,timeout=20) for c,path in [("run",j),("run-text",t)]]
  if reject:
   assert all(r.returncode!=0 and not r.stdout.strip() for r in rs),(name,inp,[(r.returncode,r.stdout,r.stderr) for r in rs]);refusals+=1;return
  assert all(r.returncode==0 for r in rs),(name,inp,[r.stderr for r in rs]);assert rs[0].stdout==rs[1].stdout;count+=1;return json.loads(rs[0].stdout)["report"]
 for _ in range(16):
  b,d=rng.randrange(1,5),rng.randrange(0,7);hist=Counter(len(set(a)) for a in product(range(b),repeat=d))
  expected=probs([F(hist[k],b**d) for k in range(min(b,d)+1)],"occupied")
  assert run("probability.uniform_occupancy_pmf_int",dict(boxes=b,draws=d))==expected
  n=rng.randrange(1,7);ps=[F(rng.randrange(0,4),3) for j in range(n)];masses=[F(0)]*(n+1)
  for bits in product((0,1),repeat=n):
   weight=prod(p if b else 1-p for p,b in zip(ps,bits));first=next((i for i,b in enumerate(bits) if b),n);masses[first]+=weight
  assert run("probability.first_success_pmf_int",dict(trials=list(map(trial,ps))))==dict(first_success=probs(masses[:-1]),no_success=rat(masses[-1]))
  # Three internal nodes of a strict tree: two thresholds then root.
  n=rng.randrange(2,7);ps=[F(rng.randrange(0,4),3) for j in range(n)];cut=rng.randrange(1,n)
  nodes=list(map(leaf,ps));nodes.extend([gate(rng.randrange(1,cut+1),list(range(cut))),gate(rng.randrange(1,n-cut+1),list(range(cut,n))),gate(rng.randrange(1,3),[n,n+1])])
  mass=[F(0)]*len(nodes)
  for bits in product((0,1),repeat=n):
   weight=prod(p if b else 1-p for p,b in zip(ps,bits));values=list(bits)
   for node in nodes[n:]:values.append(sum(values[j] for j in node["children"])>=node["minimum"])
   for i,b in enumerate(values):
    if b:mass[i]+=weight
  assert run("probability.independent_system_reliability_int",dict(nodes=nodes))==dict(probability=rat(mass[-1]),nodes=probs(mass))
  groups=[[dict(cost=rng.randrange(0,5),**trial(F(rng.randrange(0,4),3))) for j in range(rng.randrange(1,5))] for i in range(rng.randrange(1,6))]
  budget=rng.randrange(0,10)
  def cost(idx):return sum(g[j]["cost"] for g,j in zip(groups,idx))
  def reliability(idx):return prod(F(g[j]["numerator"],g[j]["denominator"]) for g,j in zip(groups,idx))
  candidates=[(-reliability(idx),idx) for idx in product(*(range(len(g)) for g in groups)) if cost(idx)<=budget]
  expected=dict(feasible=False,probability=None,cost=None,choices=[])
  if candidates:
   neg,idx=min(candidates);expected=dict(feasible=True,probability=rat(-neg),cost=cost(idx),choices=list(idx))
  assert run("optimization.maximum_series_reliability_budget_int",dict(groups=[dict(options=g) for g in groups],budget=budget))==expected
  n=rng.randrange(1,5);samples=[rng.randrange(n) for j in range(rng.randrange(2,15))];lag=rng.randrange(1,len(samples))
  assert run("metrics.lagged_state_transition_matrix_int",dict(samples=samples,state_count=n,lag=lag))==transition_expected(samples,n,lag)
  left=[rng.choice([lo,hi,-2,0,2]) for i in range(rng.randrange(1,8))];right=[rng.choice([lo,hi,-2,0,2]) for i in range(rng.randrange(1,8))]
  boundaries=sorted(rng.sample([lo,-3,-2,-1,0,1,2,3,hi],rng.randrange(2,7)));lags=[b-a for a,b in product(left,right)]
  expected=dict(pair_count=len(lags),underflow=sum(x<boundaries[0] for x in lags),overflow=sum(x>=boundaries[-1] for x in lags),bins=[dict(lower=a,upper=b,count=sum(a<=x<b for x in lags)) for a,b in zip(boundaries,boundaries[1:])])
  assert run("metrics.cross_event_lag_histogram_int",dict(left=left,right=right,boundaries=boundaries))==expected
 # Caps: inclusion-exclusion onto labeled boxes is independent of occupancy recurrence.
 b=d=128
 counts=[comb(b,k)*sum((-1)**(k-j)*comb(k,j)*j**d for j in range(k+1)) for k in range(129)]
 assert run("probability.uniform_occupancy_pmf_int",dict(boxes=b,draws=d))==probs([F(v,b**d) for v in counts],"occupied")
 ps=[dict(numerator=1,denominator=2)]*128
 assert run("probability.first_success_pmf_int",dict(trials=ps))==dict(first_success=probs([F(1,2**(i+1)) for i in range(128)]),no_success=rat(F(1,2**128)))
 nodes=[leaf(F(1,2)) for i in range(32)];mass=[F(1,2)]*32
 nodes.append(gate(2,[0,1]));mass.append(F(1,4))
 for i in range(2,32):nodes.append(gate(2,[len(nodes)-1,i]));mass.append(F(1,2**(i+1)))
 assert run("probability.independent_system_reliability_int",dict(nodes=nodes))==dict(probability=rat(F(1,2**32)),nodes=probs(mass))
 groups=[dict(options=[dict(cost=8,numerator=1,denominator=1),dict(cost=9,numerator=1,denominator=1)])]*32
 assert run("optimization.maximum_series_reliability_budget_int",dict(groups=groups,budget=256))==dict(feasible=True,probability=rat(F(1)),cost=256,choices=[0]*32)
 samples=[i%32 for i in range(4096)]
 assert run("metrics.lagged_state_transition_matrix_int",dict(samples=samples,state_count=32,lag=1))==transition_expected(samples,32,1)
 a=[hi]*4096;b=[lo]*4096
 assert run("metrics.cross_event_lag_histogram_int",dict(left=a,right=b,boundaries=[lo,hi]))==dict(pair_count=4096**2,underflow=4096**2,overflow=0,bins=[dict(lower=lo,upper=hi,count=0)])
 for name,inp in [
  ("probability.uniform_occupancy_pmf_int",dict(boxes=0,draws=1)),
  ("probability.uniform_occupancy_pmf_int",dict(boxes=1,draws=129)),
  ("probability.first_success_pmf_int",dict(trials=[dict(numerator=2,denominator=1)])),
  ("probability.first_success_pmf_int",dict(trials=ps+[ps[0]])),
  ("probability.independent_system_reliability_int",dict(nodes=[leaf(F(1,2)),gate(1,[0,0])])),
  ("probability.independent_system_reliability_int",dict(nodes=[leaf(F(1,2)),leaf(F(1,2))])),
  ("optimization.maximum_series_reliability_budget_int",dict(groups=groups,budget=257)),
  ("optimization.maximum_series_reliability_budget_int",dict(groups=[dict(options=[dict(cost=-1,numerator=1,denominator=1)])],budget=1)),
  ("metrics.lagged_state_transition_matrix_int",dict(samples=[0,2],state_count=2,lag=1)),
  ("metrics.lagged_state_transition_matrix_int",dict(samples=[0,1],state_count=2,lag=2)),
  ("metrics.cross_event_lag_histogram_int",dict(left=[1],right=[2],boundaries=[0,0])),
  ("metrics.cross_event_lag_histogram_int",dict(left=[1]*4097,right=[2],boundaries=[0,1])),
 ]:run(name,inp,reject=True)
 print(f"PASS {count} independent exact probability/event cases/{refusals} refusals both DSL")
