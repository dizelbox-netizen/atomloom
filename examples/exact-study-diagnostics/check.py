"""Independent exact descriptive study diagnostics, both DSLs, synthetic data."""
from fractions import Fraction as F
from itertools import product
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1388);lo,hi=-(1<<63),(1<<63)-1
def rat(x):return {"numerator":str(x.numerator),"denominator":str(x.denominator)}
def mean(a):return F(sum(a),len(a))
def sign(x):return (x>0)-(x<0)
def dot(a,b):return sum(x*y for x,y in zip(a,b))
def fit(rows):
 if len(rows)<2:return None
 x,y=zip(*rows);xm,ym=mean(x),mean(y);v=sum((z-xm)**2 for z in x)
 if not v:return None
 beta=sum((a-xm)*(b-ym) for a,b in rows)/v
 return dict(intercept=rat(ym-beta*xm),slope=rat(beta))
def read(x):return F(int(x["numerator"]),int(x["denominator"]))
ports={
 "metrics.difference_in_differences_int":{"rows":"records"},
 "metrics.standardized_mean_difference_squared_int":{"left":"array","right":"array"},
 "metrics.inverse_probability_weighted_effect_int":{"rows":"records"},
 "optimization.synthetic_control_grid_int":{"targets":"array","donors":"array","pre_count":"int64","grid_total":"int64"},
 "metrics.regression_discontinuity_local_linear_int":{"rows":"records","threshold":"int64","bandwidth":"int64"},
 "metrics.cluster_robust_mean_variance_int":{"rows":"records"},
}
with tempfile.TemporaryDirectory(prefix="exact-study-diagnostics-") as tmp:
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
  groups={(g,p0):[rng.choice([lo,hi,-1,0,2]) for j in range(rng.randrange(1,5))] for g,p0 in product(range(2),repeat=2)}
  rows=[dict(group=g,post=p0,outcome=y) for (g,p0),ys in groups.items() for y in ys];rng.shuffle(rows)
  means={k:mean(v) for k,v in groups.items()};c=means[0,1]-means[0,0];t=means[1,1]-means[1,0]
  assert run("metrics.difference_in_differences_int",dict(rows=rows))==dict(control_change=rat(c),treatment_change=rat(t),contrast=rat(t-c),cells=[dict(group=g,post=p0,count=len(groups[g,p0]),mean=rat(means[g,p0])) for g,p0 in sorted(groups)])
  a=[rng.choice([lo,hi,-1,0,2]) for j in range(rng.randrange(1,8))];b=[rng.choice([lo,hi,-1,0,2]) for j in range(rng.randrange(1,8))]
  lm,rm=mean(a),mean(b);lv=mean([(x-lm)**2 for x in a]);rv=mean([(x-rm)**2 for x in b]);pv=(lv+rv)/2;delta=lm-rm
  assert run("metrics.standardized_mean_difference_squared_int",dict(left=a,right=b))==dict(left_mean=rat(lm),right_mean=rat(rm),left_variance=rat(lv),right_variance=rat(rv),pooled_variance=rat(pv),direction=sign(delta),smd_squared=rat(delta*delta/pv) if pv else None)
  rows=[dict(treated=bool(g),outcome=rng.choice([lo,hi,-1,0,2]),propensity_numerator=rng.randrange(1,4),propensity_denominator=4) for g in range(2) for j in range(rng.randrange(1,5))];rng.shuffle(rows)
  arms=[];totals=[];means=[]
  for g in [False,True]:
   selected=[row for row in rows if row["treated"]==g];weights=[]
   for row in selected:
    p0=F(row["propensity_numerator"],row["propensity_denominator"]);weights.append(1/p0 if g else 1/(1-p0))
   weighted=dot(weights,[r["outcome"] for r in selected]);total=sum(weights);mu=weighted/total;ess=total**2/sum(w*w for w in weights)
   means.append(mu);totals.append(weighted);arms.append(dict(treated=g,count=len(selected),weight_sum=rat(total),weighted_mean=rat(mu),effective_sample_size=rat(ess)))
  assert run("metrics.inverse_probability_weighted_effect_int",dict(rows=rows))==dict(horvitz_thompson=rat((totals[1]-totals[0])/len(rows)),hajek=rat(means[1]-means[0]),groups=arms)
  n,k=rng.randrange(1,7),rng.randrange(1,5);grid=rng.randrange(1,5);pre=rng.randrange(1,n+1);targets=[rng.choice([lo,hi,-1,0,2]) for i in range(n)];donors=[[rng.choice([lo,hi,-1,0,2]) for j in range(k)] for i in range(n)]
  def predict(w):return [F(dot(row,w),grid) for row in donors]
  def mse(w):return mean([(y-q)**2 for y,q in zip(targets[:pre],predict(w)[:pre])])
  score,w=min((mse(w),w) for w in product(range(grid+1),repeat=k) if sum(w)==grid)
  assert run("optimization.synthetic_control_grid_int",dict(targets=targets,donors=donors,pre_count=pre,grid_total=grid))==dict(weight_counts=list(w),grid_total=grid,pre_mse=rat(score),rows=[dict(ordinal=i,pre=i<pre,prediction=rat(q),residual=rat(y-q)) for i,(y,q) in enumerate(zip(targets,predict(w)))])
  rows=[dict(running=rng.choice([lo,hi,-3,-2,-1,0,1,2,3]),outcome=rng.choice([lo,hi,-1,0,2])) for i in range(rng.randrange(1,13))]
  threshold=rng.choice([lo,hi,-1,0,1]);bandwidth=rng.choice([1,2,3,hi]);l,r=[],[]
  for row in rows:
   x=row["running"]-threshold
   if abs(x)<=bandwidth:(l if x<0 else r).append((x,row["outcome"]))
  lf,rf=fit(l),fit(r);defined=lf is not None and rf is not None
  assert run("metrics.regression_discontinuity_local_linear_int",dict(rows=rows,threshold=threshold,bandwidth=bandwidth))==dict(defined=defined,left_count=len(l),right_count=len(r),left=lf,right=rf,jump=rat(read(rf["intercept"])-read(lf["intercept"])) if defined else None)
  groups=[[rng.choice([lo,hi,-1,0,2]) for i in range(rng.randrange(1,5))] for g in range(rng.randrange(1,6))];all_y=[y for a in groups for y in a];mu=mean(all_y);res=[sum(y-mu for y in a) for a in groups];g,n=len(groups),len(all_y)
  rows=[dict(cluster=i,outcome=y) for i,a in enumerate(groups) for y in a];rng.shuffle(rows)
  assert run("metrics.cluster_robust_mean_variance_int",dict(rows=rows))==dict(mean=rat(mu),cluster_count=g,variance=rat(F(g,(g-1)*n*n)*sum(x*x for x in res)) if g>1 else None,clusters=[dict(cluster=i,count=len(a),residual_sum=rat(x)) for i,(a,x) in enumerate(zip(groups,res))])
 # Exact caps and analytic constant data.
 rows=[dict(group=g,post=p0,outcome=hi) for g,p0 in product(range(2),repeat=2) for _ in range(256)]
 assert run("metrics.difference_in_differences_int",dict(rows=rows))==dict(control_change=rat(F(0)),treatment_change=rat(F(0)),contrast=rat(F(0)),cells=[dict(group=g,post=p0,count=256,mean=rat(F(hi))) for g,p0 in product(range(2),repeat=2)])
 assert run("metrics.standardized_mean_difference_squared_int",dict(left=[lo]*1024,right=[lo]*1024))==dict(left_mean=rat(F(lo)),right_mean=rat(F(lo)),left_variance=rat(F(0)),right_variance=rat(F(0)),pooled_variance=rat(F(0)),direction=0,smd_squared=None)
 rows=[dict(treated=bool(g),outcome=hi,propensity_numerator=1,propensity_denominator=2) for g in range(2) for i in range(64)]
 assert run("metrics.inverse_probability_weighted_effect_int",dict(rows=rows))==dict(horvitz_thompson=rat(F(0)),hajek=rat(F(0)),groups=[dict(treated=bool(g),count=64,weight_sum=rat(F(128)),weighted_mean=rat(F(hi)),effective_sample_size=rat(F(64))) for g in range(2)])
 assert run("optimization.synthetic_control_grid_int",dict(targets=[hi]*64,donors=[[hi]*5 for i in range(64)],pre_count=64,grid_total=12))==dict(weight_counts=[0,0,0,0,12],grid_total=12,pre_mse=rat(F(0)),rows=[dict(ordinal=i,pre=True,prediction=rat(F(hi)),residual=rat(F(0))) for i in range(64)])
 rows=[dict(running=x,outcome=x+2) for x in range(-512,512)]
 r=run("metrics.regression_discontinuity_local_linear_int",dict(rows=rows,threshold=0,bandwidth=512));assert r==dict(defined=True,left_count=512,right_count=512,left=dict(intercept=rat(F(2)),slope=rat(F(1))),right=dict(intercept=rat(F(2)),slope=rat(F(1))),jump=rat(F(0)))
 rows=[dict(cluster=i,outcome=hi) for i in range(1024)]
 assert run("metrics.cluster_robust_mean_variance_int",dict(rows=rows))==dict(mean=rat(F(hi)),cluster_count=1024,variance=rat(F(0)),clusters=[dict(cluster=i,count=1,residual_sum=rat(F(0))) for i in range(1024)])
 for name,inp in [
  ("metrics.difference_in_differences_int",dict(rows=[dict(group=0,post=0,outcome=1)])),
  ("metrics.difference_in_differences_int",dict(rows=[dict(group=0,post=0,outcome=1)]*1025)),
  ("metrics.standardized_mean_difference_squared_int",dict(left=[],right=[1])),
  ("metrics.standardized_mean_difference_squared_int",dict(left=[1]*1025,right=[1])),
  ("metrics.inverse_probability_weighted_effect_int",dict(rows=[dict(treated=True,outcome=1,propensity_numerator=0,propensity_denominator=1)])),
  ("metrics.inverse_probability_weighted_effect_int",dict(rows=[dict(treated=True,outcome=1,propensity_numerator=1,propensity_denominator=2)]*129)),
  ("optimization.synthetic_control_grid_int",dict(targets=[1],donors=[[1]],pre_count=1,grid_total=13)),
  ("optimization.synthetic_control_grid_int",dict(targets=[1,2],donors=[[1]],pre_count=1,grid_total=2)),
  ("metrics.regression_discontinuity_local_linear_int",dict(rows=[dict(running=0,outcome=1)],threshold=0,bandwidth=0)),
  ("metrics.regression_discontinuity_local_linear_int",dict(rows=[dict(running=0,outcome=1)]*1025,threshold=0,bandwidth=1)),
  ("metrics.cluster_robust_mean_variance_int",dict(rows=[dict(outcome=1)])),
  ("metrics.cluster_robust_mean_variance_int",dict(rows=[dict(cluster=0,outcome=1)]*1025)),
 ]:run(name,inp,reject=True)
 print(f"PASS {count} independent exact study diagnostics cases/{refusals} refusals both DSL")
