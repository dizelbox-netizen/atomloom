"""Exact independent discrete/rational transforms in both DSLs."""
from fractions import Fraction as F
from itertools import combinations,permutations,product
from math import comb,gcd
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1328);lo,hi=-(1<<63),(1<<63)-1
def rat(x):return {"numerator":str(x.numerator),"denominator":str(x.denominator)}
def read(x):return F(int(x["numerator"]),int(x["denominator"]))
def dot(a,b):return sum(x*y for x,y in zip(a,b))
def det(a):
 n=len(a)
 return sum((-1)**sum(p[i]>p[j] for i in range(n) for j in range(i+1,n))*__import__("math").prod(a[i][p[i]] for i in range(n)) for p in permutations(range(n)))
def smith(a):
 m,n=len(a),len(a[0]);out=[];prev=1
 for k in range(1,min(m,n)+1):
  d=0
  for rs in combinations(range(m),k):
   for cs in combinations(range(n),k):d=gcd(d,det([[a[i][j] for j in cs] for i in rs]))
  if not d:break
  out.append(str(d//prev));prev=d
 return dict(rank=len(out),invariant_factors=out)
def modular_rank(a,cols,p):
 span={tuple(sum(row[j]*v for j,v in zip(cols,x))%p for row in a) for x in product(range(p),repeat=len(cols))}
 n=len(span);r=0
 while n>1:assert n%p==0;n//=p;r+=1
 return r
ports={
 "math.subset_zeta_transform_int":{"values":"array","inverse":"bool"},
 "math.divisor_zeta_transform_int":{"values":"array","inverse":"bool"},
 "math.polynomial_chebyshev_coefficients_int":{"coefficients":"array"},
 "math.matrix_smith_invariants_int":{"matrix":"array"},
 "math.modular_linear_system_prime_int":{"matrix":"array","rhs":"array","prime":"int64"},
 "math.finite_difference_table_int":{"samples":"array"},
}
with tempfile.TemporaryDirectory(prefix="exact-discrete-") as tmp:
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
  n=1<<rng.randrange(0,6);a=[rng.choice([lo,hi,-1,0,2]) for j in range(n)]
  expected=[str(sum(a[j] for j in range(n) if j&i==j)) for i in range(n)]
  assert run("math.subset_zeta_transform_int",dict(values=a,inverse=False))==expected
  assert run("math.subset_zeta_transform_int",dict(values=expected,inverse=True))==list(map(str,a))
  n=rng.randrange(1,35);a=[rng.choice([lo,hi,-1,0,2]) for j in range(n)]
  expected=[str(sum(a[j-1] for j in range(1,i+1) if i%j==0)) for i in range(1,n+1)]
  assert run("math.divisor_zeta_transform_int",dict(values=a,inverse=False))==expected
  assert run("math.divisor_zeta_transform_int",dict(values=expected,inverse=True))==list(map(str,a))
  n=rng.randrange(1,9);a=[rng.choice([lo,hi,-1,0,2]) for j in range(n)]
  c=list(map(read,run("math.polynomial_chebyshev_coefficients_int",dict(coefficients=a))))
  assert len(c)==n
  for j in range(n):
   x=F(2*j,max(1,n-1))-1;T=[F(1),x]
   for k in range(2,n):T.append(2*x*T[-1]-T[-2])
   assert dot(c,T)==sum(v*x**k for k,v in enumerate(a))
  m,n=rng.randrange(1,5),rng.randrange(1,5);a=[[rng.choice([lo,hi,-2,0,2]) for j in range(n)] for i in range(m)]
  assert run("math.matrix_smith_invariants_int",dict(matrix=a))==smith(a)
  m,n=rng.randrange(1,5),rng.randrange(1,5);prime=rng.choice([2,3,5]);a=[[rng.choice([lo,hi,-1,0,2]) for j in range(n)] for i in range(m)];b=[rng.choice([lo,hi,-1,0,2]) for i in range(m)]
  sols=[x for x in product(range(prime),repeat=n) if all((dot(row,x)-y)%prime==0 for row,y in zip(a,b))]
  piv=[]
  for j in range(n):
   if modular_rank(a,piv+[j],prime)>len(piv):piv.append(j)
  free=[j for j in range(n) if j not in piv];status="inconsistent" if not sols else "unique" if len(sols)==1 else "underdetermined"
  particular=None if not sols else list(next(x for x in sols if all(x[j]==0 for j in free)))
  assert run("math.modular_linear_system_prime_int",dict(matrix=a,rhs=b,prime=prime))==dict(status=status,rank=len(piv),free_columns=free,particular=particular,solution_count=str(len(sols)))
  n=rng.randrange(1,12);a=[rng.choice([lo,hi,-1,0,2]) for j in range(n)]
  levels=[[str(sum((-1)**(k-j)*comb(k,j)*a[i+j] for j in range(k+1))) for i in range(n-k)] for k in range(n)]
  def lagrange(x):return sum(F(a[i])*__import__("math").prod(F(x-j,i-j) for j in range(n) if i!=j) for i in range(n))
  assert run("math.finite_difference_table_int",dict(samples=a))==dict(levels=levels,previous=str(int(lagrange(-1))),next=str(int(lagrange(n))))
 # Actual caps and reversible widened strings.
 a=[hi]*4096;expected=[str(hi*2**i.bit_count()) for i in range(4096)]
 assert run("math.subset_zeta_transform_int",dict(values=a,inverse=False))==expected
 assert run("math.subset_zeta_transform_int",dict(values=expected,inverse=True))==list(map(str,a))
 expected=[str(hi*sum(i%j==0 for j in range(1,i+1))) for i in range(1,4097)]
 assert run("math.divisor_zeta_transform_int",dict(values=a,inverse=False))==expected
 assert run("math.divisor_zeta_transform_int",dict(values=expected,inverse=True))==list(map(str,a))
 assert run("math.polynomial_chebyshev_coefficients_int",dict(coefficients=[hi]+[0]*64))==[rat(F(hi))]+[rat(F(0))]*64
 assert run("math.matrix_smith_invariants_int",dict(matrix=[[hi if i==j else 0 for j in range(4)] for i in range(4)]))==dict(rank=4,invariant_factors=[str(hi)]*4)
 prime=2147483647;a=[[lo if i==j else 0 for j in range(16)] for i in range(16)];b=[hi]*16
 x=(hi*pow(lo,-1,prime))%prime
 assert run("math.modular_linear_system_prime_int",dict(matrix=a,rhs=b,prime=prime))==dict(status="unique",rank=16,free_columns=[],particular=[x]*16,solution_count="1")
 r=run("math.finite_difference_table_int",dict(samples=[hi]*64));assert r==dict(levels=[[str(hi)]*64]+[["0"]*(64-k) for k in range(1,64)],previous=str(hi),next=str(hi))
 for name,inp in [
  ("math.subset_zeta_transform_int",dict(values=[1,2,3],inverse=False)),
  ("math.subset_zeta_transform_int",dict(values=["01","2"],inverse=False)),
  ("math.subset_zeta_transform_int",dict(values=["9"*128,"1"],inverse=False)),
  ("math.divisor_zeta_transform_int",dict(values=["-0"],inverse=False)),
  ("math.divisor_zeta_transform_int",dict(values=[1]*4097,inverse=False)),
  ("math.polynomial_chebyshev_coefficients_int",dict(coefficients=[1]*66)),
  ("math.matrix_smith_invariants_int",dict(matrix=[[1]*5]*5)),
  ("math.modular_linear_system_prime_int",dict(matrix=[[1]],rhs=[1],prime=4)),
  ("math.modular_linear_system_prime_int",dict(matrix=[[1]],rhs=[1],prime=2147483648)),
  ("math.finite_difference_table_int",dict(samples=[1]*65)),
 ]:run(name,inp,reject=True)
 print(f"PASS {count} independent exact discrete transform cases/{refusals} refusals both DSL")
