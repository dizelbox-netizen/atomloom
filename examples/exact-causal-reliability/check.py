"""Exact declared-model sensitivity, calibration and reliability oracles."""
from fractions import Fraction as F
from itertools import product
from math import comb,prod,factorial
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1778);lo,hi=-(1<<63),(1<<63)-1
names=["metrics.augmented_inverse_probability_weighted_effect_int","metrics.rosenbaum_matched_sign_sensitivity_int","metrics.capture_recapture_chapman_int","metrics.inverse_variance_meta_analysis_int","probability.beta_posterior_interval_mass_int","probability.k_of_n_component_importance_int"]
ports=[dict(rows="records"),dict(differences="array",gamma_numerator="int64",gamma_denominator="int64"),dict(first="int64",second="int64",overlap="int64"),dict(studies="records"),dict(alpha="int64",beta="int64",successes="int64",failures="int64",lower_numerator="int64",lower_denominator="int64",upper_numerator="int64",upper_denominator="int64"),dict(components="records",required="int64")]
def rat(x):return dict(numerator=str(F(x).numerator),denominator=str(F(x).denominator))
def mean(a):return F(sum(a),len(a))
def aipw(rows):
 scores=[]
 for r in rows:
  t=int(r["treated"]);p=F(r["propensity_numerator"],r["propensity_denominator"]);y,x,z=r["outcome"],r["mu0"],r["mu1"]
  # Separate augmented arm estimates; score is arm1 minus arm0.
  scores.append(F(t*y,p)-(F(t,p)-1)*z-(F((1-t)*y,1-p)-(F(1-t,1-p)-1)*x))
 n=len(scores);m=mean(scores);variance=sum((s-m)**2 for s in scores)/(n*(n-1))
 return dict(count=n,treated_count=sum(r["treated"] for r in rows),effect=rat(m),score_mean_variance=rat(variance),scores=list(map(rat,scores)))
def rosenbaum(a,g,d):
 p=sum(x>0 for x in a);q=sum(x<0 for x in a);n=p+q
 def tail(v):return sum(comb(n,j)*v**j*(1-v)**(n-j) for j in range(p,n+1))
 return dict(positive=p,negative=q,tied=len(a)-n,lower_tail_probability_bound=rat(tail(F(d,g+d))),upper_tail_probability_bound=rat(tail(F(g,g+d))))
def capture(a,b,m):
 u=a+b-m;extra=F((a-m)*(b-m),m+1);return dict(observed_union=str(u),estimate=rat(u+extra),variance_estimate=rat(extra*F((a+1)*(b+1),(m+1)*(m+2))))
def meta(rows):
 e=[F(r["effect_numerator"],r["effect_denominator"]) for r in rows];v=[F(r["variance_numerator"],r["variance_denominator"]) for r in rows];w=[1/x for x in v];s=sum(w);fixed=F(sum(x*y for x,y in zip(w,e)),s);q=sum(wi*wj*(xi-xj)**2/s for i,(wi,xi) in enumerate(zip(w,e)) for wj,xj in zip(w[i+1:],e[i+1:]));df=len(w)-1;c=2*sum(wi*wj for i,wi in enumerate(w) for wj in w[i+1:])/s;tau=max(F(),(q-df)/c);wr=[1/(x+tau) for x in v];sr=sum(wr)
 return dict(studies=len(w),degrees_freedom=df,fixed_effect=rat(fixed),fixed_variance=rat(1/s),heterogeneity_q=rat(q),tau_squared_dl=rat(tau),random_effect=rat(sum(x*y for x,y in zip(wr,e))/sr),random_variance=rat(1/sr))
def beta(a,b,s,f,l,ld,u,ud):
 a+=s;b+=f;lo0,hi0=F(l,ld),F(u,ud)
 # Integrate integer beta density by binomial expansion of (1-x)^(b-1).
 norm=F(factorial(a+b-1),factorial(a-1)*factorial(b-1));mass=norm*sum((-1)**j*comb(b-1,j)*(hi0**(a+j)-lo0**(a+j))/(a+j) for j in range(b))
 return dict(posterior_alpha=a,posterior_beta=b,posterior_mean=rat(F(a,a+b)),interval_mass=rat(mass))
def importance(rows,k):
 p=[F(r["numerator"],r["denominator"]) for r in rows];n=len(p);mass=F();imp=[F() for _ in p]
 for path in product([0,1],repeat=n):
  w=prod(q if j else 1-q for q,j in zip(p,path));s=sum(path)
  if s>=k:mass+=w
  for i,j in enumerate(path):
   if s-j==k-1:imp[i]+=w
 return dict(required=k,reliability=rat(mass),importance=[dict(component=i,pivotal_probability=rat(x)) for i,x in enumerate(imp)])
