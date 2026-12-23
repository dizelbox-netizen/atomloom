"""Independent exact approximation and bounded optimization checks in both DSL."""
from fractions import Fraction as F
from itertools import combinations,permutations
from math import comb,prod
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1238);lo,hi=-(1<<63),(1<<63)-1
def rat(x):return {"numerator":str(x.numerator),"denominator":str(x.denominator)}
def endpoint(x):return {"numerator":x.numerator,"denominator":x.denominator}
def read(x):return F(int(x["numerator"]),int(x["denominator"]))
def sign(x):return (x>0)-(x<0)
def evaluate(a,x):return sum(v*x**i for i,v in enumerate(a))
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
def dot(a,b):return sum(x*y for x,y in zip(a,b))
def lp_oracle(c,l,u,rows,maximize):
 n=len(c);ab=[(r["coefficients"],r["bound"]) for r in rows]
 for i in range(n):
  v=[0]*n;v[i]=1;ab.append((v,u[i]));ab.append(([-x for x in v],-l[i]))
 candidates=[]
 for active in combinations(ab,n):
  a,b=zip(*active);x=cramer(a,b)
  if x is not None and all(dot(a,x)<=b for a,b in ab):candidates.append(((-1 if maximize else 1)*dot(c,x),x))
 if not candidates:return dict(feasible=False,objective=None,point=None)
 val,x=min(candidates)
 return dict(feasible=True,objective=rat((-1 if maximize else 1)*val),point=list(map(rat,x)))
