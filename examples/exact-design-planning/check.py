"""Independent exact design, consistency, probability and planning oracles."""
from fractions import Fraction as F
from itertools import combinations,permutations,product
from collections import Counter
from math import prod
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1028);lo,hi=-(1<<63),(1<<63)-1
def rat(x):return {"numerator":str(x.numerator),"denominator":str(x.denominator)}
ports={
 "design.greedy_pairwise_cover_int":{"level_counts":"array"},
 "design.audit_pairwise_coverage_int":{"level_counts":"array","rows":"records"},
 "design.d_optimal_subset_int":{"candidates":"array","count":"int64"},
 "metrics.quantile_forecast_consistency_int":{"quantiles":"array","scale":"int64","rows":"records"},
 "probability.weighted_sum_distribution_int":{"left":"records","right":"records"},
 "optimization.minimum_cost_inventory_plan_int":{"periods":"records","capacity":"int64","initial_stock":"int64","terminal_stock":"int64"},
}
def pairset(row):return {(i,j,row[i],row[j]) for i,j in combinations(range(len(row)),2)}
def allrows(levels):return list(product(*(range(v) for v in levels)))
def requirements(levels):return set.union(*(pairset(r) for r in allrows(levels)))
def audit(levels,rows):
 present=set.union(set(),*(pairset(r) for r in rows));total=requirements(levels);out=[]
 for i,j in combinations(range(len(levels)),2):
  req={x for x in total if x[:2]==(i,j)};missing=sorted(req-present)
  out.append(dict(left_factor=i,right_factor=j,required=len(req),covered=len(req)-len(missing),missing=[dict(left_level=a,right_level=b) for _,_,a,b in missing]))
 return dict(required=len(total),covered=len(present),complete=present==total,pairs=out)
def det(matrix):
 n=len(matrix)
 return sum((-1)**sum(p[i]>p[j] for i in range(n) for j in range(i+1,n))*prod(matrix[i][p[i]] for i in range(n)) for p in permutations(range(n)))
def information(candidates,idx):
 return [[sum(candidates[k][i]*candidates[k][j] for k in idx) for j in range(len(candidates[0]))] for i in range(len(candidates[0]))]
def inv_brute(periods,cap,start,end):
 plans=[]
 def visit(i,s,path,total):
  if i==len(periods):
   if s==end:plans.append((total,tuple(path)))
   return
  p=periods[i]
  for b in range(min(p["purchase_limit"],cap-s)+1):
   left=s+b-p["demand"]
   if left>=0:visit(i+1,left,path+[b],total+b*p["purchase_cost"]+left*p["holding_cost"])
 visit(0,start,[],0)
 if not plans:return dict(feasible=False,cost=None,periods=[])
 cost,path=min(plans);out=[];s=start
 for i,(b,p) in enumerate(zip(path,periods)):
  left=s+b-p["demand"];out.append(dict(ordinal=i,start_stock=s,purchase=b,end_stock=left));s=left
 return dict(feasible=True,cost=str(cost),periods=out)
