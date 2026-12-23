"""Independent synthetic exact geometry from constructed shapes and formulas."""
from fractions import Fraction as F
from pathlib import Path
from itertools import product
import tempfile,subprocess,json,random,sys
cli=Path(sys.argv[1]).resolve();rng=random.Random(878);lo,hi=-(1<<63),(1<<63)-1
def pt(a):return {"x":a[0],"y":a[1]}
def f(q):return F(int(q["numerator"]),int(q["denominator"]))
def p(q):return f(q["x"]),f(q["y"])
def sub(a,b):return a[0]-b[0],a[1]-b[1]
def dot(a,b):return sum(x*y for x,y in zip(a,b))
def cross(a,b):return a[0]*b[1]-a[1]*b[0]
with tempfile.TemporaryDirectory(prefix="exact-planar-v2-") as tmp:
 pp=Path(tmp);count=0
 def run(name,ports,inputs):
  global count
  op="math."+name+"@1.0.0";j=pp/"flow.json";t=pp/"flow.loom";q=pp/"input.json"
  j.write_text(json.dumps({"schema":1,"name":"probe","inputs":ports,"steps":[{"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in ports}}],"outputs":{"report":{"ref":"steps.r"}}}))
  t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ports)+");\noutput report=$steps.r;\n");q.write_text(json.dumps(inputs))
  rs=[subprocess.run([cli,cmd,path,"--input",q],capture_output=True,timeout=20) for cmd,path in [("run",j),("run-text",t)]]
  assert all(r.returncode==0 for r in rs),[r.stderr for r in rs]
  assert rs[0].stdout==rs[1].stdout;count+=1;return json.loads(rs[0].stdout)["report"]
 for case in range(16):
  a,b=rng.randrange(-8,1),rng.randrange(-8,1);c,d=rng.randrange(1,9),rng.randrange(1,9)
  # Known right triangle centroid; alternate winding.
  triangle=[(a,b),(c,b),(a,d)];sign=1
  if case%2:triangle.reverse();sign=-1
  r=run("planar_polygon_centroid_int",{"points":"records"},{"points":[pt(q) for q in triangle]})
  assert int(r["signed_twice_area"])==sign*(c-a)*(d-b) and f(r["area"])==F((c-a)*(d-b),2)
  assert p(r["centroid"])==(F(2*a+c,3),F(2*b+d,3))
  x1,x2=sorted(rng.sample(range(-6,7),2));y1,y2=sorted(rng.sample(range(-6,7),2))
  rect=lambda a,b,c,d:{"x1":a,"y1":b,"x2":c,"y2":d}
  s1=set(product(range(a,c),range(b,d)));s2=set(product(range(x1,x2),range(y1,y2)))
  r=run("planar_rectangle_iou_int",{"left":"object","right":"object"},{"left":rect(a,b,c,d),"right":rect(x1,y1,x2,y2)})
  assert int(r["intersection_area"])==len(s1&s2) and int(r["union_area"])==len(s1|s2) and f(r["iou"])==F(len(s1&s2),len(s1|s2))
  q=(rng.randrange(-10,11),rng.randrange(-10,11));u,v=F(q[0]-a,c-a),F(q[1]-b,d-b);weights=[1-u-v,u,v]
  r=run("planar_triangle_barycentric_int",{k:"object" for k in ("point","a","b","c")},{"point":pt(q),"a":pt((a,b)),"b":pt((c,b)),"c":pt((a,d))})
  assert [f(z) for z in r["weights"]]==weights and r["inside"]==all(z>=0 for z in weights)
  xx,xy,yx,yy=[rng.randrange(-3,4) for _ in range(4)];tx,ty=rng.randrange(-4,5),rng.randrange(-4,5)
  transform=lambda q:(xx*q[0]+xy*q[1]+tx,yx*q[0]+yy*q[1]+ty)
  src=[(a,b),(c,b),(a,d)];qs=[q,(lo,hi),(hi,lo)]
  r=run("planar_affine_map_int",{"correspondences":"records","queries":"records"},{"correspondences":[{"source":pt(v),"target":pt(transform(v))} for v in src],"queries":[pt(v) for v in qs]})
  assert f(r["determinant"])==xx*yy-xy*yx and [(v["ordinal"],p(v["point"])) for v in r["mapped"]]==list(enumerate(map(transform,qs)))
  dx,dy=rng.randrange(1,5),rng.randrange(-4,5);w,h=rng.randrange(1,5),rng.randrange(1,5)
  pts=[(a,b),(a+w*dx,b+w*dy),(a+w*dx-h*dy,b+w*dy+h*dx),(a-h*dy,b+h*dx)];rng.shuffle(pts)
  r=run("planar_minimum_area_rectangle_int",{"points":"records"},{"points":[pt(v) for v in pts]})
  corners=[p(v) for v in r["corners"]];assert set(corners)==set(pts) and f(r["area"])==w*h*(dx*dx+dy*dy)
  # Parallel segments with overlapping x spans: exact separation and witness.
  gap=rng.randrange(0,6);left=[(a,b),(c,b)];right=[(a+1,b+gap),(c+1,b+gap)]
  r=run("planar_segment_distance_int",{k:"object" for k in "abcd"},dict(zip("abcd",map(pt,left+right))))
  u,v=p(r["left_point"]),p(r["right_point"])
  assert u[1]==b and a<=u[0]<=c and v[1]==b+gap and a+1<=v[0]<=c+1
  assert f(r["distance_squared"])==gap*gap==dot(sub(u,v),sub(u,v))
 print(f"{count} exact synthetic planar shape certificates both DSL")
