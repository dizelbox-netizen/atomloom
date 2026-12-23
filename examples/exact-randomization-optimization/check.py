"""Exact independent synthetic oracles, two transports, no statistical-fit claim."""
from fractions import Fraction as F
from itertools import combinations,permutations,product
from collections import Counter
from pathlib import Path
import json,subprocess,tempfile,sys,random
cli=Path(sys.argv[1]).resolve();rng=random.Random(968);lo,hi=-(1<<63),(1<<63)-1
def rat(x):return {"numerator":str(x.numerator),"denominator":str(x.denominator)}
ports={
 "metrics.mann_whitney_exact_int":{"left":"array","right":"array"},
 "metrics.ks_two_sample_exact_int":{"left":"array","right":"array"},
 "metrics.permutation_mean_difference_int":{"left":"array","right":"array"},
 "metrics.binary_runs_test_exact_int":{"samples":"array"},
 "optimization.minimum_cost_assignment_int":{"costs":"array"},
 "optimization.maximum_weight_independent_path_int":{"weights":"array"},
}
def u(a,b):return sum(F(1) if x>y else F(1,2) if x==y else F(0) for x in a for y in b)
def ks(a,b):return max(abs(F(sum(x<=z for x in a),len(a))-F(sum(y<=z for y in b),len(b))) for z in set(a+b))
def mean(a,b):return F(sum(a),len(a))-F(sum(b),len(b))
def runs(a):return 1+sum(x!=y for x,y in zip(a,a[1:]))
with tempfile.TemporaryDirectory(prefix="exact-randomization-") as tmp:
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
  n,m=rng.randrange(1,6),rng.randrange(1,6);vals=[rng.choice([lo,hi,-1,0,0,1,2]) for _ in range(n+m)];a,b=vals[:n],vals[n:]
  labelings=[([vals[i] for i in idx],[vals[j] for j in range(n+m) if j not in idx]) for idx in map(set,combinations(range(n+m),n))]
  for name,key,fn,dist in [
   ("metrics.mann_whitney_exact_int","u_left",u,lambda x:abs(x-F(n*m,2))),
   ("metrics.ks_two_sample_exact_int","distance",ks,lambda x:x),
   ("metrics.permutation_mean_difference_int","mean_difference",mean,abs),
  ]:
   obs=fn(a,b);tail=sum(dist(fn(x,y))>=dist(obs) for x,y in labelings);total=len(labelings)
   assert run(name,dict(left=a,right=b))=={key:rat(obs),"extreme_labelings":tail,"labelings":total,"p_value":rat(F(tail,total))}
  samples=[rng.randrange(2) for _ in range(rng.randrange(1,13))];ones=sum(samples);n=len(samples);z=n-ones;obs=runs(samples)
  hist=Counter(runs([int(i in idx) for i in range(n)]) for idx in map(set,combinations(range(n),ones)))
  tail=sum(v for v in hist.values() if v<=hist[obs]);total=sum(hist.values())
  assert run("metrics.binary_runs_test_exact_int",dict(samples=samples))==dict(runs=obs,zeros=z,ones=ones,extreme_labelings=str(tail),labelings=str(total),p_value=rat(F(tail,total)))
  n=rng.randrange(1,7);costs=[[rng.choice([lo,hi,-2,-1,0,0,1,2]) for _ in range(n)] for _ in range(n)]
  cost,cols=min((sum(costs[i][j] for i,j in enumerate(cols)),cols) for cols in permutations(range(n)))
  assert run("optimization.minimum_cost_assignment_int",dict(costs=costs))==dict(cost=str(cost),columns=list(cols))
  weights=[rng.choice([lo,hi,-1,0,1,3]) for _ in range(rng.randrange(1,13))]
  # Exhaustive lex mask tie preference (skip earlier).
  winner=min((-sum(w*b for w,b in zip(weights,mask)),mask) for mask in product((0,1),repeat=len(weights)) if not any(x and y for x,y in zip(mask,mask[1:])))
  assert run("optimization.maximum_weight_independent_path_int",dict(weights=weights))==dict(weight=str(-winner[0]),ordinals=[i for i,b in enumerate(winner[1]) if b])
 from math import comb
 for name,key,obs in [
  ("metrics.mann_whitney_exact_int","u_left",F(81,2)),
  ("metrics.ks_two_sample_exact_int","distance",F(0)),
  ("metrics.permutation_mean_difference_int","mean_difference",F(0)),
 ]:
  assert run(name,dict(left=[hi]*9,right=[hi]*9))=={key:rat(obs),"extreme_labelings":comb(18,9),"labelings":comb(18,9),"p_value":rat(F(1))}
 # Exact wide-cap deterministic optima.
 n=14
 assert run("optimization.minimum_cost_assignment_int",dict(costs=[[hi]*n for _ in range(n)]))==dict(cost=str(hi*n),columns=list(range(n)))
 assert run("optimization.maximum_weight_independent_path_int",dict(weights=[hi]*4096))==dict(weight=str(hi*2048),ordinals=list(range(1,4096,2)))
 # 128 binary observations all identical: degenerate conditional distribution.
 assert run("metrics.binary_runs_test_exact_int",dict(samples=[0]*128))==dict(runs=1,zeros=128,ones=0,extreme_labelings="1",labelings="1",p_value=rat(F(1)))
 for name,inp in [
  ("metrics.mann_whitney_exact_int",dict(left=[],right=[1])),
  ("metrics.ks_two_sample_exact_int",dict(left=[1]*10,right=[1]*9)),
  ("metrics.permutation_mean_difference_int",dict(left=[1],right=[])),
  ("metrics.binary_runs_test_exact_int",dict(samples=[0,2])),
  ("metrics.binary_runs_test_exact_int",dict(samples=[0]*129)),
  ("optimization.minimum_cost_assignment_int",dict(costs=[[1,2]])),
  ("optimization.minimum_cost_assignment_int",dict(costs=[[0]*15 for _ in range(15)])),
  ("optimization.maximum_weight_independent_path_int",dict(weights=[])),
  ("optimization.maximum_weight_independent_path_int",dict(weights=[0]*4097)),
 ]:run(name,inp,reject=True)
 print(f"PASS {count} independent exact randomization and optimization cases/{refusals} refusals both DSL")