with tempfile.TemporaryDirectory(prefix="exact-design-") as tmp:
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
  levels=[rng.randrange(1,4) for _ in range(rng.randrange(2,5))]
  candidates=allrows(levels);remaining=requirements(levels);expected=[]
  while remaining:
   _,r=min((-len(pairset(r)&remaining),r) for r in candidates);expected.append(dict(levels=list(r)));remaining-=pairset(r)
  assert run("design.greedy_pairwise_cover_int",dict(level_counts=levels))==expected
  rows=[list(rng.choice(candidates)) for j in range(rng.randrange(1,9))]
  assert run("design.audit_pairwise_coverage_int",dict(level_counts=levels,rows=[dict(levels=r) for r in rows]))==audit(levels,rows)
  n=rng.randrange(1,8);pdim=rng.randrange(1,min(4,n)+1);k=rng.randrange(pdim,n+1)
  candidates=[[rng.choice([lo,hi,-2,0,1]) for j in range(pdim)] for i in range(n)]
  neg,idx=min((-det(information(candidates,idx)),idx) for idx in combinations(range(n),k))
  assert run("design.d_optimal_subset_int",dict(candidates=candidates,count=k))==dict(determinant=str(-neg),ordinals=list(idx),full_rank=neg<0)
  qs=sorted(rng.sample(range(1,12),rng.randrange(2,8)));rows=[[rng.choice([lo,hi,-2,0,1]) for x in qs] for j in range(rng.randrange(1,9))]
  out=[];all_d=[]
  for j,row in enumerate(rows):
   d=[x-y for x,y in combinations(row,2) if x>y];all_d.extend(d);out.append(dict(ordinal=j,violating_pairs=len(d),severity=str(sum(d))))
  assert run("metrics.quantile_forecast_consistency_int",dict(quantiles=qs,scale=12,rows=[dict(predictions=r) for r in rows]))==dict(violating_rows=sum(x["violating_pairs"]>0 for x in out),violating_pairs=len(all_d),severity=str(sum(all_d)),max_pair_severity=str(max(all_d,default=0)),rows=out)
  groups=[]
  for i in range(2):
   r=[dict(value=rng.choice([lo,hi,-1,0,1]),weight=rng.choice([0,1,2,hi])) for j in range(rng.randrange(1,7))]
   if not sum(x["weight"] for x in r):r[0]["weight"]=1
   groups.append(r)
  a,b=groups;counts=Counter()
  for x,y in product(a,b):
   if x["weight"] and y["weight"]:counts[x["value"]+y["value"]]+=x["weight"]*y["weight"]
  assert run("probability.weighted_sum_distribution_int",dict(left=a,right=b))==[dict(value=str(v),probability=rat(F(c,sum(counts.values())))) for v,c in sorted(counts.items())]
  cap=rng.randrange(0,5);initial,terminal=rng.randrange(cap+1),rng.randrange(cap+1)
  periods=[dict(demand=rng.randrange(cap+2),purchase_limit=rng.randrange(cap+2),purchase_cost=rng.choice([0,1,2,hi]),holding_cost=rng.choice([0,1,2,hi])) for j in range(rng.randrange(1,5))]
  assert run("optimization.minimum_cost_inventory_plan_int",dict(periods=periods,capacity=cap,initial_stock=initial,terminal_stock=terminal))==inv_brute(periods,cap,initial,terminal)
 # Actual bounds and cross-atom composition.
 levels=[8,8,8];r=run("design.greedy_pairwise_cover_int",dict(level_counts=levels))
 assert run("design.audit_pairwise_coverage_int",dict(level_counts=levels,rows=r))==audit(levels,[x["levels"] for x in r])
 assert audit(levels,[x["levels"] for x in r])["complete"]
 c=[[1,0,0,0]]*12
 assert run("design.d_optimal_subset_int",dict(candidates=c,count=4))==dict(determinant="0",ordinals=[0,1,2,3],full_rank=False)
 cap_period=dict(demand=128,purchase_limit=128,purchase_cost=hi,holding_cost=0)
 assert run("optimization.minimum_cost_inventory_plan_int",dict(periods=[cap_period],capacity=128,initial_stock=0,terminal_stock=0))==dict(feasible=True,cost=str(128*hi),periods=[dict(ordinal=0,start_stock=0,purchase=128,end_stock=0)])
 for name,inp in [
  ("design.greedy_pairwise_cover_int",dict(level_counts=[8,8,8,2])),
  ("design.greedy_pairwise_cover_int",dict(level_counts=[1,0])),
  ("design.audit_pairwise_coverage_int",dict(level_counts=[2,2],rows=[dict(levels=[0,2])])),
  ("design.audit_pairwise_coverage_int",dict(level_counts=[2,2],rows=[dict(levels=[0,1])]*1025)),
  ("design.d_optimal_subset_int",dict(candidates=[[1,0],[1,1]],count=1)),
  ("design.d_optimal_subset_int",dict(candidates=[[1]]*13,count=1)),
  ("metrics.quantile_forecast_consistency_int",dict(quantiles=[2,1],scale=3,rows=[dict(predictions=[0,1])])),
  ("probability.weighted_sum_distribution_int",dict(left=[dict(value=1,weight=0)],right=[dict(value=1,weight=1)])),
  ("probability.weighted_sum_distribution_int",dict(left=[dict(value=1,weight=1)]*65,right=[dict(value=1,weight=1)])),
  ("optimization.minimum_cost_inventory_plan_int",dict(periods=[dict(demand=1,purchase_limit=1,purchase_cost=-1,holding_cost=0)],capacity=1,initial_stock=0,terminal_stock=0)),
  ("optimization.minimum_cost_inventory_plan_int",dict(periods=[cap_period],capacity=129,initial_stock=0,terminal_stock=0)),
 ]:run(name,inp,reject=True)
 print(f"PASS {count} independent exact design and planning cases/{refusals} refusals both DSL")
