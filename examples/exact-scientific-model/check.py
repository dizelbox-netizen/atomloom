"""Independent exact mathematical contracts and identities."""
from fractions import Fraction as F
from itertools import permutations
from math import prod
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1538);lo,hi=-(1<<63),(1<<63)-1
names=["math.natural_cubic_spline_coefficients_int","math.matrix_kronecker_product_int","math.jacobi_linear_iteration_int","math.planar_circumcircle_int","math.spatial_tetrahedron_barycentric_int","metrics.weighted_tail_mean_int"]
ports=[dict(points="records"),dict(left="array",right="array"),dict(matrix="array",rhs="array",initial="array",iterations="int64"),dict(points="records"),dict(vertices="records",point="object"),dict(rows="records",numerator="int64",denominator="int64",upper="bool")]
def rat(x):return dict(numerator=str(F(x).numerator),denominator=str(F(x).denominator))
def read(x):return F(int(x["numerator"]),int(x["denominator"]))
def spline_check(points,out):
 assert len(out)==len(points)-1
 prev=None
 for i,r in enumerate(out):
  x,y=points[i]["x"],points[i]["y"];h=points[i+1]["x"]-x
  assert (r["left"],r["right"])==(x,x+h)
  a,b,c,d=map(lambda k:read(r[k]),"abcd")
  assert a==y and a+b*h+c*h*h+d*h*h*h==points[i+1]["y"]
  assert (b,2*c)==prev if prev is not None else c==0
  prev=(b+2*c*h+3*d*h*h,2*c+6*d*h)
 assert prev[1]==0
