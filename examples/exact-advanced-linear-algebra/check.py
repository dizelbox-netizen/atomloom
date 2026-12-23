"""Independent exact advanced-matrix oracles in both DSLs; synthetic inputs."""
from fractions import Fraction as F
from itertools import permutations,combinations
from math import prod,factorial
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1268);lo,hi=-(1<<63),(1<<63)-1
def rat(x):return {"numerator":str(x.numerator),"denominator":str(x.denominator)}
def read(x):return F(int(x["numerator"]),int(x["denominator"]))
def dot(a,b):return sum(x*y for x,y in zip(a,b))
def det(a):
 n=len(a)
 return sum((-1)**sum(p[i]>p[j] for i in range(n) for j in range(i+1,n))*prod(a[i][p[i]] for i in range(n)) for p in permutations(range(n)))
def cramer(a,b):
 n=len(a);d=det(a)
 if not d:return None
 return tuple(F(det([[b[i] if j==k else a[i][j] for j in range(n)] for i in range(n)]),d) for k in range(n))
def rank(a):
 for k in range(min(len(a),len(a[0])),0,-1):
  if any(det([[a[i][j] for j in cs] for i in rs]) for rs in combinations(range(len(a)),k) for cs in combinations(range(len(a[0])),k)):return k
 return 0
