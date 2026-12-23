"""Exact synthetic planar geometry oracle, not geographic coordinates."""
from fractions import Fraction as F
from itertools import combinations
from pathlib import Path
import tempfile,json,subprocess,random,sys
cli=Path(sys.argv[1]).resolve();rng=random.Random(848);lo,hi=-(1<<63),(1<<63)-1
def pt(a):return {"x":a[0],"y":a[1]}
def f(q):return F(int(q["numerator"]),int(q["denominator"]))
def p(q):return f(q["x"]),f(q["y"])
def sub(a,b):return a[0]-b[0],a[1]-b[1]
def cross(a,b):return a[0]*b[1]-a[1]*b[0]
def orient(a,b,c):return cross(sub(b,a),sub(c,a))
def squared(a,b):return sum(v*v for v in sub(a,b))
def project(p,a,b):
 d=sub(b,a);den=squared(a,b);t=max(F(0),min(F(1),F(sum(u*v for u,v in zip(sub(p,a),d)),den))) if den else F(0)
 z=tuple(F(v)+t*w for v,w in zip(a,d));return t,z,squared(p,z)
def intersection(a,b,c,d):
 def on(a,b,p):return orient(a,b,p)==0 and all(min(u,v)<=x<=max(u,v) for u,v,x in zip(a,b,p))
 candidates=sorted(set(v for v in (a,b,c,d) if on(a,b,v) and on(c,d,v)))
 if len(candidates)>1:return "overlap",None,[candidates[0],candidates[-1]]
 if candidates:return "point",candidates[0],None
 den=cross(sub(b,a),sub(d,c))
 if not den:return "none",None,None
 t=F(cross(sub(c,a),sub(d,c)),den);u=F(cross(sub(c,a),sub(b,a)),den)
 return ("point",tuple(F(v)+t*w for v,w in zip(a,sub(b,a))),None) if 0<t<1 and 0<u<1 else ("none",None,None)
with tempfile.TemporaryDirectory(prefix="exact-planar-") as tmp:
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
  n=rng.randrange(2,10);vals=[lo,hi,-2,-1,0,1,2];x=[(rng.choice(vals),rng.choice(vals)) for _ in range(n)]
  # Gift wrapping: independently select farthest endpoint of each supporting edge.
  unique=sorted(set(x));hull=[]
  if len(unique)<2:hull=unique
  else:
   start=unique[0];cur=start
   while True:
    hull.append(cur);q=next(v for v in unique if v!=cur)
    for v in unique:
     o=orient(cur,q,v)
     if o<0 or o==0 and squared(cur,v)>squared(cur,q):q=v
    cur=q
    if cur==start:break
  r=run("planar_convex_hull_int",{"points":"records"},{"points":[pt(v) for v in x]})
  assert r["ordinals"]==[x.index(v) for v in hull]
  assert int(r["twice_area"])==abs(sum(cross(a,b) for a,b in zip(hull,hull[1:]+hull[:1])))
  a,b,c,d=[rng.choice(x) for _ in range(4)]
  kind,point,overlap=intersection(a,b,c,d);r=run("planar_segment_intersection_int",{k:"object" for k in "abcd"},dict(zip("abcd",map(pt,(a,b,c,d)))))
  assert r["kind"]==kind and (p(r["point"]) if r["point"] else None)==point and ([p(v) for v in r["overlap"]] if r["overlap"] else None)==overlap
  dist,i,j=min((squared(x[i],x[j]),i,j) for i,j in combinations(range(n),2))
  assert run("planar_closest_pair_int",{"points":"records"},{"points":[pt(v) for v in x]})=={"left_ordinal":i,"right_ordinal":j,"distance_squared":str(dist)}
  t,z,dist=project(c,a,b);r=run("planar_point_segment_distance_int",{"point":"object","a":"object","b":"object"},{"point":pt(c),"a":pt(a),"b":pt(b)})
  assert f(r["t"])==t and p(r["point"])==z and f(r["distance_squared"])==dist
  rectangles=[]
  for _ in x:
   a,b=rng.sample(range(-4,5),2);c,d=rng.sample(range(-4,5),2)
   rectangles.append({"x1":min(a,b),"y1":min(c,d),"x2":max(a,b),"y2":max(c,d)})
  cells={(a,b) for r in rectangles for a in range(r["x1"],r["x2"]) for b in range(r["y1"],r["y2"])}
  assert int(run("planar_rectangle_union_area_int",{"rectangles":"records"},{"rectangles":rectangles}))==len(cells)
  tol=rng.randrange(0,8)
  def recurse(a,b):
   values=[(project(x[j],x[a],x[b])[2],-j) for j in range(a+1,b)]
   if not values or max(values)[0]<=tol:return [a,b]
   mid=-max(values)[1];return recurse(a,mid)[:-1]+recurse(mid,b)
  assert run("planar_simplify_polyline_int",{"points":"records","tolerance_squared":"int64"},{"points":[pt(v) for v in x],"tolerance_squared":tol})=={"ordinals":recurse(0,n-1)}
 print(f"{count} exact independent synthetic planar geometry cases both DSL")
