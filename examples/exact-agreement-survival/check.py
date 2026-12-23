"""Independent exact agreement/survival statistics in both DSLs, synthetic data."""
from fractions import Fraction as F
from itertools import product
from math import comb,prod
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1358);lo,hi=-(1<<63),(1<<63)-1
def rat(x):return {"numerator":str(x.numerator),"denominator":str(x.denominator)}
def mean(a):return F(sum(a),len(a))
def sign(x):return (x>0)-(x<0)
def hypergeom(n0,n1,d):
 return [(k,F(comb(n1,k)*comb(n0,d-k),comb(n0+n1,d))) for k in range(max(0,d-n0),min(n1,d)+1)]
ports={
 "metrics.multiclass_matthews_squared_int":{"rows":"records","class_count":"int64"},
 "metrics.quadratic_weighted_kappa_int":{"rows":"records","class_count":"int64"},
 "metrics.intraclass_absolute_agreement_int":{"ratings":"array"},
 "metrics.interval_krippendorff_alpha_int":{"units":"records"},
 "metrics.two_group_logrank_statistic_int":{"observations":"records"},
 "metrics.competing_risk_incidence_int":{"observations":"records","cause_count":"int64"},
}
with tempfile.TemporaryDirectory(prefix="exact-agreement-survival-") as tmp:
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
  k=rng.randrange(2,6);n=rng.randrange(1,13);a=[rng.randrange(k) for j in range(n)];b=[rng.randrange(k) for j in range(n)]
  # Direct one-hot column-centering then Frobenius inner products.
  ac=[[F(int(x==j))-F(a.count(j),n) for j in range(k)] for x in a]
  bc=[[F(int(x==j))-F(b.count(j),n) for j in range(k)] for x in b]
  num=sum(x*y for ar,br in zip(ac,bc) for x,y in zip(ar,br));aa=sum(x*x for row in ac for x in row);bb=sum(x*x for row in bc for x in row)
  expected=dict(direction=sign(num),mcc_squared=rat(num*num/(aa*bb))) if aa and bb else dict(direction=None,mcc_squared=None)
  assert run("metrics.multiclass_matthews_squared_int",dict(rows=[dict(actual=x,predicted=y) for x,y in zip(a,b)],class_count=k))==expected
  observed=mean([(x-y)**2 for x,y in zip(a,b)]);expected=mean([(x-y)**2 for x,y in product(a,b)])
  assert run("metrics.quadratic_weighted_kappa_int",dict(rows=[dict(left=x,right=y) for x,y in zip(a,b)],class_count=k))==dict(observed_disagreement=rat(observed),expected_disagreement=rat(expected),kappa=rat(1-observed/expected) if expected else None)
  n,k=rng.randrange(2,6),rng.randrange(2,6);ratings=[[rng.choice([lo,hi,-1,0,2]) for j in range(k)] for i in range(n)]
  rs=list(map(mean,ratings));cs=list(map(mean,zip(*ratings)));grand=mean([v for row in ratings for v in row])
  msr=F(k,n-1)*sum((v-grand)**2 for v in rs);msc=F(n,k-1)*sum((v-grand)**2 for v in cs);mse=F(sum((ratings[i][j]-rs[i]-cs[j]+grand)**2 for i in range(n) for j in range(k)),(n-1)*(k-1))
  denom=msr+(k-1)*mse+F(k,n)*(msc-mse)
  assert run("metrics.intraclass_absolute_agreement_int",dict(ratings=ratings))==dict(subject_count=n,rater_count=k,ms_subject=rat(msr),ms_rater=rat(msc),ms_error=rat(mse),icc=rat((msr-mse)/denom) if denom else None)
  units=[[rng.choice([None,lo,hi,-1,0,2]) for j in range(rng.randrange(0,6))] for i in range(rng.randrange(1,6))]
  valid=[list(v for v in row if v is not None) for row in units];valid=[row for row in valid if len(row)>=2];all_v=[v for row in valid for v in row]
  if all_v:
   do=sum(F(sum((x-y)**2 for x in row for y in row),len(row)-1) for row in valid)/len(all_v)
   de=F(sum((x-y)**2 for x in all_v for y in all_v),len(all_v)*(len(all_v)-1))
   expected=dict(used_units=len(valid),used_ratings=len(all_v),observed_disagreement=rat(do),expected_disagreement=rat(de),alpha=rat(1-do/de) if de else None)
  else:expected=dict(used_units=0,used_ratings=0,observed_disagreement=None,expected_disagreement=None,alpha=None)
  assert run("metrics.interval_krippendorff_alpha_int",dict(units=[dict(ratings=r) for r in units]))==expected
  obs=[dict(time=rng.randrange(0,5),group=g,event=bool(rng.randrange(2))) for g in [0,1] for j in range(rng.randrange(1,6))];rng.shuffle(obs)
  times=sorted({r["time"] for r in obs});out=[];obs1=0;expected=variance=F(0)
  for t in times:
   risk=[sum(r["time"]>=t and r["group"]==g for r in obs) for g in [0,1]]
   events=[sum(r["time"]==t and r["group"]==g and r["event"] for r in obs) for g in [0,1]]
   censor=[sum(r["time"]==t and r["group"]==g and not r["event"] for r in obs) for g in [0,1]]
   dist=hypergeom(*risk,sum(events));exp=sum(k*p for k,p in dist);var=sum((k-exp)**2*p for k,p in dist)
   obs1+=events[1];expected+=exp;variance+=var
   out.append(dict(time=t,risk_0=risk[0],risk_1=risk[1],events_0=events[0],events_1=events[1],censored_0=censor[0],censored_1=censor[1],expected_1=rat(exp),variance=rat(var)))
  diff=obs1-expected
  assert run("metrics.two_group_logrank_statistic_int",dict(observations=obs))==dict(observed_1=obs1,expected_1=rat(expected),observed_minus_expected_1=rat(diff),variance=rat(variance),chi_squared=rat(diff**2/variance) if variance else None,rows=out)
  k=rng.randrange(1,5);obs=[dict(time=rng.randrange(0,5),cause=rng.randrange(k+1)) for i in range(rng.randrange(1,12))]
  times=sorted({r["time"] for r in obs});risk=[sum(r["time"]>=t for r in obs) for t in times];events=[[sum(r["time"]==t and r["cause"]==c for r in obs) for c in range(1,k+1)] for t in times];out=[]
  for j,t in enumerate(times):
   survival=prod(1-F(sum(events[i]),risk[i]) for i in range(j+1))
   incidence=[sum(prod(1-F(sum(events[z]),risk[z]) for z in range(i))*F(events[i][c],risk[i]) for i in range(j+1)) for c in range(k)]
   assert survival+sum(incidence)==1
   out.append(dict(time=t,risk=risk[j],events=events[j],censored=sum(r["time"]==t and r["cause"]==0 for r in obs),survival=rat(survival),incidence=list(map(rat,incidence))))
  assert run("metrics.competing_risk_incidence_int",dict(observations=obs,cause_count=k))==out
 # Boundary/cap fixtures with analytic expected values.
 a=[i%64 for i in range(4096)]
 assert run("metrics.multiclass_matthews_squared_int",dict(rows=[dict(actual=x,predicted=x) for x in a],class_count=64))==dict(direction=1,mcc_squared=rat(F(1)))
 # Identical ordinal ratings: observed 0; expected squared difference 2*population variance.
 ex=2*F(64**2-1,12)
 assert run("metrics.quadratic_weighted_kappa_int",dict(rows=[dict(left=x,right=x) for x in a],class_count=64))==dict(observed_disagreement=rat(F(0)),expected_disagreement=rat(ex),kappa=rat(F(1)))
 ratings=[[hi]*64 for i in range(64)]
 assert run("metrics.intraclass_absolute_agreement_int",dict(ratings=ratings))==dict(subject_count=64,rater_count=64,ms_subject=rat(F(0)),ms_rater=rat(F(0)),ms_error=rat(F(0)),icc=None)
 assert run("metrics.interval_krippendorff_alpha_int",dict(units=[dict(ratings=[hi]*64)]*512))==dict(used_units=512,used_ratings=32768,observed_disagreement=rat(F(0)),expected_disagreement=rat(F(0)),alpha=None)
 obs=[dict(time=1,group=i%2,event=False) for i in range(256)]
 assert run("metrics.two_group_logrank_statistic_int",dict(observations=obs))==dict(observed_1=0,expected_1=rat(F(0)),observed_minus_expected_1=rat(F(0)),variance=rat(F(0)),chi_squared=None,rows=[dict(time=1,risk_0=128,risk_1=128,events_0=0,events_1=0,censored_0=128,censored_1=128,expected_1=rat(F(0)),variance=rat(F(0)))])
 obs=[dict(time=1,cause=i%8+1) for i in range(128)]
 assert run("metrics.competing_risk_incidence_int",dict(observations=obs,cause_count=8))==[dict(time=1,risk=128,events=[16]*8,censored=0,survival=rat(F(0)),incidence=[rat(F(1,8))]*8)]
 for name,inp in [
  ("metrics.multiclass_matthews_squared_int",dict(rows=[dict(actual=0,predicted=2)],class_count=2)),
  ("metrics.quadratic_weighted_kappa_int",dict(rows=[dict(left=0,right=0)],class_count=1)),
  ("metrics.intraclass_absolute_agreement_int",dict(ratings=[[1,2]])),
  ("metrics.intraclass_absolute_agreement_int",dict(ratings=[[1,2]]*65)),
  ("metrics.interval_krippendorff_alpha_int",dict(units=[dict(ratings=["x",1])])),
  ("metrics.interval_krippendorff_alpha_int",dict(units=[dict(ratings=[1,2])]*513)),
  ("metrics.two_group_logrank_statistic_int",dict(observations=[dict(time=1,group=1,event=True)])),
  ("metrics.two_group_logrank_statistic_int",dict(observations=[dict(time=1,group=1,event=True)]*257)),
  ("metrics.competing_risk_incidence_int",dict(observations=[dict(time=1,cause=3)],cause_count=2)),
  ("metrics.competing_risk_incidence_int",dict(observations=[dict(time=1,cause=1)]*129,cause_count=2)),
 ]:run(name,inp,reject=True)
 print(f"PASS {count} independent exact agreement and survival cases/{refusals} refusals both DSL")
