"""Exact oracles against both native DSL transports; synthetic inputs only."""
from fractions import Fraction as F
from itertools import product,combinations
from math import prod
from pathlib import Path
import json,subprocess,random,tempfile,sys
cli=Path(sys.argv[1]).resolve();rng=random.Random(938)
lo,hi=-(1<<63),(1<<63)-1
def rat(x):return {"numerator":str(x.numerator),"denominator":str(x.denominator)}
def mass(key,ps):return [{key:k,"probability":rat(p)} for k,p in enumerate(ps)]
def norm(a):return [F(x,sum(a)) for x in a]
ports={
 "probability.poisson_binomial_pmf_int":{"trials":"records"},
 "probability.hypergeometric_pmf_int":{"population":"int64","successes":"int64","draws":"int64"},
 "probability.markov_steps_int":{"initial_weights":"array","transition_weights":"array","steps":"int64"},
 "probability.markov_first_hit_cdf_int":{"initial_weights":"array","transition_weights":"array","steps":"int64","targets":"array"},
 "metrics.rolling_beta_int":{"rows":"records","window":"int64"},
 "metrics.drawdown_episodes_int":{"samples":"array"},
}
with tempfile.TemporaryDirectory(prefix="probability-series-") as tmp:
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
  trials=[];ps=[]
  for i in range(rng.randrange(1,7)):
   d=rng.choice([1,2,3,hi]);n=rng.choice([0,d,rng.randrange(d+1)]);trials.append(dict(numerator=n,denominator=d));ps.append(F(n,d))
  out=[F(0)]*(len(ps)+1)
  for bits in product((0,1),repeat=len(ps)):out[sum(bits)]+=prod(v if b else 1-v for b,v in zip(bits,ps))
  assert run("probability.poisson_binomial_pmf_int",{"trials":trials})==mass("successes",out)
  n=rng.randrange(0,10);k=rng.randrange(n+1);d=rng.randrange(n+1);counts={}
  for drawn in combinations(range(n),d):
   x=sum(i<k for i in drawn);counts[x]=counts.get(x,0)+1
  assert run("probability.hypergeometric_pmf_int",dict(population=n,successes=k,draws=d))==[dict(successes=i,probability=rat(F(c,sum(counts.values())))) for i,c in sorted(counts.items())]
  n=rng.randrange(1,4);steps=rng.randrange(0,5)
  def weight():
   x=[rng.choice([0,1,2,hi]) for _ in range(n)]
   if not sum(x):x[0]=1
   return x
  initial=weight();matrix=[weight() for _ in range(n)];target=sorted(rng.sample(range(n),rng.randrange(1,n+1)))
  inp=dict(initial_weights=initial,transition_weights=matrix,steps=steps)
  a=norm(initial);m=list(map(norm,matrix));out=[F(0)]*n;hit=[F(0)]*(steps+1)
  # Enumerate complete paths including zero-probability transitions.
  for path in product(range(n),repeat=steps+1):
   weight=a[path[0]]*prod(m[i][j] for i,j in zip(path,path[1:]))
   out[path[-1]]+=weight
   first=next((i for i,s in enumerate(path) if s in target),None)
   if first is not None:hit[first]+=weight
  assert run("probability.markov_steps_int",inp)==mass("state",out)
  assert run("probability.markov_first_hit_cdf_int",dict(inp,targets=target))==[dict(step=i,first_hit=rat(h),cumulative_hit=rat(sum(hit[:i+1]))) for i,h in enumerate(hit)]
  n=rng.randrange(2,13);rows=[dict(x=rng.choice([lo,hi,-1,0,2]),y=rng.choice([lo,hi,-1,0,2])) for _ in range(n)];w=rng.randrange(2,n+1)
  expected=[]
  for start in range(n-w+1):
   v=rows[start:start+w];xm=F(sum(p["x"] for p in v),w);ym=F(sum(p["y"] for p in v),w)
   xx=sum((p["x"]-xm)**2 for p in v);xy=sum((p["x"]-xm)*(p["y"]-ym) for p in v)
   beta=xy/xx if xx else None
   expected.append(dict(start=start,end=start+w,beta=rat(beta) if beta is not None else None,intercept=rat(ym-beta*xm) if beta is not None else None))
  assert run("metrics.rolling_beta_int",dict(rows=rows,window=w))==expected
  samples=[rng.choice([lo,hi,-1,0,3]) for _ in range(rng.randrange(1,17))]
  expected=[];i=0
  # Find each underwater block via first later recovery, not the native state machine.
  while i<len(samples)-1:
   if samples[i+1]>=samples[i]:i+=1;continue
   end=next((j for j in range(i+1,len(samples)) if samples[j]>=samples[i]),None)
   stop=len(samples) if end is None else end
   trough=min(range(i+1,stop),key=lambda j:(samples[j],j))
   expected.append(dict(peak_ordinal=i,trough_ordinal=trough,recovery_ordinal=end,peak_value=samples[i],trough_value=samples[trough],depth=str(samples[i]-samples[trough])))
   i=stop
  assert run("metrics.drawdown_episodes_int",dict(samples=samples))==expected
 # Actual algorithm caps, deterministic boundary cases.
 ps=[dict(numerator=1,denominator=2)]*64
 from math import comb
 expected=[F(comb(64,k),2**64) for k in range(65)]
 assert run("probability.poisson_binomial_pmf_int",dict(trials=ps))==mass("successes",expected)
 assert run("probability.hypergeometric_pmf_int",dict(population=512,successes=512,draws=512))==[dict(successes=512,probability=rat(F(1)))]
 m=dict(initial_weights=[1,0],transition_weights=[[1,1],[1,1]],steps=16)
 assert run("probability.markov_steps_int",m)==mass("state",[F(1,2),F(1,2)])
 assert run("probability.markov_first_hit_cdf_int",dict(m,targets=[1]))==[dict(step=i,first_hit=rat(F(0) if not i else F(1,2**i)),cumulative_hit=rat(1-F(1,2**i))) for i in range(17)]
 for name,inp in [
  ("probability.poisson_binomial_pmf_int",dict(trials=[])),
  ("probability.poisson_binomial_pmf_int",dict(trials=[dict(numerator=2,denominator=1)])),
  ("probability.poisson_binomial_pmf_int",dict(trials=ps+[ps[0]])),
  ("probability.hypergeometric_pmf_int",dict(population=513,successes=1,draws=1)),
  ("probability.hypergeometric_pmf_int",dict(population=2,successes=3,draws=1)),
  ("probability.markov_steps_int",dict(m,initial_weights=[0,0])),
  ("probability.markov_steps_int",dict(m,steps=17)),
  ("probability.markov_steps_int",dict(m,transition_weights=[[1,0],[0,0]])),
  ("probability.markov_first_hit_cdf_int",dict(m,targets=[1,1])),
  ("probability.markov_first_hit_cdf_int",dict(m,targets=[2])),
  ("metrics.rolling_beta_int",dict(rows=[dict(x=1,y=2)],window=1)),
  ("metrics.rolling_beta_int",dict(rows=[dict(x=1,y=2)]*1025,window=2)),
  ("metrics.drawdown_episodes_int",dict(samples=[])),
  ("metrics.drawdown_episodes_int",dict(samples=[1]*2049)),
 ]:run(name,inp,reject=True)
 print(f"PASS {count} independent exact probability and series cases/{refusals} refusals both DSL")
