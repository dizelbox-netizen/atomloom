"""Exact independent synthetic experiment and optimization oracles in both DSL."""
from fractions import Fraction as F
from itertools import product
from pathlib import Path
from math import prod
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(998);lo,hi=-(1<<63),(1<<63)-1
def rat(x):return {"numerator":str(x.numerator),"denominator":str(x.denominator)}
ports={
 "metrics.factorial_two_level_effects_int":{"rows":"records"},
 "metrics.blocked_treatment_effect_int":{"rows":"records"},
 "metrics.jackknife_ratio_of_sums_int":{"rows":"records"},
 "metrics.grouped_residual_decomposition_int":{"rows":"records"},
 "optimization.minimum_cost_transport_int":{"supply":"array","demand":"array","costs":"array"},
 "optimization.minimum_identical_machine_makespan_int":{"durations":"array","machines":"int64"},
}
def average(a):return F(sum(a),len(a))
def transport_brute(s,d,c):
 def solve(i,d):
  if i==len(s):return [0] if not any(d) else []
  out=[]
  for row in product(*(range(x+1) for x in d)):
   if sum(row)!=s[i]:continue
   out.extend(sum(x*y for x,y in zip(row,c[i]))+sub for sub in solve(i+1,[x-y for x,y in zip(d,row)]))
  return out
 return min(solve(0,d))
