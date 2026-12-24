"""Independent exact polygon integrals, interpolation and conditional evidence."""
from fractions import Fraction as F
from itertools import product,combinations
from math import prod
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1568);lo,hi=-(1<<63),(1<<63)-1
names=["math.planar_polygon_area_moments_int","math.spatial_triangle_area_squared_int","math.hermite_interpolation_coefficients_int","math.matrix_geometric_sum_int","probability.bernoulli_conditional_success_marginals_int","metrics.empirical_copula_grid_int"]
ports=[dict(points="records"),dict(vertices="records"),dict(points="records"),dict(matrix="array",exponent="int64"),dict(trials="records",successes="int64"),dict(rows="records",bins="int64")]
def rat(x):return dict(numerator=str(F(x).numerator),denominator=str(F(x).denominator))
def read(x):return F(int(x["numerator"]),int(x["denominator"]))
def polygon(points):
 # Triangulate oriented fan from first point. Uniform triangle simplex moments.
 a=F();sx=sy=xx=yy=xy=F()
 for j in range(1,len(points)-1):
  v=[points[0],points[j],points[j+1]];x=[r["x"] for r in v];y=[r["y"] for r in v]
  m=F((x[1]-x[0])*(y[2]-y[0])-(y[1]-y[0])*(x[2]-x[0]),2)
  a+=m;sx+=m*sum(x)/3;sy+=m*sum(y)/3
  xx+=m*F(sum(xi*xj*(2 if i==j else 1) for i,xi in enumerate(x) for j,xj in enumerate(x)),12)
  yy+=m*F(sum(yi*yj*(2 if i==j else 1) for i,yi in enumerate(y) for j,yj in enumerate(y)),12)
  xy+=m*F(sum(xi*yj*(2 if i==j else 1) for i,xi in enumerate(x) for j,yj in enumerate(y)),12)
 cx,cy=sx/a,sy/a;sgn=1 if a>0 else -1;a*=sgn;xx*=sgn;yy*=sgn;xy*=sgn
 return dict(area=rat(a),centroid=dict(x=rat(cx),y=rat(cy)),origin=dict(xx=rat(xx),yy=rat(yy),xy=rat(xy)),central=dict(xx=rat(xx-a*cx*cx),yy=rat(yy-a*cy*cy),xy=rat(xy-a*cx*cy)))
def triangle(v):
 def diff(a,b):return [a[k]-b[k] for k in "xyz"]
 a,b=diff(v[1],v[0]),diff(v[2],v[0]);norm=sum(x*x for x in a)*sum(x*x for x in b)-sum(x*y for x,y in zip(a,b))**2
 c=[a[1]*b[2]-a[2]*b[1],a[2]*b[0]-a[0]*b[2],a[0]*b[1]-a[1]*b[0]]
 return dict(area_squared=rat(F(norm,4)),oriented_double_area_vector=list(map(str,c)),degenerate=not norm)
def hermite_check(points,out):
 c=list(map(read,out));assert len(c)==2*len(points)
 for r in points:
  x=r["x"];assert sum(v*x**k for k,v in enumerate(c))==r["y"];assert sum(k*c[k]*x**(k-1) for k in range(1,len(c)))==r["derivative"]
