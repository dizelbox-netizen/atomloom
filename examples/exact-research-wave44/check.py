"""Independent exact arithmetic oracles for six declared research estimators."""
from pathlib import Path
from fractions import Fraction as F
from collections import defaultdict
from itertools import combinations
from copy import deepcopy
import json,random,sys,tempfile,subprocess
names=["metrics.poisson_sampling_total_variance_int","metrics.cox_null_breslow_score_information_int","probability.dirichlet_posterior_moments_int","metrics.gini_split_impurity_int","metrics.survival_ipcw_brier_int","metrics.cluster_design_effect_unequal_int"]
ports=[dict(sample="records"),dict(rows="records"),dict(prior="array",counts="array"),dict(cells="records"),dict(observations="records",horizon="int64"),dict(sizes="array",rho_numerator="int64",rho_denominator="int64")]
ids=["ht","cox","dirichlet","split","ipcw","cluster"]
def rat(x):
 x=F(x);return dict(numerator=str(x.numerator),denominator=str(x.denominator))
def poisson(sample):
 t=sum(F(r["value"]*r["p_denominator"],r["p_numerator"]) for r in sample)
 v=sum(F(r["value"]**2*r["p_denominator"]*(r["p_denominator"]-r["p_numerator"]),r["p_numerator"]**2) for r in sample)
 return dict(sample_count=len(sample),total_estimate=rat(t),variance_estimate=rat(v))
def cox(rows):
 out=[];score=F();info=F();ne=0
 for t in sorted({r["time"] for r in rows if r["event"]}):
  risk=[r["covariate"] for r in rows if r["time"]>=t]
  ev=[r["covariate"] for r in rows if r["time"]==t and r["event"]]
  s=sum(F(x-y,len(risk)) for x in ev for y in risk)
  inf=F(len(ev)*sum((a-b)**2 for a,b in combinations(risk,2)),len(risk)**2)
  score+=s;info+=inf;ne+=len(ev);out.append(dict(time=t,risk_count=len(risk),event_count=len(ev),score=rat(s),information=rat(inf)))
 return dict(event_count=ne,score=rat(score),information=rat(info),event_times=out)
def dirichlet(prior,counts):
 a=[x+y for x,y in zip(prior,counts)];total=sum(a)
 m=[F(x,total) for x in a];cov=[[rat(F(x*(y+(i==j)),total*(total+1))-m[i]*m[j]) for j,y in enumerate(a)] for i,x in enumerate(a)]
 return dict(posterior_parameters=list(map(str,a)),posterior_total=str(total),means=list(map(rat,m)),covariance=cov)
def gini(cells):
 groups=defaultdict(dict);pool=defaultdict(int)
 for r in cells:
  k,c,n=r["partition"],r["class"],r["count"];groups[k][c]=n;pool[c]+=n
 def g(m):return F(2*sum(x*y for x,y in combinations(m.values(),2)),sum(m.values())**2)
 n=sum(pool.values());p=g(pool);weighted=sum(F(sum(m.values()),n)*g(m) for m in groups.values())
 return dict(total_count=str(n),parent_gini=rat(p),weighted_child_gini=rat(weighted),gain=rat(p-weighted),partitions=[dict(partition=k,count=str(sum(m.values())),gini=rat(g(m))) for k,m in sorted(groups.items())])
def brier(observations,horizon):
 included=[r for r in observations if r["event"] or r["time"]>horizon]
 weight=lambda r:F(r["censor_denominator"],r["censor_numerator"])
 err=lambda r:F((r["survival_denominator"]*int(r["time"]>horizon)-r["survival_numerator"])**2,r["survival_denominator"]**2)
 v=sum(weight(r)*err(r) for r in included);w=sum(weight(r) for r in included)
 return dict(count=len(observations),eligible_count=len(included),excluded_count=len(observations)-len(included),weighted_sum=rat(v),weight_sum=rat(w),ipcw_brier=rat(F(v,len(observations))))
