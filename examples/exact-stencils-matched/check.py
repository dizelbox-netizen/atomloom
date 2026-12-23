"""Independent exact moment, formal identity and conditional variance oracles."""
from fractions import Fraction as F
from itertools import combinations
from math import factorial,comb
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1448);lo,hi=-(1<<63),(1<<63)-1
names=["math.finite_difference_derivative_weights_int","math.polynomial_series_reciprocal_int","math.polynomial_series_reversion_int","metrics.cochran_q_statistic_int","metrics.friedman_rank_statistic_int","metrics.cmh_score_statistic_int"]
ports=[dict(nodes="array",at="int64",order="int64"),dict(coefficients="array",terms="int64"),dict(coefficients="array",terms="int64"),dict(blocks="array"),dict(blocks="array"),dict(strata="records")]
def rat(x): return dict(numerator=str(F(x).numerator),denominator=str(F(x).denominator))
def read(x):return F(int(x["numerator"]),int(x["denominator"]))
def mul(a,b,n):return [sum(a[j]*b[i-j] for j in range(i+1) if j<len(a) and i-j<len(b)) for i in range(n)]
def compose(a,b,n):
 out=[0]*n
 for x in reversed(a):out=mul(out,b,n);out[0]+=x
 return out
def matched(a,binary):
 n,k=len(a),len(a[0]);ranks=a if binary else [[F(sum(y<x for y in r))+F(sum(y==x for y in r)+1,2) for x in r] for r in a]
 totals=list(map(sum,zip(*ranks)));centered=sum((x-F(sum(totals),k))**2 for x in totals)
 # Under independent within-block treatment permutations, one column's variance
 # is average squared deviation in that block. Contrast covariance is -v/(k-1).
 var=sum(F(sum((x-F(sum(r),k))**2 for x in r),k) for r in ranks)
 stat=rat(centered*(k-1)/(k*var)) if var else None
 out=dict(blocks=n,treatments=k,degrees_freedom=k-1,statistic=stat)
 if binary:out["success_counts"]=totals
 else:out.update(rank_sums=list(map(rat,totals)),tie_correction=rat(var/F(n*(k*k-1),12)))
 return out
def cmh(rows):
 score=var=F();informative=0
 for r in rows:
  a,b,c,d=map(r.get,"abcd");n=a+b+c+d;r1=a+b;c1=a+c
  if n<=50:
   distribution=[(x,F(comb(c1,x)*comb(n-c1,r1-x),comb(n,r1))) for x in range(max(0,r1-(n-c1)),min(r1,c1)+1)]
   mean=sum(x*p for x,p in distribution);v=sum(p*(x-mean)**2 for x,p in distribution)
  else:
   # Sum of sampled indicators plus covariances for distinct draws.
   p=F(c1,n);mean=r1*p;v=r1*p*(1-p)-F(r1*(r1-1),n-1)*p*(1-p)
  score+=a-mean;var+=v;informative+=v>0
 return dict(score=rat(score),variance=rat(var),informative_strata=informative,statistic=rat(score*score/var) if var else None)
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
 def stencil(x,at,k):
  out=list(map(read,run(0,dict(nodes=x,at=at,order=k))))
  assert len(out)==len(x)
  assert all(sum(w*(v-at)**j for w,v in zip(out,x))==(factorial(k) if j==k else 0) for j in range(len(x)))
 def inv(a,n):
  out=list(map(read,run(1,dict(coefficients=a,terms=n))))
  assert len(out)==n and mul(a,out,n)==[1]+[0]*(n-1)
 def rev(a,n):
  out=list(map(read,run(2,dict(coefficients=a,terms=n))))
  assert len(out)==n and not out[0] and compose(a,out,n)==([0,1]+[0]*n)[:n]
 for _ in range(16):
  x=rng.sample([lo,hi,*range(-15,16)],rng.randrange(1,9));stencil(x,rng.choice([lo,hi,0,2]),rng.randrange(len(x)))
  a=[rng.choice([lo,hi,-3,-1,1,2])]+[rng.randrange(-5,6) for _ in range(rng.randrange(0,5))];inv(a,rng.randrange(1,10));rev([0]+a,rng.randrange(1,10))
  n,k=rng.randrange(2,8),rng.randrange(3,8);a=[[rng.randrange(2) for _ in range(k)] for _ in range(n)];assert run(3,dict(blocks=a))==matched(a,True)
  a=[[rng.choice([lo,hi,-1,0,1]) for _ in range(k)] for _ in range(n)];assert run(4,dict(blocks=a))==matched(a,False)
  rows=[dict(zip("abcd",rng.choices(range(5),k=4))) for _ in range(rng.randrange(1,8))];rows=[r for r in rows if sum(r.values())] or [dict(a=1,b=0,c=0,d=0)];assert run(5,dict(strata=rows))==cmh(rows)
 stencil(list(range(16)),lo,15);inv([lo]+[hi]*15,16);rev([0,lo]+[hi]*14,16)
 a=[[1]*16 for _ in range(128)];assert run(3,dict(blocks=a))==matched(a,True)
 a=[[hi]*16 for _ in range(128)];assert run(4,dict(blocks=a))==matched(a,False)
 rows=[dict(a=hi,b=hi,c=hi,d=hi)]*128;assert run(5,dict(strata=rows))==cmh(rows)
 for i,inp in [(0,dict(nodes=[1,1],at=0,order=0)),(0,dict(nodes=list(range(17)),at=0,order=0)),(0,dict(nodes=[1],at=0,order=1)),(1,dict(coefficients=[0],terms=1)),(1,dict(coefficients=[1],terms=17)),(2,dict(coefficients=[1,1],terms=2)),(2,dict(coefficients=[0,0,1],terms=2)),(3,dict(blocks=[[0,1,2],[0,1,0]])),(3,dict(blocks=[[1]*3]*129)),(4,dict(blocks=[[0,1,2],[1,2]])),(4,dict(blocks=[[1]*17]*2)),(5,dict(strata=[dict(a=0,b=0,c=0,d=0)])),(5,dict(strata=[dict(a=-1,b=1,c=1,d=1)])),(5,dict(strata=[dict(a=1,b=1,c=1,d=1,extra=0)]))]:run(i,inp,True)
 print(f"{count} exact, {refusals} whole refusals, both DSL forms")
