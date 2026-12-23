"""Independent exact polynomial/linear-algebra oracles in both DSLs."""
from fractions import Fraction as F
from itertools import permutations,combinations
from math import prod,comb
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1208);lo,hi=-(1<<63),(1<<63)-1
def rat(x):return {"numerator":str(x.numerator),"denominator":str(x.denominator)}
def read(x):return F(int(x["numerator"]),int(x["denominator"]))
def dot(a,b):return sum(x*y for x,y in zip(a,b))
def det(a):
 n=len(a)
 return sum((-1)**sum(p[i]>p[j] for i in range(n) for j in range(i+1,n))*prod(a[i][p[i]] for i in range(n)) for p in permutations(range(n)))
def multiply(a,b):
 out=[0]*(len(a)+len(b)-1)
 for i,x in enumerate(a):
  for j,y in enumerate(b):out[i+j]+=x*y
 return out
def rank_columns(a,chosen):
 for k in range(min(len(a),len(chosen)),0,-1):
  for rs in combinations(range(len(a)),k):
   for cs in combinations(chosen,k):
    if det([[a[i][j] for j in cs] for i in rs]):return k
 return 0
ports={
 "math.polynomial_real_root_count_int":{"coefficients":"array","lower":"int64","upper":"int64"},
 "math.polynomial_integral_rational_int":{"coefficients":"array","start":"object","end":"object"},
 "math.matrix_characteristic_polynomial_int":{"matrix":"array"},
 "math.matrix_nullspace_basis_int":{"matrix":"array"},
 "math.matrix_ldlt_positive_definite_int":{"matrix":"array"},
 "math.matrix_least_squares_full_rank_int":{"matrix":"array","rhs":"array"},
}
def endp(x):return dict(numerator=x.numerator,denominator=x.denominator)
with tempfile.TemporaryDirectory(prefix="exact-algebra-analysis-") as tmp:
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
  roots=[rng.randrange(-4,5) for j in range(rng.randrange(0,7))]
  coeff=[rng.choice([-2,1,3])]
  for root in roots:coeff=multiply(coeff,[-root,1])
  for j in range(rng.randrange(0,3)):coeff=multiply(coeff,[rng.randrange(1,4),0,1])
  bounds=[x for x in range(-7,8) if x not in roots];l,u=sorted(rng.sample(bounds,2))
  assert run("math.polynomial_real_root_count_int",dict(coefficients=coeff,lower=l,upper=u))==sum(l<x<u for x in set(roots))
  coeff=[rng.choice([lo,hi,-1,0,2]) for j in range(rng.randrange(1,8))]
  a,b=F(rng.choice([lo,hi,-2,0,3]),rng.choice([1,2,hi])),F(rng.choice([lo,hi,-2,0,3]),rng.choice([1,2,hi]))
  expected=sum(F(c,j+1)*(b**(j+1)-a**(j+1)) for j,c in enumerate(coeff))
  assert run("math.polynomial_integral_rational_int",dict(coefficients=coeff,start=endp(a),end=endp(b)))==rat(expected)
  n=rng.randrange(1,5);a=[[rng.choice([lo,hi,-1,0,2]) for j in range(n)] for i in range(n)]
  out=run("math.matrix_characteristic_polynomial_int",dict(matrix=a));c=list(map(int,out))
  assert len(c)==n+1 and c[-1]==1
  # n+1 distinct evaluation points uniquely determine degree <= n.
  for t0 in range(n+1):assert sum(v*t0**j for j,v in enumerate(c))==det([[(t0 if i==j else 0)-a[i][j] for j in range(n)] for i in range(n)])
  m,n=rng.randrange(1,5),rng.randrange(1,5);a=[[rng.choice([lo,hi,-1,0,2]) for j in range(n)] for i in range(m)]
  piv=[]
  for j in range(n):
   if rank_columns(a,piv+[j])>len(piv):piv.append(j)
  free=[j for j in range(n) if j not in piv];out=run("math.matrix_nullspace_basis_int",dict(matrix=a))
  assert out["rank"]==len(piv) and out["free_columns"]==free and len(out["basis"])==len(free)
  for i,v in enumerate(out["basis"]):
   basis=list(map(read,v));assert len(basis)==n and all(dot(row,basis)==0 for row in a)
   assert [basis[j] for j in free]==[F(j==i) for j in range(len(free))]
  n=rng.randrange(1,5)
  if rng.randrange(2):
   # Positive-definite Gram matrix with small entries plus identity.
   a0=[[rng.randrange(-5,6) for j in range(n)] for i in range(n)]
   a=[[dot(a0[i],a0[j])+int(i==j) for j in range(n)] for i in range(n)]
  else:
   a=[[0]*n for i in range(n)]
   for i in range(n):
    for j in range(i,n):a[i][j]=a[j][i]=rng.choice([lo,hi,-1,0,2])
  fail=next((k for k in range(n) if det([row[:k+1] for row in a[:k+1]])<=0),None)
  out=run("math.matrix_ldlt_positive_definite_int",dict(matrix=a))
  if fail is not None:assert out==dict(positive_definite=False,first_nonpositive_pivot=fail,lower=None,diagonal=None)
  else:
   assert out["positive_definite"] and out["first_nonpositive_pivot"] is None
   l=[list(map(read,row)) for row in out["lower"]];d=list(map(read,out["diagonal"]))
   assert all(d[i]>0 and l[i][i]==1 and all(l[i][j]==0 for j in range(i+1,n)) for i in range(n))
   assert [[sum(l[i][k]*d[k]*l[j][k] for k in range(n)) for j in range(n)] for i in range(n)]==a
  m,n=rng.randrange(1,7),rng.randrange(1,4);a=[[rng.choice([lo,hi,-1,0,2]) for j in range(n)] for i in range(m)];rhs=[rng.choice([lo,hi,-1,0,2]) for j in range(m)]
  ata=[[sum(row[i]*row[j] for row in a) for j in range(n)] for i in range(n)];aty=[sum(row[i]*v for row,v in zip(a,rhs)) for i in range(n)];d=det(ata)
  if not d:expected=dict(full_rank=False,coefficients=None,squared_error=None)
  else:
   c=[F(det([[aty[i] if j==k else ata[i][j] for j in range(n)] for i in range(n)]),d) for k in range(n)]
   expected=dict(full_rank=True,coefficients=list(map(rat,c)),squared_error=rat(sum((dot(row,c)-y)**2 for row,y in zip(a,rhs))))
  assert run("math.matrix_least_squares_full_rank_int",dict(matrix=a,rhs=rhs))==expected
 # Actual limits and analytic cases.
 coeff=[(-1)**(16-j)*comb(16,j) for j in range(17)]
 assert run("math.polynomial_real_root_count_int",dict(coefficients=coeff,lower=-2,upper=2))==1
 assert run("math.polynomial_integral_rational_int",dict(coefficients=[0]*64+[65],start=dict(numerator=0,denominator=1),end=dict(numerator=1,denominator=1)))==rat(F(1))
 n=8;a=[[hi if i==j else 0 for j in range(n)] for i in range(n)]
 assert run("math.matrix_characteristic_polynomial_int",dict(matrix=a))==[str(comb(n,j)*(-hi)**(n-j)) for j in range(n+1)]
 n=16;a=[[0]*n for i in range(n)]
 assert run("math.matrix_nullspace_basis_int",dict(matrix=a))==dict(rank=0,free_columns=list(range(n)),basis=[[rat(F(i==j)) for j in range(n)] for i in range(n)])
 n=12;a=[[hi if i==j else 0 for j in range(n)] for i in range(n)]
 assert run("math.matrix_ldlt_positive_definite_int",dict(matrix=a))==dict(positive_definite=True,first_nonpositive_pivot=None,lower=[[rat(F(i==j)) for j in range(n)] for i in range(n)],diagonal=[rat(F(hi))]*n)
 a=[[int(i%8==j) for j in range(8)] for i in range(64)];rhs=[i%8 for i in range(64)]
 assert run("math.matrix_least_squares_full_rank_int",dict(matrix=a,rhs=rhs))==dict(full_rank=True,coefficients=[rat(F(i)) for i in range(8)],squared_error=rat(F(0)))
 for name,inp in [
  ("math.polynomial_real_root_count_int",dict(coefficients=[0],lower=-1,upper=1)),
  ("math.polynomial_real_root_count_int",dict(coefficients=[-1,1],lower=1,upper=2)),
  ("math.polynomial_real_root_count_int",dict(coefficients=[1]*18,lower=-1,upper=1)),
  ("math.polynomial_integral_rational_int",dict(coefficients=[1],start=dict(numerator=0,denominator=0),end=dict(numerator=1,denominator=1))),
  ("math.polynomial_integral_rational_int",dict(coefficients=[1]*66,start=dict(numerator=0,denominator=1),end=dict(numerator=1,denominator=1))),
  ("math.matrix_characteristic_polynomial_int",dict(matrix=[[1,2]])),
  ("math.matrix_characteristic_polynomial_int",dict(matrix=[[1]*9]*9)),
  ("math.matrix_nullspace_basis_int",dict(matrix=[[1],[1,2]])),
  ("math.matrix_ldlt_positive_definite_int",dict(matrix=[[1,2],[3,4]])),
  ("math.matrix_least_squares_full_rank_int",dict(matrix=[[1],[2]],rhs=[1])),
 ]:run(name,inp,reject=True)
 print(f"PASS {count} independent exact algebra and analysis cases/{refusals} refusals both DSL")
