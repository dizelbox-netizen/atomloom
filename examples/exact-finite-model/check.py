"""Independent finite-field, state evidence and exact conditional test oracles."""
from fractions import Fraction as F
from math import comb,prod
from itertools import product,combinations
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1658);lo,hi=-(1<<63),(1<<63)-1
names=["math.polynomial_irreducible_mod_prime_int","math.polynomial_inverse_mod_prime_int","probability.hidden_markov_forward_backward_int","probability.markov_strong_lumpability_int","metrics.poisson_rate_conditional_exact_test_int","metrics.cochran_armitage_trend_statistic_int"]
ports=[dict(coefficients="array",prime="int64"),dict(coefficients="array",modulus="array",prime="int64"),dict(initial_weights="array",transition_weights="array",emission_weights="array",observations="array"),dict(transition_weights="array",groups="array"),dict(left_count="int64",right_count="int64",left_exposure="int64",right_exposure="int64"),dict(rows="records")]
def rat(x):return dict(numerator=str(F(x).numerator),denominator=str(F(x).denominator))
def trim(a):
 while a and not a[-1]:a.pop()
 return a
def rem(a,b,p):
 a=trim([v%p for v in a]);b=trim([v%p for v in b])
 for i in range(len(a)-1,len(b)-2,-1):
  f=a[i]*pow(b[-1],-1,p)%p
  for j,v in enumerate(b):a[i-len(b)+1+j]=(a[i-len(b)+1+j]-f*v)%p
 return trim(a)