def mean(x):return F(sum(x),len(x))
ports={
 "math.matrix_permanent_int":{"matrix":"array"},
 "math.matrix_symmetric_inertia_int":{"matrix":"array"},
 "math.matrix_column_orthogonal_basis_int":{"matrix":"array"},
 "metrics.mahalanobis_squared_int":{"samples":"array","query":"array"},
 "math.matrix_ridge_regression_int":{"matrix":"array","rhs":"array","lambda_numerator":"int64","lambda_denominator":"int64"},
 "math.matrix_sylvester_solve_int":{"left":"array","right":"array","rhs":"array"},
}
with tempfile.TemporaryDirectory(prefix="exact-advanced-linear-") as tmp:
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
  n=rng.randrange(1,7);a=[[rng.choice([lo,hi,-1,0,2]) for j in range(n)] for i in range(n)]
  expected=sum(prod(a[i][j] for i,j in enumerate(p0)) for p0 in permutations(range(n)))
  assert run("math.matrix_permanent_int",dict(matrix=a))==str(expected)
  n=rng.randrange(1,7);d=[rng.choice([-2,-1,0,1,2]) for i in range(n)]
  # Construct exact invertible triangular congruence; Sylvester's law
  # gives independently known inertia, even for singular matrices.
  t=[[int(i==j) if i>=j else rng.randrange(-3,4) for j in range(n)] for i in range(n)]
  a=[[sum(t[k][i]*d[k]*t[k][j] for k in range(n)) for j in range(n)] for i in range(n)]
  assert run("math.matrix_symmetric_inertia_int",dict(matrix=a))==dict(positive=sum(v>0 for v in d),negative=sum(v<0 for v in d),zero=sum(v==0 for v in d))
  m,n=rng.randrange(1,5),rng.randrange(1,5);a=[[rng.choice([lo,hi,-1,0,2]) for j in range(n)] for i in range(m)]
  r=run("math.matrix_column_orthogonal_basis_int",dict(matrix=a));basis=[list(map(read,v)) for v in r["basis"]];norms=list(map(read,r["squared_norms"]))
  cols=list(zip(*a));source=[]
  for j,c in enumerate(cols):
   if rank([[vals[k] for k in source+[j]] for vals in a])>len(source):source.append(j)
  assert r["rank"]==rank(a)==len(basis)==len(source) and r["source_columns"]==source
  for i,v in enumerate(basis):
   assert dot(v,v)==norms[i]>0 and all(dot(v,b)==0 for b in basis[:i])
   c=cols[source[i]]
   assert [sum(dot(c,b)/norms[j]*b[k] for j,b in enumerate(basis[:i]))+v[k] for k in range(m)]==list(c)
  for c in cols:assert [sum(dot(c,b)/norms[j]*b[k] for j,b in enumerate(basis)) for k in range(m)]==list(c)
  m,n=rng.randrange(2,7),rng.randrange(1,4);a=[[rng.choice([lo,hi,-1,0,2]) for j in range(n)] for i in range(m)];query=[rng.choice([lo,hi,-1,0,2]) for j in range(n)]
  means=list(map(mean,zip(*a)));cov=[[sum((row[i]-means[i])*(row[j]-means[j]) for row in a)/m for j in range(n)] for i in range(n)];delta=[x-y for x,y in zip(query,means)];z=cramer(cov,delta)
  assert run("metrics.mahalanobis_squared_int",dict(samples=a,query=query))==(dict(defined=False,distance_squared=None) if z is None else dict(defined=True,distance_squared=rat(dot(delta,z))))
  m,n=rng.randrange(1,6),rng.randrange(1,4);a=[[rng.choice([lo,hi,-1,0,2]) for j in range(n)] for i in range(m)];rhs=[rng.choice([lo,hi,-1,0,2]) for j in range(m)];lam=F(rng.randrange(1,6),rng.randrange(1,6))
  aa=[[sum(row[i]*row[j] for row in a)+(lam if i==j else 0) for j in range(n)] for i in range(n)];ay=[sum(row[i]*y for row,y in zip(a,rhs)) for i in range(n)]
  c=cramer(aa,ay);sse=sum((dot(row,c)-y)**2 for row,y in zip(a,rhs));norm=dot(c,c)
  assert run("math.matrix_ridge_regression_int",dict(matrix=a,rhs=rhs,lambda_numerator=lam.numerator,lambda_denominator=lam.denominator))==dict(coefficients=list(map(rat,c)),squared_error=rat(sse),squared_norm=rat(norm),objective=rat(sse+lam*norm))
  n,m=rng.randrange(1,4),rng.randrange(1,4);ad=[rng.randrange(-3,4) for i in range(n)];bd=[rng.randrange(-3,4) for j in range(m)]
  a=[[ad[i] if i==j else 0 for j in range(n)] for i in range(n)];b=[[bd[i] if i==j else 0 for j in range(m)] for i in range(m)];c=[[rng.randrange(-3,4) for j in range(m)] for i in range(n)]
  free=[i*m+j for i in range(n) for j in range(m) if ad[i]+bd[j]==0]
  if any(c[i//m][i%m] for i in free):status="inconsistent";solution=None
  else:
   status="underdetermined" if free else "unique";solution=[[rat(F(c[i][j],ad[i]+bd[j])) if ad[i]+bd[j] else rat(F(0)) for j in range(m)] for i in range(n)]
  assert run("math.matrix_sylvester_solve_int",dict(left=a,right=b,rhs=c))==dict(status=status,rank=n*m-len(free),free_columns=free,solution=solution)
 # Actual cap and analytic edge cases.
 n=14;assert run("math.matrix_permanent_int",dict(matrix=[[hi]*n for i in range(n)]))==str(factorial(n)*hi**n)
 n=12;a=[[0]*n for i in range(n)]
 for i in range(0,n,2):a[i][i+1]=a[i+1][i]=hi
 assert run("math.matrix_symmetric_inertia_int",dict(matrix=a))==dict(positive=6,negative=6,zero=0)
 n=16;a=[[int(i==j) for j in range(n)] for i in range(n)]
 assert run("math.matrix_column_orthogonal_basis_int",dict(matrix=a))==dict(rank=n,source_columns=list(range(n)),basis=[[rat(F(i==j)) for j in range(n)] for i in range(n)],squared_norms=[rat(F(1))]*n)
 a=[[int(i%8==j) for j in range(8)] for i in range(64)]
 assert run("metrics.mahalanobis_squared_int",dict(samples=a,query=[0]*8))==dict(defined=False,distance_squared=None)
 assert run("math.matrix_ridge_regression_int",dict(matrix=a,rhs=[0]*64,lambda_numerator=1,lambda_denominator=1))==dict(coefficients=[rat(F(0))]*8,squared_error=rat(F(0)),squared_norm=rat(F(0)),objective=rat(F(0)))
 n=4;a=[[int(i==j) for j in range(n)] for i in range(n)];b=[[0]*n for i in range(n)]
 assert run("math.matrix_sylvester_solve_int",dict(left=a,right=b,rhs=[[hi]*n for i in range(n)]))==dict(status="unique",rank=16,free_columns=[],solution=[[rat(F(hi))]*n for i in range(n)])
 for name,inp in [
  ("math.matrix_permanent_int",dict(matrix=[[1,2]])),
  ("math.matrix_permanent_int",dict(matrix=[[1]*15]*15)),
  ("math.matrix_symmetric_inertia_int",dict(matrix=[[1,2],[3,4]])),
  ("math.matrix_column_orthogonal_basis_int",dict(matrix=[[1],[1,2]])),
  ("metrics.mahalanobis_squared_int",dict(samples=[[0]],query=[1])),
  ("metrics.mahalanobis_squared_int",dict(samples=[[0],[1]],query=[1,2])),
  ("math.matrix_ridge_regression_int",dict(matrix=[[1]],rhs=[2],lambda_numerator=0,lambda_denominator=1)),
  ("math.matrix_ridge_regression_int",dict(matrix=[[1]],rhs=[2],lambda_numerator=1,lambda_denominator=0)),
  ("math.matrix_sylvester_solve_int",dict(left=[[1]],right=[[1]],rhs=[[1,2]])),
  ("math.matrix_sylvester_solve_int",dict(left=[[1]*5]*5,right=[[1]],rhs=[[1]])),
 ]:run(name,inp,reject=True)
 print(f"PASS {count} independent exact advanced linear algebra cases/{refusals} refusals both DSL")