ports={
 "math.pade_approximant_int":{"coefficients":"array","numerator_degree":"int64","denominator_degree":"int64"},
 "math.polynomial_bernstein_bounds_int":{"coefficients":"array"},
 "math.polynomial_root_bisection_int":{"coefficients":"array","lower":"object","upper":"object","iterations":"int64"},
 "math.romberg_integral_samples_int":{"samples":"array","start":"object","end":"object"},
 "optimization.bounded_linear_program_int":{"objective":"array","lower":"array","upper":"array","constraints":"records","maximize":"bool"},
 "math.matrix_adjugate_int":{"matrix":"array"},
}
with tempfile.TemporaryDirectory(prefix="exact-rational-approx-") as tmp:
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
  p0,q0=rng.randrange(0,4),rng.randrange(0,4);a=[rng.choice([lo,hi,-1,0,2]) for i in range(p0+q0+1)]
  m=[[a[k-j] if k>=j else 0 for j in range(1,q0+1)] for k in range(p0+1,p0+q0+1)];b=[-a[k] for k in range(p0+1,p0+q0+1)]
  den=cramer(m,b) if q0 else ()
  if den is None:
   status="inconsistent" if rank([r+[v] for r,v in zip(m,b)])>rank(m) else "underdetermined";expected=dict(status=status,numerator=None,denominator=None)
  else:
   den=(F(1),)+den;num=[sum(den[j]*a[k-j] for j in range(min(k,q0)+1)) for k in range(p0+1)];expected=dict(status="unique",numerator=list(map(rat,num)),denominator=list(map(rat,den)))
  assert run("math.pade_approximant_int",dict(coefficients=a,numerator_degree=p0,denominator_degree=q0))==expected
  a=[rng.choice([lo,hi,-1,0,2]) for j in range(rng.randrange(1,9))];n=len(a)-1
  out=run("math.polynomial_bernstein_bounds_int",dict(coefficients=a));b=list(map(read,out["coefficients"]))
  assert len(b)==n+1 and read(out["lower_bound"])==min(b) and read(out["upper_bound"])==max(b)
  for j in range(n+1):
   t0=F(j,max(1,n));v=sum(b[k]*comb(n,k)*t0**k*(1-t0)**(n-k) for k in range(n+1))
   assert v==evaluate(a,t0)
  # Polynomial with one sign-changing root (other factor strictly positive).
  root=F(rng.randrange(-5,6),rng.randrange(1,6));a=[-root.numerator,root.denominator]
  if rng.randrange(2):a=[a[0],a[1],a[0],a[1]]
  l,u=root-F(rng.randrange(0,5),3),root+F(rng.randrange(1,5),2);iterations=rng.randrange(0,9)
  expected_l,expected_u=l,u;steps=0
  if evaluate(a,l)==0:expected_u=l
  else:
   for j in range(iterations):
    mid=(expected_l+expected_u)/2;steps+=1
    if evaluate(a,mid)==0:expected_l=expected_u=mid;break
    if sign(evaluate(a,mid))==sign(evaluate(a,expected_l)):expected_l=mid
    else:expected_u=mid
  assert run("math.polynomial_root_bisection_int",dict(coefficients=a,lower=endpoint(l),upper=endpoint(u),iterations=iterations))==dict(lower=rat(expected_l),upper=rat(expected_u),lower_sign=sign(evaluate(a,expected_l)),upper_sign=sign(evaluate(a,expected_u)),exact=expected_l==expected_u,iterations_performed=steps)
  intervals=2**rng.randrange(0,5);samples=[rng.choice([lo,hi,-1,0,2]) for j in range(intervals+1)];a,b=F(rng.randrange(-5,6),3),F(rng.randrange(-5,6),2);w=b-a
  trapezoids=[];absc=[];table=[]
  for j in range(intervals.bit_length()):
   m=2**j;stride=intervals//m;v=samples[::stride];trapezoids.append(w/m*(F(v[0]+v[-1],2)+sum(v[1:-1])));absc.append(F(1,m*m));r=[]
   # Richardson table equals interpolation of last k+1 trapezoid estimates
   # at h^2=0. Direct Lagrange weights are independent of recurrence.
   for k in range(j+1):
    indices=range(j-k,j+1)
    value=sum(trapezoids[i]*prod(-absc[z]/(absc[i]-absc[z]) for z in indices if z!=i) for i in indices)
    r.append(rat(value))
   table.append(r)
  assert run("math.romberg_integral_samples_int",dict(samples=samples,start=endpoint(a),end=endpoint(b)))==dict(estimate=table[-1][-1],table=table)
  n=rng.randrange(1,4);c=[rng.choice([lo,hi,-1,0,2]) for j in range(n)];l=[rng.randrange(-4,1) for j in range(n)];u=[rng.randrange(0,5) for j in range(n)]
  rows=[dict(coefficients=[rng.randrange(-3,4) for j in range(n)],bound=rng.randrange(-4,5)) for i in range(rng.randrange(0,5))];maximize=bool(rng.randrange(2))
  assert run("optimization.bounded_linear_program_int",dict(objective=c,lower=l,upper=u,constraints=rows,maximize=maximize))==lp_oracle(c,l,u,rows,maximize)
  n=rng.randrange(1,5);a=[[rng.choice([lo,hi,-1,0,2]) for j in range(n)] for i in range(n)]
  expected=[[str((-1)**(i+j)*det([[x for k,x in enumerate(row) if k!=i] for u,row in enumerate(a) if u!=j])) for j in range(n)] for i in range(n)]
  assert run("math.matrix_adjugate_int",dict(matrix=a))==expected
 # Deterministic cap cases.
 series=[int(i%8==0) for i in range(17)]
 assert run("math.pade_approximant_int",dict(coefficients=series,numerator_degree=8,denominator_degree=8))==dict(status="unique",numerator=[rat(F(int(i==0))) for i in range(9)],denominator=[rat(F(1 if i==0 else -1 if i==8 else 0)) for i in range(9)])
 a=[0]*65;a[0]=hi
 assert run("math.polynomial_bernstein_bounds_int",dict(coefficients=a))==dict(coefficients=[rat(F(hi))]*65,lower_bound=rat(F(hi)),upper_bound=rat(F(hi)))
 out=run("math.polynomial_root_bisection_int",dict(coefficients=[-2,0,1],lower=endpoint(F(1)),upper=endpoint(F(2)),iterations=64))
 l,u=read(out["lower"]),read(out["upper"]);assert u-l==F(1,2**64) and l*l<2<u*u and out["iterations_performed"]==64
 out=run("math.romberg_integral_samples_int",dict(samples=[hi]*257,start=endpoint(F(0)),end=endpoint(F(1))))
 assert out["estimate"]==rat(F(hi)) and len(out["table"])==9 and all(v==rat(F(hi)) for row in out["table"] for v in row)
 a=[[hi if i==j else 0 for j in range(8)] for i in range(8)]
 assert run("math.matrix_adjugate_int",dict(matrix=a))==[[str(hi**7 if i==j else 0) for j in range(8)] for i in range(8)]
 assert run("optimization.bounded_linear_program_int",dict(objective=[1,1,1,1],lower=[0]*4,upper=[hi]*4,constraints=[dict(coefficients=[0]*4,bound=1)]*12,maximize=True))==dict(feasible=True,objective=rat(F(4*hi)),point=[rat(F(hi))]*4)
 for name,inp in [
  ("math.pade_approximant_int",dict(coefficients=[1,2],numerator_degree=1,denominator_degree=1)),
  ("math.pade_approximant_int",dict(coefficients=[1],numerator_degree=9,denominator_degree=0)),
  ("math.polynomial_bernstein_bounds_int",dict(coefficients=[1]*66)),
  ("math.polynomial_root_bisection_int",dict(coefficients=[1,0,1],lower=endpoint(F(0)),upper=endpoint(F(2)),iterations=8)),
  ("math.polynomial_root_bisection_int",dict(coefficients=[-1,1],lower=endpoint(F(0)),upper=endpoint(F(2)),iterations=65)),
  ("math.romberg_integral_samples_int",dict(samples=[1,2,3,4],start=endpoint(F(0)),end=endpoint(F(1)))),
  ("math.romberg_integral_samples_int",dict(samples=[1]*258,start=endpoint(F(0)),end=endpoint(F(1)))),
  ("optimization.bounded_linear_program_int",dict(objective=[1],lower=[2],upper=[1],constraints=[],maximize=True)),
  ("optimization.bounded_linear_program_int",dict(objective=[1],lower=[0],upper=[1],constraints=[dict(coefficients=[0],bound=1)]*13,maximize=True)),
  ("math.matrix_adjugate_int",dict(matrix=[[1,2]])),
 ]:run(name,inp,reject=True)
 print(f"PASS {count} independent exact rational approximation cases/{refusals} refusals both DSL")