def cluster(sizes,rho_numerator,rho_denominator):
 n=sum(sizes);pair_count=sum(m*(m-1)//2 for m in sizes);cov=F(2*pair_count*rho_numerator,rho_denominator);deff=1+cov/n
 return dict(cluster_count=len(sizes),individual_count=str(n),size_weighted_cluster_mean=rat(F(n+2*pair_count,n)),design_effect=rat(deff),effective_sample_size=rat(n/deff))
oracles=[poisson,cox,dirichlet,gini,brier,cluster]
def ht(y,n,d):return dict(value=y,p_numerator=n,p_denominator=d)
def cx(t,x,e):return dict(time=t,covariate=x,event=e)
def cell(k,c,n):return dict(partition=k,**{"class":c},count=n)
def obs(t,e,sn,sd,gn,gd):return dict(time=t,event=e,survival_numerator=sn,survival_denominator=sd,censor_numerator=gn,censor_denominator=gd)
samples=[dict(sample=[ht(6,1,2),ht(-3,1,1)]),dict(rows=[cx(1,0,True),cx(1,2,True),cx(1,1,False),cx(3,3,True)]),dict(prior=[1,2],counts=[2,1]),dict(cells=[cell(0,0,3),cell(0,1,1),cell(1,0,1),cell(1,1,3)]),dict(observations=[obs(2,True,1,2,1,2),obs(2,False,1,2,1,2),obs(4,False,3,4,1,2)],horizon=2),dict(sizes=[2,4],rho_numerator=1,rho_denominator=2)]
bad=[(0,dict(sample=[ht(1,0,1)])),(0,dict(sample=[ht(1,1,1)]*65)),(1,dict(rows=[cx(-1,0,True)])),(1,dict(rows=[cx(1,0,True)]*129)),(2,dict(prior=[0,1],counts=[1,2])),(2,dict(prior=[1,1],counts=[1])),(3,dict(cells=[cell(0,0,1),cell(0,0,2),cell(1,1,3)])),(3,dict(cells=[cell(0,0,1)])),(4,dict(observations=[obs(2,True,1,2,0,1)],horizon=2)),(4,dict(observations=[obs(2,True,3,2,1,1)],horizon=2)),(5,dict(sizes=[0,1],rho_numerator=1,rho_denominator=2)),(5,dict(sizes=[1],rho_numerator=-1,rho_denominator=2))]
def main():
 cli=Path(sys.argv[1]).resolve(strict=True);rng=random.Random(1838);lo,hi=-(1<<63),(1<<63)-1
 count=refusals=0
 with tempfile.TemporaryDirectory() as path:
  p=Path(path);j=p/"f.json";t=p/"f.loom";q=p/"in.json"
  def run(i,inp,reject=False):
   nonlocal count,refusals
   op=names[i]+"@1.0.0";ps=ports[i]
   j.write_text(json.dumps({"schema":1,"name":"probe","inputs":ps,"steps":[{"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in ps}}],"outputs":{"report":{"ref":"steps.r"}}}))
   t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ps.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ps)+");\noutput report=$steps.r;\n")
   q.write_text(json.dumps(inp));rs=[subprocess.run([cli,c,f,"--input",q],capture_output=True,timeout=20,stdin=subprocess.DEVNULL) for c,f in (("run",j),("run-text",t))]
   if reject:
    assert all(r.returncode==1 and not r.stdout.strip() for r in rs),(i,inp,[(r.returncode,r.stderr,r.stdout) for r in rs]);refusals+=1;return
   assert all(not r.returncode and not r.stderr for r in rs),(i,inp,[r.stderr for r in rs]);assert rs[0].stdout==rs[1].stdout
   assert json.loads(rs[0].stdout)["report"]==oracles[i](**inp),(i,inp,rs[0].stdout,oracles[i](**inp));count+=1
  for i,s in enumerate(samples):run(i,s)
  for _ in range(16):
   s=[]
   for j0 in range(rng.randrange(1,9)):
    d=rng.choice([1,2,5,hi]);s.append(ht(rng.choice([lo,hi,0,1,-4]),rng.choice([1,d]),d))
   run(0,dict(sample=s))
   run(1,dict(rows=[cx(rng.randrange(4),rng.choice([lo,hi,0,-2,5]),rng.choice([True,False])) for _ in range(rng.randrange(1,10))]))
   n=rng.randrange(2,8);run(2,dict(prior=[rng.choice([1,2,hi]) for _ in range(n)],counts=[rng.choice([0,2,hi]) for _ in range(n)]))
   run(3,dict(cells=[cell(i,j,rng.choice([1,2,hi])) for i in range(rng.randrange(2,5)) for j in range(rng.randrange(1,4))]))
   run(4,dict(observations=[obs(rng.randrange(5),rng.choice([True,False]),rng.randrange(5),4,rng.choice([1,4]),4) for _ in range(rng.randrange(1,10))],horizon=rng.randrange(5)))
   run(5,dict(sizes=[rng.choice([1,2,hi]) for _ in range(rng.randrange(1,10))],rho_numerator=rng.choice([0,1,hi]),rho_denominator=hi))
  ext=[dict(sample=[ht(hi,1,hi)]*64),dict(rows=[cx(1,lo,True),cx(1,hi,False)]*64),dict(prior=[hi]*32,counts=[hi]*32),dict(cells=[cell(i,j,hi) for i in range(16) for j in range(8)]),dict(observations=[obs(0,True,hi-1,hi,1,hi)]*64,horizon=0),dict(sizes=[hi]*128,rho_numerator=hi,rho_denominator=hi)]
  for i,s in enumerate(ext):run(i,s)
  for i,s in bad:run(i,s,True)
  # Also verify the editable six-step bundled sample, independently authored expected fixture.
  here=Path(__file__).parent; expected={ids[i]:oracles[i](**samples[i]) for i in range(6)}
  assert json.loads((here/"expected.json").read_text())==expected
  rs=[subprocess.run([cli,c,here/f,"--input",here/"input.json"],capture_output=True,timeout=25,stdin=subprocess.DEVNULL) for c,f in (("run","formula.json"),("run-text","formula.loom"))]
  assert all(r.returncode==0 and not r.stderr for r in rs) and rs[0].stdout==rs[1].stdout and json.loads(rs[0].stdout)==expected
 print(f"{count} exact, {refusals} whole refusals both DSL, bundled six-step fixture exact")
if __name__=="__main__":main()
