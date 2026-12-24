"""Exact inverse identities, moment orthogonality, enumeration and cover checks."""
from fractions import Fraction as F
from itertools import combinations_with_replacement,combinations,product
from math import comb,prod
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1598);lo,hi=-(1<<63),(1<<63)-1
names=["math.matrix_moore_penrose_pseudoinverse_int","math.monic_orthogonal_polynomial_coefficients_int","math.multicombination_rank_int","math.multicombination_unrank_int","metrics.variance_inflation_factors_int","optimization.minimum_cost_exact_cover_int"]
ports=[dict(matrix="array"),dict(moments="array",degree="int64"),dict(alphabet_size="int64",selection="array"),dict(alphabet_size="int64",size="int64",rank="string"),dict(matrix="array"),dict(universe_size="int64",options="records")]
def rat(x):return dict(numerator=str(F(x).numerator),denominator=str(F(x).denominator))
def read(x):return F(int(x["numerator"]),int(x["denominator"]))
def trans(a):return list(map(list,zip(*a)))
def mul(a,b):return [[sum(x*y for x,y in zip(r,c)) for c in zip(*b)] for r in a]
def pseudo_check(a,out):
 b=[list(map(read,r)) for r in out["pseudoinverse"]];assert len(b)==len(a[0]) and len(b[0])==len(a)
 ab=mul(a,b);ba=mul(b,a);assert mul(ab,a)==a and mul(ba,b)==b and trans(ab)==ab and trans(ba)==ba
 assert out["rank"]==sum(ab[i][i] for i in range(len(ab)))
def orth_check(m,d,out):
 assert len(out)==d+1;c=[]
 def inner(a,b):return sum(x*y*m[i+j] for i,x in enumerate(a) for j,y in enumerate(b))
 for k,row in enumerate(out):
  p=list(map(read,row["coefficients"]));assert row["degree"]==k and len(p)==k+1 and p[-1]==1;assert all(not inner(p,q) for q in c);assert inner(p,p)==read(row["squared_norm"])>0;c.append(p)
def multi_rank(n,a):
 # Transform to strictly increasing selection, use closed hockey-stick sums.
 k=len(a);s=[x+i for i,x in enumerate(a)];N=n+k-1;rank=0;prev=-1
 for i,x in enumerate(s):rank+=comb(N-prev-1,k-i)-comb(N-x,k-i);prev=x
 return dict(rank=str(rank),selection_count=str(comb(N,k)))
def vif(a):
 # Independent orthogonal projection onto span of centered other columns.
 cols=[[F(x)-F(sum(c),len(c)) for x in c] for c in zip(*a)]
 dot=lambda a,b:sum(x*y for x,y in zip(a,b))
 out=[]
 for j,x in enumerate(cols):
  if not dot(x,x):out.append(dict(column=j,status="constant",r_squared=None,vif=None));continue
  basis=[]
  for i,c in enumerate(cols):
   if i==j:continue
   q=c[:]
   for v in basis:q=[a-dot(q,v)/dot(v,v)*b for a,b in zip(q,v)]
   if dot(q,q):basis.append(q)
  r2=sum(dot(x,v)**2/dot(v,v) for v in basis)/dot(x,x)
  out.append(dict(column=j,status="defined" if r2<1 else "perfect_collinearity",r_squared=rat(r2),vif=rat(1/(1-r2)) if r2<1 else None))
 return out
def cover(n,options):
 best=None
 for k in range(len(options)+1):
  for selected in combinations(range(len(options)),k):
   items=[x for i in selected for x in options[i]["items"]]
   if sorted(items)==list(range(n)):
    candidate=(sum(options[i]["cost"] for i in selected),selected)
    if best is None or candidate<best:best=candidate
 return dict(possible=best is not None,cost=str(best[0]) if best else None,chosen=list(best[1]) if best else [])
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
  n,k=rng.randrange(1,5),rng.randrange(1,5);a=[rng.choices([lo,hi,-1,0,1],k=k) for _ in range(n)];pseudo_check(a,run(0,dict(matrix=a)))
  d=rng.randrange(0,5);xs=rng.sample(range(-5,6),d+1);weights=rng.choices(range(1,6),k=d+1);m=[sum(w*x**j for w,x in zip(weights,xs)) for j in range(2*d+1)];orth_check(m,d,run(1,dict(moments=m,degree=d)))
  n,k=rng.randrange(1,7),rng.randrange(1,7);seq=list(combinations_with_replacement(range(n),k));i=rng.randrange(len(seq));a=list(seq[i]);assert run(2,dict(alphabet_size=n,selection=a))==dict(rank=str(i),selection_count=str(len(seq)));assert run(3,dict(alphabet_size=n,size=k,rank=str(i)))==a
  n,k=rng.randrange(2,8),rng.randrange(1,5);a=[rng.choices([lo,hi,-1,0,1],k=k) for _ in range(n)];assert run(4,dict(matrix=a))==vif(a)
  n=rng.randrange(1,7);options=[dict(items=sorted(rng.sample(range(n),rng.randrange(1,n+1))),cost=rng.choice([0,1,2,hi])) for _ in range(rng.randrange(1,10))];assert run(5,dict(universe_size=n,options=options))==cover(n,options)
 a=[[hi]*8 for _ in range(8)];pseudo_check(a,run(0,dict(matrix=a)))
 d=6;m=[sum(x**j for x in range(-3,4)) for j in range(13)];orth_check(m,d,run(1,dict(moments=m,degree=d)))
 a=[127]*64;receipt=multi_rank(128,a);assert run(2,dict(alphabet_size=128,selection=a))==receipt;assert run(3,dict(alphabet_size=128,size=64,rank=receipt["rank"]))==a
 a=[[i,j,i+j,1,0,i-j,2*i,2*j] for i,j in product(range(8),repeat=2)];assert run(4,dict(matrix=a))==vif(a)
 options=[dict(items=[i],cost=hi) for i in range(12)]+[dict(items=list(range(12)),cost=hi)]*20;assert run(5,dict(universe_size=12,options=options))==dict(possible=True,cost=str(hi),chosen=[12])
 for i,inp in [(0,dict(matrix=[[1],[2,3]])),(0,dict(matrix=[[1]*9])),(1,dict(moments=[1,0,0],degree=1)),(1,dict(moments=[1],degree=1)),(2,dict(alphabet_size=3,selection=[2,1])),(2,dict(alphabet_size=3,selection=[3])),(3,dict(alphabet_size=3,size=2,rank="6")),(3,dict(alphabet_size=3,size=2,rank="01")),(4,dict(matrix=[[1,2]])),(4,dict(matrix=[[1]*9]*2)),(5,dict(universe_size=2,options=[dict(items=[0,0],cost=1)])),(5,dict(universe_size=2,options=[dict(items=[2],cost=1)])),(5,dict(universe_size=2,options=[dict(items=[1],cost=-1)])),(5,dict(universe_size=13,options=[dict(items=[1],cost=1)]))]:run(i,inp,True)
 print(f"{count} exact, {refusals} whole refusals, both DSL forms")