def irreducible(a,p):
 n=len(trim([v%p for v in a]))-1
 return all(rem(a,list(b)+[1],p) for k in range(1,n//2+1) for b in product(range(p),repeat=k))
def poly_mul(a,b):return [sum(x*b[k-i] for i,x in enumerate(a) if 0<=k-i<len(b)) for k in range(len(a)+len(b)-1)]
def inverse(a,b,p):
 n=len(trim([v%p for v in b]))-1
 for candidate in product(range(p),repeat=n):
  if rem(poly_mul(a,candidate),b,p)==[1]:return dict(invertible=True,inverse=trim(list(candidate)))
 return dict(invertible=False,inverse=None)
def hmm(p,t,g,o):
 norm=lambda r:[F(x,sum(r)) for x in r]
 p=norm(p);t=list(map(norm,t));g=list(map(norm,g));mass=F();post=[[F() for _ in p] for _ in o]
 for path in product(range(len(p)),repeat=len(o)):
  w=p[path[0]]*g[path[0]][o[0]]*prod(t[a][b]*g[b][v] for a,b,v in zip(path,path[1:],o[1:]));mass+=w
  for k,i in enumerate(path):post[k][i]+=w
 return dict(defined=bool(mass),evidence_probability=rat(mass),steps=[dict(step=k,posterior=[rat(v/mass) for v in row] if mass else None) for k,row in enumerate(post)])
def lump(t,g):
 keys=sorted(set(g));mass=[[F(sum(x for x,label in zip(r,g) if label==k),sum(r)) for k in keys] for r in t]
 for i,j in combinations(range(len(g)),2):
  if g[i]==g[j]:
   for k,(a,b) in enumerate(zip(mass[i],mass[j])):
    if a!=b:return dict(lumpable=False,groups=keys,transition=None,witness=dict(left_state=i,right_state=j,target_group=keys[k],left_probability=rat(a),right_probability=rat(b)))
 return dict(lumpable=True,groups=keys,transition=[[rat(v) for v in mass[g.index(k)]] for k in keys],witness=None)
def poisson(a,b,x,y):
 n=a+b;p=F(x,x+y);w=[comb(n,k)*p**k*(1-p)**(n-k) for k in range(n+1)]
 return dict(total_count=n,observed_probability=rat(w[a]),lower_tail=rat(sum(w[:a+1])),upper_tail=rat(sum(w[a:])),two_sided_probability_ordering=rat(sum(v for v in w if v<=w[a])))
def trend(rows):
 n=sum(r["total"] for r in rows);s=sum(r["successes"] for r in rows);sx=sum(r["score"]*r["total"] for r in rows);mean=F(sx,n);observed=sum(r["score"]*r["successes"] for r in rows)
 if n<=18:
  scores=[r["score"] for r in rows for _ in range(r["total"])];dist=[sum(v) for v in combinations(scores,s)];variance=sum((F(v)-s*mean)**2 for v in dist)/len(dist)
 else:variance=F(s*(n-s),n*(n-1))*sum(r["total"]*(r["score"]-mean)**2 for r in rows)
 score=observed-s*mean
 return dict(score=rat(score),variance=rat(variance),statistic_squared=rat(score*score/variance) if variance else None)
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
  p0=rng.choice([2,3,5]);n=rng.randrange(1,5);a=rng.choices([lo,hi,-1,0,1],k=n)+[1];assert run(0,dict(coefficients=a,prime=p0))==irreducible(a,p0)
  b=rng.choices([lo,hi,-1,0,1],k=n)+[1];a=rng.choices([lo,hi,-1,0,1],k=rng.randrange(1,5));assert run(1,dict(coefficients=a,modulus=b,prime=p0))==inverse(a,b,p0)
  n,k=rng.randrange(1,4),rng.randrange(1,5);p0=rng.choices([0,1,2,hi],k=n);p0[0]=1;t=[rng.choices([0,1,2,hi],k=n) for _ in range(n)];t=[r if sum(r) else [1]*n for r in t];g=[rng.choices([0,1,2,hi],k=k) for _ in range(n)];g=[r if sum(r) else [1]*k for r in g];o=rng.choices(range(k),k=rng.randrange(1,6));assert run(2,dict(initial_weights=p0,transition_weights=t,emission_weights=g,observations=o))==hmm(p0,t,g,o)
  groups=rng.choices([lo,hi,0],k=n);assert run(3,dict(transition_weights=t,groups=groups))==lump(t,groups)
  a,b=rng.randrange(0,10),rng.randrange(0,10);x,y=rng.choice([1,2,hi]),rng.choice([1,2,hi]);assert run(4,dict(left_count=a,right_count=b,left_exposure=x,right_exposure=y))==poisson(a,b,x,y)
  rows=[dict(score=s,successes=rng.randrange(0,3),total=2) for s in sorted(rng.sample([lo,hi,-3,0,2,5],rng.randrange(2,6)))];assert run(5,dict(rows=rows))==trend(rows)
 a=[1]+[0]*11+[1];assert run(0,dict(coefficients=a,prime=2))==irreducible(a,2)
 b=[1]+[0]*11+[1];a=[0,1];out=run(1,dict(coefficients=a,modulus=b,prime=257));assert out["invertible"] and rem(poly_mul(a,out["inverse"]),b,257)==[1]
 p0=[1]*6;t=[[int(i==j) for j in range(6)] for i in range(6)];g=[[1]*8 for _ in range(6)];o=[0]*16;assert run(2,dict(initial_weights=p0,transition_weights=t,emission_weights=g,observations=o))==dict(defined=True,evidence_probability=rat(F(1,8**16)),steps=[dict(step=i,posterior=[rat(F(1,6))]*6) for i in range(16)])
 t=[[hi]*16 for _ in range(16)];groups=[i%4 for i in range(16)];assert run(3,dict(transition_weights=t,groups=groups))==lump(t,groups)
 assert run(4,dict(left_count=64,right_count=64,left_exposure=hi,right_exposure=hi-1))==poisson(64,64,hi,hi-1)
 rows=[dict(score=i,successes=hi//2,total=hi) for i in range(128)];assert run(5,dict(rows=rows))==trend(rows)
 for i,inp in [(0,dict(coefficients=[1,1],prime=4)),(0,dict(coefficients=[1],prime=2)),(0,dict(coefficients=[1]*14,prime=2)),(1,dict(coefficients=[1],modulus=[1],prime=2)),(1,dict(coefficients=[1],modulus=[1,1],prime=259)),(2,dict(initial_weights=[1],transition_weights=[[0]],emission_weights=[[1]],observations=[0])),(2,dict(initial_weights=[1],transition_weights=[[1]],emission_weights=[[1]],observations=[1])),(3,dict(transition_weights=[[1]],groups=[1,2])),(3,dict(transition_weights=[[0]],groups=[1])),(4,dict(left_count=129,right_count=0,left_exposure=1,right_exposure=1)),(4,dict(left_count=0,right_count=0,left_exposure=0,right_exposure=1)),(5,dict(rows=[dict(score=0,successes=0,total=1)])),(5,dict(rows=[dict(score=0,successes=2,total=1),dict(score=1,successes=0,total=1)])),(5,dict(rows=[dict(score=0,successes=0,total=1)]*2))]:run(i,inp,True)
 print(f"{count} exact, {refusals} whole refusals, both DSL forms")