with tempfile.TemporaryDirectory(prefix="exact-experiment-") as tmp:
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
  k=rng.randrange(1,4);rep=rng.randrange(1,4)
  rows=[dict(levels=list(levels),response=rng.choice([lo,hi,-2,0,3])) for levels in product([-1,1],repeat=k) for r in range(rep)];rng.shuffle(rows)
  results=[]
  for mask in range(1,1<<k):
   inds=[j for j in range(k) if mask>>j&1]
   plus=[r["response"] for r in rows if prod(r["levels"][i] for i in inds)==1]
   minus=[r["response"] for r in rows if prod(r["levels"][i] for i in inds)==-1]
   results.append(dict(factors=inds,effect=rat(average(plus)-average(minus))))
  assert run("metrics.factorial_two_level_effects_int",dict(rows=rows))==dict(factor_count=k,replicates_per_cell=rep,grand_mean=rat(average([r["response"] for r in rows])),effects=results)
  rows=[];expected=[];effects=[]
  for b in range(rng.randrange(1,5)):
   a=[rng.choice([lo,hi,-2,0,3]) for _ in range(rng.randrange(1,4))];t=[rng.choice([lo,hi,-2,0,3]) for _ in range(rng.randrange(1,4))];effect=average(t)-average(a);effects.append(effect)
   rows.extend(dict(block=b,treatment=0,response=x) for x in a);rows.extend(dict(block=b,treatment=1,response=x) for x in t)
   expected.append(dict(block=b,control_count=len(a),treatment_count=len(t),control_mean=rat(average(a)),treatment_mean=rat(average(t)),effect=rat(effect)))
  rng.shuffle(rows)
  assert run("metrics.blocked_treatment_effect_int",dict(rows=rows))==dict(effect=rat(average(effects)),blocks=expected)
  rows=[dict(numerator=rng.choice([lo,hi,-2,0,3]),denominator=rng.choice([1,2,hi])) for _ in range(rng.randrange(2,7))]
  est=lambda x:F(sum(r["numerator"] for r in x),sum(r["denominator"] for r in x))
  base=est(rows);rep=[est(rows[:j]+rows[j+1:]) for j in range(len(rows))];a=average(rep);n=len(rows)
  expected=dict(estimate=rat(base),replicate_mean=rat(a),bias_estimate=rat((n-1)*(a-base)),variance_estimate=rat(F(n-1,n)*sum((r-a)**2 for r in rep)),replicates=[dict(omitted_ordinal=j,estimate=rat(x)) for j,x in enumerate(rep)])
  assert run("metrics.jackknife_ratio_of_sums_int",dict(rows=rows))==expected
  rows=[];groups={};all_res=[]
  for g in range(rng.randrange(1,5)):
   v=[]
   for j in range(rng.randrange(1,5)):
    a,pred=rng.choice([lo,hi,0,1]),rng.choice([lo,hi,0,1]);rows.append(dict(group=g,actual=a,predicted=pred));v.append(pred-a)
   groups[g]=v;all_res.extend(v)
  mu=average(all_res);ms=average([v*v for v in all_res]);within=between=F(0);out=[]
  for g,v in groups.items():
   gm=average(v);var=average([(x-gm)**2 for x in v]);within+=F(len(v),len(all_res))*var;between+=F(len(v),len(all_res))*(gm-mu)**2
   out.append(dict(group=g,count=len(v),mean_residual=rat(gm),variance=rat(var),mean_squared_error=rat(average([x*x for x in v]))))
  rng.shuffle(rows);assert ms==within+between+mu**2
  assert run("metrics.grouped_residual_decomposition_int",dict(rows=rows))==dict(mean_residual=rat(mu),mean_squared_error=rat(ms),within_variance=rat(within),between_variance=rat(between),squared_bias=rat(mu**2),groups=out)
  n,m=rng.randrange(1,4),rng.randrange(1,4);s=[0]*n;d=[0]*m
  for j in range(rng.randrange(0,7)):s[rng.randrange(n)]+=1;d[rng.randrange(m)]+=1
  c=[[rng.choice([lo,hi,-2,0,3]) for j in range(m)] for i in range(n)]
  result=run("optimization.minimum_cost_transport_int",dict(supply=s,demand=d,costs=c))
  f=result["flows"];assert len(f)==n and all(len(r)==m for r in f) and all(x>=0 for r in f for x in r)
  assert list(map(sum,f))==s and [sum(r[j] for r in f) for j in range(m)]==d
  assert result["cost"]==str(sum(x*y for r,z in zip(f,c) for x,y in zip(r,z)))==str(transport_brute(s,d,c))
  n,m=rng.randrange(1,8),rng.randrange(1,5);dur=[rng.choice([0,1,2,3,hi]) for _ in range(n)]
  def objective(assign):return max(sum(v for v,j in zip(dur,assign) if j==machine) for machine in range(m))
  cost,assign=min((objective(a),a) for a in product(range(m),repeat=n))
  assert run("optimization.minimum_identical_machine_makespan_int",dict(durations=dur,machines=m))==dict(makespan=str(cost),machines=list(assign))
 # Exact bounds and wide arithmetic.
 rows=[dict(levels=list(x),response=hi) for x in product([-1,1],repeat=6) for _ in range(4)]
 r=run("metrics.factorial_two_level_effects_int",dict(rows=rows))
 assert r["grand_mean"]==rat(F(hi)) and len(r["effects"])==63 and all(x["effect"]==rat(F(0)) for x in r["effects"])
 r=run("optimization.minimum_cost_transport_int",dict(supply=[256],demand=[256],costs=[[lo]]));assert r==dict(cost=str(lo*256),flows=[[256]])
 assert run("optimization.minimum_identical_machine_makespan_int",dict(durations=[0]*10,machines=4))==dict(makespan="0",machines=[0]*10)
 for name,inp in [
  ("metrics.factorial_two_level_effects_int",dict(rows=[dict(levels=[-1],response=1)])),
  ("metrics.factorial_two_level_effects_int",dict(rows=rows+[rows[0]])),
  ("metrics.blocked_treatment_effect_int",dict(rows=[dict(block=0,treatment=1,response=1)])),
  ("metrics.jackknife_ratio_of_sums_int",dict(rows=[dict(numerator=1,denominator=0),dict(numerator=1,denominator=1)])),
  ("metrics.jackknife_ratio_of_sums_int",dict(rows=[dict(numerator=1,denominator=1)]*129)),
  ("metrics.grouped_residual_decomposition_int",dict(rows=[dict(group=0)])),
  ("metrics.grouped_residual_decomposition_int",dict(rows=[dict(group=0,actual=0,predicted=0)]*1025)),
  ("optimization.minimum_cost_transport_int",dict(supply=[1],demand=[2],costs=[[0]])),
  ("optimization.minimum_cost_transport_int",dict(supply=[257],demand=[257],costs=[[0]])),
  ("optimization.minimum_identical_machine_makespan_int",dict(durations=[-1],machines=2)),
  ("optimization.minimum_identical_machine_makespan_int",dict(durations=[1]*11,machines=2)),
 ]:run(name,inp,reject=True)
 print(f"PASS {count} independent exact experiment and optimization cases/{refusals} refusals both DSL")