def kron(a,b):return [[str(a[i//len(b)][j//len(b[0])]*b[i%len(b)][j%len(b[0])]) for j in range(len(a[0])*len(b[0]))] for i in range(len(a)*len(b))]
def jacobi(a,b,x,n):
 x=list(map(F,x));out=[]
 for k in range(n+1):
  r=[bi-sum(v*z for v,z in zip(row,x)) for bi,row in zip(b,a)]
  out.append(dict(iteration=k,values=list(map(rat,x)),residual_squared=rat(sum(z*z for z in r))))
  x=[F(b[i]-sum(a[i][j]*x[j] for j in range(len(x)) if i!=j),a[i][i]) for i in range(len(x))]
 return out
def circle_check(points,out):
 x=read(out["center"]["x"]);y=read(out["center"]["y"]);r=read(out["radius_squared"])
 assert all((x-p["x"])**2+(y-p["y"])**2==r for p in points) and r>0
def det(a):
 return sum((-1)**sum(p[i]>p[j] for i in range(3) for j in range(i+1,3))*prod(a[i][p[i]] for i in range(3)) for p in permutations(range(3)))
def tetra_check(v,p,out):
 axes="xyz";a=[[v[i][k]-v[0][k] for k in axes] for i in range(1,4)];d=det(a)
 assert int(out["signed_six_volume"])==d
 w=list(map(read,out["weights"]));assert len(w)==4 and sum(w)==1 and all(sum(wj*r[k] for wj,r in zip(w,v))==p[k] for k in axes);assert out["inside_or_boundary"]==all(z>=0 for z in w)
def tail(rows,n,d,upper):
 groups={}
 for r in rows:groups[r["value"]]=groups.get(r["value"],0)+r["weight"]
 total=sum(groups.values());m=F(total*n,d);covered=F();s=F();cutoff=0;used=F()
 for x,w in sorted(groups.items(),reverse=upper):
  overlap=max(F(),min(covered+w,m)-covered)
  if overlap:cutoff=x;used=overlap;s+=x*overlap
  covered+=w
 return dict(mean=rat(s/m),mass=rat(m),cutoff=cutoff,cutoff_used_mass=rat(used),total_weight=str(total))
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
  points=[dict(x=x,y=rng.choice([lo,hi,-1,0,1])) for x in sorted(rng.sample([lo,hi,*range(-8,9)],rng.randrange(2,9)))];spline_check(points,run(0,dict(points=points)))
  n,m,k,l=[rng.randrange(1,5) for _ in range(4)];a=[rng.choices([lo,hi,-1,0,1],k=m) for _ in range(n)];b=[rng.choices([lo,hi,-1,0,1],k=l) for _ in range(k)];assert run(1,dict(left=a,right=b))==kron(a,b)
  n=rng.randrange(1,5);a=[rng.choices([lo,hi,-1,0,1],k=n) for _ in range(n)];b=rng.choices([lo,hi,-1,0,1],k=n);x=rng.choices([lo,hi,-1,0,1],k=n)
  for i in range(n):a[i][i]=rng.choice([lo,hi,-1,1,2])
  k=rng.randrange(0,8);assert run(2,dict(matrix=a,rhs=b,initial=x,iterations=k))==jacobi(a,b,x,k)
  while True:
   pts=[dict(x=rng.choice([lo,hi,-2,0,1]),y=rng.choice([lo,hi,-2,0,1])) for _ in range(3)]
   x,y,z=pts
   if (y["x"]-x["x"])*(z["y"]-x["y"])!=(y["y"]-x["y"])*(z["x"]-x["x"]):break
  circle_check(pts,run(3,dict(points=pts)))
  while True:
   v=[dict(zip("xyz",rng.choices([lo,hi,-1,0,1],k=3))) for _ in range(4)]
   if det([[v[i][k]-v[0][k] for k in "xyz"] for i in range(1,4)]):break
  p0=dict(zip("xyz",rng.choices([lo,hi,-1,0,1],k=3)));tetra_check(v,p0,run(4,dict(vertices=v,point=p0)))
  rows=[dict(value=rng.choice([lo,hi,-1,0,1]),weight=rng.choice([0,1,2,hi])) for _ in range(rng.randrange(1,9))];rows[0]["weight"]=1;d=rng.choice([1,3,hi]);n=rng.choice([1,d]);u=rng.choice([True,False]);assert run(5,dict(rows=rows,numerator=n,denominator=d,upper=u))==tail(rows,n,d,u)
 points=[dict(x=i,y=hi) for i in range(16)];spline_check(points,run(0,dict(points=points)))
 a=[[hi]*8 for _ in range(8)];b=[[lo]*8 for _ in range(8)];assert run(1,dict(left=a,right=b))==kron(a,b)
 a=[[1 if i==j else 0 for j in range(8)] for i in range(8)];b=[hi]*8;x=[lo]*8;assert run(2,dict(matrix=a,rhs=b,initial=x,iterations=16))==jacobi(a,b,x,16)
 pts=[dict(x=lo,y=lo),dict(x=hi,y=lo),dict(x=lo,y=hi)];circle_check(pts,run(3,dict(points=pts)))
 v=[dict(x=lo,y=lo,z=lo),dict(x=hi,y=lo,z=lo),dict(x=lo,y=hi,z=lo),dict(x=lo,y=lo,z=hi)];p0=v[0];tetra_check(v,p0,run(4,dict(vertices=v,point=p0)))
 rows=[dict(value=lo if i%2 else hi,weight=hi) for i in range(128)];assert run(5,dict(rows=rows,numerator=1,denominator=hi,upper=True))==tail(rows,1,hi,True)
 for i,inp in [(0,dict(points=[dict(x=1,y=2)])),(0,dict(points=[dict(x=1,y=2),dict(x=1,y=3)])),(0,dict(points=[dict(x=i,y=0) for i in range(17)])),(1,dict(left=[[1],[2,3]],right=[[1]])),(1,dict(left=[[1]*9],right=[[1]])),(2,dict(matrix=[[0]],rhs=[1],initial=[1],iterations=1)),(2,dict(matrix=[[1]],rhs=[1],initial=[1],iterations=17)),(3,dict(points=[dict(x=0,y=0)]*3)),(3,dict(points=[dict(x=0,y=0)]*2)),(4,dict(vertices=[dict(x=0,y=0,z=0)]*4,point=dict(x=0,y=0,z=0))),(4,dict(vertices=v,point=dict(x=0,y=0))),(5,dict(rows=[dict(value=0,weight=0)],numerator=1,denominator=1,upper=False)),(5,dict(rows=[dict(value=0,weight=1)],numerator=2,denominator=1,upper=False)),(5,dict(rows=[dict(value=0,weight=1)]*129,numerator=1,denominator=1,upper=False))]:run(i,inp,True)
 print(f"{count} exact, {refusals} whole refusals, both DSL forms")