with tempfile.TemporaryDirectory() as tmp:
 p=Path(tmp);count=refusals=0
 def run(i,inp,reject=False):
  global count,refusals
  op=names[i]+"@1.0.0";ps=ports[i];j=p/"f.json";t=p/"f.loom";q=p/"in.json"
  j.write_text(json.dumps({"schema":1,"name":"probe","inputs":ps,"steps":[{"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in ps}}],"outputs":{"report":{"ref":"steps.r"}}}))
  t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ps.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ps)+");\noutput report=$steps.r;\n")
  q.write_text(json.dumps(inp));rs=[subprocess.run([cli,c,path,"--input",q],capture_output=True,timeout=20) for c,path in (("run",j),("run-text",t))]
  if reject:
   assert all(r.returncode and not r.stdout.strip() for r in rs),(i,inp,rs);refusals+=1;return
  assert all(not r.returncode for r in rs),(i,inp,[r.stderr for r in rs]);assert rs[0].stdout==rs[1].stdout;count+=1;return json.loads(rs[0].stdout)["report"]
 for _ in range(16):
  rows=[]
  for j in range(rng.randrange(2,9)):
   d=rng.choice([2,3,hi]);rows.append(dict(treated=rng.choice([True,False]),outcome=rng.choice([lo,hi,-1,0,1]),mu0=rng.choice([lo,hi,-1,0,1]),mu1=rng.choice([lo,hi,-1,0,1]),propensity_numerator=rng.choice([1,d-1]),propensity_denominator=d))
  assert run(0,dict(rows=rows))==aipw(rows)
  a=rng.choices([lo,hi,-1,0,1],k=rng.randrange(1,20));g=rng.choice([1,2,hi]);d=rng.choice([1,g]);assert run(1,dict(differences=a,gamma_numerator=g,gamma_denominator=d))==rosenbaum(a,g,d)
  a,b=rng.choice([1,2,hi]),rng.choice([1,2,hi]);m=rng.choice([0,min(a,b)]);assert run(2,dict(first=a,second=b,overlap=m))==capture(a,b,m)
  rows=[dict(effect_numerator=rng.choice([lo,hi,-1,0,1]),effect_denominator=rng.choice([1,2,hi]),variance_numerator=rng.choice([1,2,hi]),variance_denominator=rng.choice([1,2,hi])) for _ in range(rng.randrange(2,8))];assert run(3,dict(studies=rows))==meta(rows)
  a,b,s,f=[rng.randrange(1,6) for _ in range(4)];ld,ud=rng.choice([1,3,hi]),rng.choice([1,3,hi]);l,u=0,rng.choice([1,ud]);assert run(4,dict(alpha=a,beta=b,successes=s,failures=f,lower_numerator=l,lower_denominator=ld,upper_numerator=u,upper_denominator=ud))==beta(a,b,s,f,l,ld,u,ud)
  rows=[dict(numerator=rng.randrange(4),denominator=3) for _ in range(rng.randrange(1,9))];k=rng.randrange(1,len(rows)+1);assert run(5,dict(components=rows,required=k))==importance(rows,k)
 rows=[dict(treated=True,outcome=hi,mu0=lo,mu1=hi,propensity_numerator=1,propensity_denominator=hi)]*64;assert run(0,dict(rows=rows))==aipw(rows)
 a=[lo,hi]*32;assert run(1,dict(differences=a,gamma_numerator=hi,gamma_denominator=hi-1))==rosenbaum(a,hi,hi-1)
 assert run(2,dict(first=hi,second=hi,overlap=0))==capture(hi,hi,0)
 rows=[dict(effect_numerator=hi,effect_denominator=1,variance_numerator=hi,variance_denominator=1)]*32;assert run(3,dict(studies=rows))==meta(rows)
 assert run(4,dict(alpha=64,beta=64,successes=0,failures=0,lower_numerator=1,lower_denominator=hi,upper_numerator=hi-1,upper_denominator=hi))==beta(64,64,0,0,1,hi,hi-1,hi)
 rows=[dict(numerator=1,denominator=2)]*32;k=16;assert run(5,dict(components=rows,required=k))==dict(required=k,reliability=rat(F(sum(comb(32,j) for j in range(k,33)),2**32)),importance=[dict(component=i,pivotal_probability=rat(F(comb(31,k-1),2**31))) for i in range(32)])
 for i,inp in [(0,dict(rows=[dict(treated=True,outcome=0,mu0=0,mu1=0,propensity_numerator=0,propensity_denominator=1)]*2)),(0,dict(rows=[dict(treated=True,outcome=0,mu0=0,mu1=0,propensity_numerator=1,propensity_denominator=2)])),(1,dict(differences=[1],gamma_numerator=1,gamma_denominator=2)),(1,dict(differences=[1]*65,gamma_numerator=1,gamma_denominator=1)),(2,dict(first=0,second=1,overlap=0)),(2,dict(first=1,second=2,overlap=2)),(3,dict(studies=[dict(effect_numerator=1,effect_denominator=1,variance_numerator=1,variance_denominator=1)])),(3,dict(studies=[dict(effect_numerator=1,effect_denominator=1,variance_numerator=0,variance_denominator=1)]*2)),(4,dict(alpha=0,beta=1,successes=0,failures=0,lower_numerator=0,lower_denominator=1,upper_numerator=1,upper_denominator=1)),(4,dict(alpha=64,beta=64,successes=1,failures=0,lower_numerator=0,lower_denominator=1,upper_numerator=1,upper_denominator=1)),(4,dict(alpha=1,beta=1,successes=0,failures=0,lower_numerator=1,lower_denominator=1,upper_numerator=0,upper_denominator=1)),(5,dict(components=[dict(numerator=0,denominator=1)],required=0)),(5,dict(components=[dict(numerator=2,denominator=1)],required=1)),(5,dict(components=[dict(numerator=1,denominator=2)]*33,required=1))]:run(i,inp,True)
 print(f"{count} exact, {refusals} whole refusals, both DSL forms")