def matrix_sum(a,k):
 n=len(a);I=[[int(i==j) for j in range(n)] for i in range(n)]
 def mul(x,y):return [[sum(u*v for u,v in zip(r,col)) for col in zip(*y)] for r in x]
 def power(t):
  if not t:return I
  half=power(t//2);z=mul(half,half);return mul(z,a) if t%2 else z
 ps=[power(t) for t in range(k+1)];return [[str(sum(p[i][j] for p in ps)) for j in range(n)] for i in range(n)]
def conditional(trials,k):
 p=[F(r["numerator"],r["denominator"]) for r in trials];n=len(p);mass=F();m=[F() for _ in p]
 for selected in combinations(range(n),k):
  sel=set(selected);w=prod(q if i in sel else 1-q for i,q in enumerate(p));mass+=w
  for i in sel:m[i]+=w
 return dict(conditioning_probability=rat(mass),defined=bool(mass),marginals=[dict(trial=i,conditional_success=rat(v/mass) if mass else None) for i,v in enumerate(m)])
def copula(rows,b):
 n=len(rows);counts=[[0]*b for _ in range(b)];edges=[F(j,b) for j in range(1,b+1)]
 for r in rows:
  q=[]
  for k in "xy":
   rank=F(sum(s[k]<r[k] for s in rows))+F(sum(s[k]==r[k] for s in rows)+1,2);q.append(next(i for i,e in enumerate(edges) if rank/n<=e))
  counts[q[0]][q[1]]+=1
 return dict(count=n,bins=b,counts=counts)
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
  x,u=sorted(rng.sample([lo,hi,-2,0,1,4],2));y,v=sorted(rng.sample([lo,hi,-2,0,1,4],2));pts=[dict(x=a,y=b) for a,b in [(x,y),(u,y),(u,v),(x,v)]]
  if rng.choice([False,True]):pts.reverse()
  assert run(0,dict(points=pts))==polygon(pts)
  v=[dict(zip("xyz",rng.choices([lo,hi,-1,0,1],k=3))) for _ in range(3)];assert run(1,dict(vertices=v))==triangle(v)
  pts=[dict(x=x,y=rng.choice([lo,hi,-1,0,1]),derivative=rng.choice([lo,hi,-1,0,1])) for x in rng.sample([lo,hi,*range(-8,9)],rng.randrange(1,6))];hermite_check(pts,run(2,dict(points=pts)))
  n=rng.randrange(1,5);a=[rng.choices([lo,hi,-1,0,1],k=n) for _ in range(n)];k=rng.randrange(0,8);assert run(3,dict(matrix=a,exponent=k))==matrix_sum(a,k)
  n=rng.randrange(1,9);trials=[dict(numerator=rng.randrange(0,4),denominator=3) for _ in range(n)];k=rng.randrange(n+1);assert run(4,dict(trials=trials,successes=k))==conditional(trials,k)
  rows=[dict(x=rng.choice([lo,hi,-1,0,1]),y=rng.choice([lo,hi,-1,0,1])) for _ in range(rng.randrange(1,26))];b=rng.randrange(2,17);assert run(5,dict(rows=rows,bins=b))==copula(rows,b)
 pts=[dict(x=x,y=y) for x,y in [(0,0),(4,0),(4,1),(1,1),(1,4),(0,4)]];assert run(0,dict(points=pts))==polygon(pts)
 v=[dict(x=lo,y=lo,z=lo),dict(x=hi,y=lo,z=lo),dict(x=lo,y=hi,z=lo)];assert run(1,dict(vertices=v))==triangle(v)
 pts=[dict(x=i,y=hi,derivative=0) for i in range(8)];hermite_check(pts,run(2,dict(points=pts)))
 a=[[hi]*6 for _ in range(6)];assert run(3,dict(matrix=a,exponent=12))==matrix_sum(a,12)
 trials=[dict(numerator=1,denominator=2)]*32;from math import comb
 assert run(4,dict(trials=trials,successes=16))==dict(conditioning_probability=rat(F(comb(32,16),2**32)),defined=True,marginals=[dict(trial=i,conditional_success=rat(F(1,2))) for i in range(32)])
 rows=[dict(x=i%5,y=i%17) for i in range(512)];assert run(5,dict(rows=rows,bins=16))==copula(rows,16)
 for i,inp in [(0,dict(points=[dict(x=x,y=y) for x,y in [(0,0),(2,2),(0,2),(2,0)]])),(0,dict(points=[dict(x=0,y=0)]*3)),(1,dict(vertices=v[:2])),(1,dict(vertices=[dict(x=0,y=0,z=0)]*4)),(2,dict(points=[dict(x=0,y=1,derivative=0)]*2)),(2,dict(points=[dict(x=i,y=0,derivative=0) for i in range(9)])),(3,dict(matrix=[[1,2]],exponent=1)),(3,dict(matrix=[[1]],exponent=13)),(4,dict(trials=[dict(numerator=2,denominator=1)],successes=1)),(4,dict(trials=[dict(numerator=1,denominator=2)],successes=2)),(4,dict(trials=[dict(numerator=1,denominator=2)]*33,successes=0)),(5,dict(rows=[dict(x=1,y=2)],bins=1)),(5,dict(rows=[dict(x=1,y=2)],bins=17)),(5,dict(rows=[dict(x=1,y=2)]*513,bins=2))]:run(i,inp,True)
 print(f"{count} exact, {refusals} whole refusals, both DSL forms")
