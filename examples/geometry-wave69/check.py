"""Exact independent finite geometry references and dual-DSL gate."""
import itertools as it,json,random,subprocess,sys,tempfile
from fractions import Fraction as F
from pathlib import Path
OPS=["math.triangulate_simple_planar_polygon_int","math.minimum_enclosing_planar_circle_int","math.convex_planar_minkowski_sum_int","math.clip_planar_voronoi_cell_int","math.synchronized_planar_path_closest_approach_int","math.audit_triangle_mesh_edge_incidence_int","math.orient_triangle_mesh_faces_int","math.audit_triangle_mesh_vertex_links_int","math.closed_oriented_mesh_volume_centroid_int","math.sample_planar_triangle_mesh_affine_int"]
PORTS=[dict(points="records"),dict(points="records"),dict(left="records",right="records"),dict(polygon="records",sites="records",site="int64"),dict(left="records",right="records"),dict(vertex_count="int64",faces="array"),dict(vertex_count="int64",faces="array"),dict(vertex_count="int64",faces="array"),dict(vertices="records",faces="array"),dict(vertices="records",faces="array",values="array",queries="records")]
def P(x,y):return dict(x=x,y=y)
def Z(x,y,z):return dict(x=x,y=y,z=z)
def T(t,x,y):return dict(t=t,x=x,y=y)
def xy(p):return (F(p["x"]),F(p["y"]))
def sub(a,b):return tuple(x-y for x,y in zip(a,b))
def dot(a,b):return sum(x*y for x,y in zip(a,b))
def sq(a,b):d=sub(a,b);return dot(d,d)
def cross(a,b,c):
 u,v=sub(b,a),sub(c,a);return u[0]*v[1]-u[1]*v[0]
def area(p):return sum(x*v-y*u for (x,y),(u,v) in zip(p,p[1:]+p[:1]))/2
def Q(p):return dict(x=str(p[0]),y=str(p[1]))
def intersect_lines(a,b):
 x,y,c=a;u,v,d=b;det=x*v-y*u
 return None if not det else (F(c*v-y*d,det),F(x*d-c*u,det))
def triangulate(points):
 p=list(map(xy,points));s=1 if area(p)>0 else -1;ids=list(range(len(p)));tri=[]
 def weights(i,j,k,z):
  a,b,c=p[i],p[j],p[k];d=cross(a,b,c)
  return (cross(z,b,c)/d,cross(a,z,c)/d,cross(a,b,z)/d)
 while len(ids)>3:
  options=[]
  for k,j in enumerate(ids):
   i,l=ids[k-1],ids[(k+1)%len(ids)]
   if cross(p[i],p[j],p[l])*s<=0:continue
   if any(min(weights(i,j,l,p[z]))>=0 for z in ids if z not in (i,j,l)):continue
   options.append((k,i,j,l))
  k,i,j,l=options[0];tri.append([i,j,l] if s>0 else [l,j,i]);ids.pop(k)
 tri.append(ids if s>0 else ids[::-1]);assert all(cross(*(p[i] for i in t))>0 for t in tri)
 assert sum(cross(*(p[i] for i in t))/2 for t in tri)==abs(area(p))
 edge_counts={}
 for t in tri:
  for a,b in zip(t,t[1:]+t[:1]):edge_counts[tuple(sorted((a,b)))]=edge_counts.get(tuple(sorted((a,b))),0)+1
 assert {k for k,v in edge_counts.items() if v==1}=={tuple(sorted((i,(i+1)%len(p)))) for i in range(len(p))};assert max(edge_counts.values())<=2
 return dict(triangles=tri)
def circle(points):
 p=list(map(xy,points));best=None
 for n in (1,2,3):
  for ids in it.combinations(range(len(p)),n):
   q=[p[i] for i in ids];a=q[0]
   if n==1:o=a
   elif n==2:o=tuple((x+y)/2 for x,y in zip(*q))
   else:
    def eq(b):d=sub(b,a);return 2*d[0],2*d[1],dot(b,b)-dot(a,a)
    o=intersect_lines(eq(q[1]),eq(q[2]))
    if o is None:continue
   r=sq(o,a)
   if all(sq(o,x)<=r for x in p) and (best is None or r<best[0]):best=(r,o,ids)
 r,o,ids=best;return dict(center=Q(o),radius_squared=str(r),support=list(ids))
def hull(p):
 # Independent supporting-edge enumeration; drop interior collinear vertices.
 p=sorted(set(p))
 if len(p)<3 or all(cross(p[0],p[-1],x)==0 for x in p):return p[:1]+p[-1:] if len(p)>1 else p
 nxt={}
 for a,b in it.permutations(p,2):
  if any(cross(a,b,x)<0 for x in p):continue
  if any(cross(a,b,x)==0 and dot(sub(x,a),sub(b,a))<0 for x in p):continue
  if any(cross(a,b,x)==0 and dot(sub(x,b),sub(b,a))>0 for x in p):continue
  nxt[a]=b
 start=p[0];o=[start];v=nxt[start]
 while v!=start:
  assert v not in o;o.append(v);v=nxt[v]
 return o
def minkowski(left,right):return dict(hull=[Q(x) for x in hull([tuple(a+b for a,b in zip(xy(x),xy(y))) for x in left for y in right])])
def voronoi(polygon,sites,site):
 # Pair all exact boundary-line intersections, then retain all inequalities.
 p=list(map(xy,polygon));s=list(map(xy,sites));a=s[site];hs=[]
 if area(p)<0:p.reverse()
 for x,y in zip(p,p[1:]+p[:1]):
  u,v=sub(y,x);hs.append((v,-u,v*x[0]-u*x[1]))
 for j,b in enumerate(s):
  if j!=site:
   u,v=sub(b,a);hs.append((2*u,2*v,dot(b,b)-dot(a,a)))
 verts=[]
 for x,y in it.combinations(hs,2):
  v=intersect_lines(x,y)
  if v is not None and all(a*v[0]+b*v[1]<=c for a,b,c in hs):verts.append(v)
 h=hull(verts);return dict(polygon=[Q(x) for x in h],area=str(area(h)))
def approach(left,right):
 lo=max(left[0]["t"],right[0]["t"]);hi=min(left[-1]["t"],right[-1]["t"])
 if lo>hi:return dict(overlap=False,time=None,distance_squared=None,left=None,right=None)
 knots=sorted({lo,hi}|{p["t"] for p in left+right if lo<=p["t"]<=hi})
 def at(path,t):
  for a,b in zip(path,path[1:]):
   if a["t"]<=t<=b["t"]:return tuple((x*(b["t"]-t)+y*(t-a["t"]))/(b["t"]-a["t"]) for x,y in zip(xy(a),xy(b)))
 cand=set(map(F,knots))
 for a,b in zip(knots,knots[1:]):
  a,b=F(a),F(b);u=sub(at(left,a),at(right,a));v=sub(at(left,b),at(right,b));d=tuple((y-x)/(b-a) for x,y in zip(u,v));k=dot(d,d)
  if k:
   t=a-dot(u,d)/k
   if a<t<b:cand.add(t)
 t=min(cand,key=lambda t:(sq(at(left,t),at(right,t)),t));l,r=at(left,t),at(right,t);return dict(overlap=True,time=str(t),distance_squared=str(sq(l,r)),left=Q(l),right=Q(r))
def incidence(faces):
 d={}
 for i,f in enumerate(faces):
  for a,b in zip(f,f[1:]+f[:1]):
   d.setdefault(tuple(sorted((a,b))),[]).append((i,a<b))
 return d
def edges(vertex_count,faces):
 d=incidence(faces);b=[list(k) for k,v in sorted(d.items()) if len(v)==1];nm=[list(k) for k,v in sorted(d.items()) if len(v)>2];c=[list(k) for k,v in sorted(d.items()) if len(v)==2 and v[0][1]==v[1][1]]
 g={x:sorted(y for k in b if x in k for y in k if y!=x) for x in {v for k in b for v in k}};regular=all(len(v)==2 for v in g.values());loops=[]
 if regular:
  while g:
   start=min(g);walk=[start];pr,cur=start,g[start][0]
   while cur!=start:
    walk.append(cur);pr,cur=cur,next(x for x in g[cur] if x!=pr)
   for v in walk:del g[v]
   loops.append(walk+[start])
 return dict(edge_count=len(d),boundary_edges=b,nonmanifold_edges=nm,orientation_conflicts=c,boundary_cycles_regular=regular,boundary_cycles=loops,unused_vertices=sorted(set(range(vertex_count))-{x for f in faces for x in f}))
def orient(vertex_count,faces):
 d=incidence(faces);g=[set() for _ in faces]
 for v in d.values():
  if len(v)==2:i,j=v[0][0],v[1][0];g[i].add(j);g[j].add(i)
 roots=[];seen=set()
 for i in range(len(faces)):
  if i in seen:continue
  roots.append(i);todo=[i];seen.add(i)
  while todo:
   k=todo.pop()
   for j in g[k]-seen:todo.append(j);seen.add(j)
 for flips in it.product([False,True],repeat=len(faces)):
  if any(flips[i] for i in roots):continue
  out=[f if not flip else [f[0],f[2],f[1]] for f,flip in zip(faces,flips)]
  if all(len(v)<2 or v[0][1]!=v[1][1] for v in incidence(out).values()):return dict(orientable=True,faces=out,flipped_faces=[i for i,v in enumerate(flips) if v])
 return dict(orientable=False,faces=[],flipped_faces=[])
def links(vertex_count,faces):
 classes=[]
 for v in range(vertex_count):
  es=[set(f)-{v} for f in faces if v in f];p=set().union(*es) if es else set()
  if not p:classes.append("unused");continue
  reached={min(p)}
  while True:
   nxt=reached|set().union(*(e for e in es if e&reached))
   if nxt==reached:break
   reached=nxt
  deg=[sum(x in e for e in es) for x in p]
  classes.append("interior" if reached==p and all(x==2 for x in deg) else "boundary" if reached==p and deg.count(1)==2 and all(x in (1,2) for x in deg) else "nonmanifold")
 return dict(all_vertices_manifold=all(x in ("interior","boundary") for x in classes),classes=classes)
def volume(vertices,faces):
 p=[tuple(v[k] for k in "xyz") for v in vertices];total=0;mom=[0]*3
 for i,j,k in faces:
  a,b,c=p[i],p[j],p[k]
  det=sum(a[l]*(b[(l+1)%3]*c[(l+2)%3]-b[(l+2)%3]*c[(l+1)%3]) for l in range(3));total+=det
  for l in range(3):mom[l]+=det*(a[l]+b[l]+c[l])
 return dict(signed_volume=str(F(total,6)),centroid={k:str(F(x,4*total)) for k,x in zip("xyz",mom)} if total else None)
def sample(vertices,faces,values,queries):
 p=list(map(xy,vertices));out=[]
 for z in map(xy,queries):
  r=dict(found=False,face=None,weights=[],value=None)
  for i,f in enumerate(faces):
   a,b,c=[p[j] for j in f];den=cross(a,b,c);u=cross(z,b,c)/den;v=cross(a,z,c)/den;w=1-u-v
   if min(u,v,w)>=0:r=dict(found=True,face=i,weights=list(map(str,(u,v,w))),value=str(sum(x*values[j] for x,j in zip((u,v,w),f))));break
  out.append(r)
 return dict(samples=out)
REF=[triangulate,circle,minkowski,voronoi,approach,edges,orient,links,volume,sample]
SQUARE=[P(0,0),P(4,0),P(4,4),P(0,4)];TET=[[0,2,1],[0,1,3],[0,3,2],[1,2,3]];V=[Z(0,0,0),Z(1,0,0),Z(0,1,0),Z(0,0,1)];FACES=[[0,1,2],[0,2,3]]
S=[dict(points=SQUARE),dict(points=SQUARE),dict(left=SQUARE,right=[P(-1,0),P(1,0)]),dict(polygon=SQUARE,sites=[P(1,2),P(3,2)],site=0),dict(left=[T(0,0,0),T(3,3,0)],right=[T(0,1,1),T(3,1,1)]),dict(vertex_count=4,faces=FACES),dict(vertex_count=4,faces=[TET[0],TET[1][::-1],TET[2],TET[3]]),dict(vertex_count=4,faces=TET),dict(vertices=V,faces=TET),dict(vertices=SQUARE,faces=FACES,values=[0,4,8,4],queries=[P(2,2),P(5,5)])]
def strict(a,b):
 assert type(a)==type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys(),(a,b)
  for k in a:strict(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b),(a,b)
  for x,y in zip(a,b):strict(x,y)
 else:assert a==b,(a,b)
def bundle():
 ports={};data={};steps=[];lines=[];out={};want={}
 for i,(op,p,d) in enumerate(zip(OPS,PORTS,S)):
  name="r"+str(i);args={}
  for k,kind in p.items():
   if i==8 and k=="faces":continue
   key=f"i{i}_{k}";ports[key]=kind;data[key]=d[k];args[k]=dict(ref="inputs."+key)
  if i==8:args["faces"]=dict(ref="steps.oriented_faces")
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":args}));lines.append("let "+name+"="+op+"@1.0.0("+",".join(k+"=$"+v["ref"] for k,v in args.items())+");");out[name]=dict(ref="steps."+name)
  if i==6:
   steps.append(dict(id="oriented_faces",use="object.get_array@1.0.0",**{"with":dict(object=dict(ref="steps.r6"),field=dict(value="faces"))}))
   lines.append('let oriented_faces=object.get_array@1.0.0(object=$steps.r6,field="faces");')
  dd=dict(d)
  if i==8:dd["faces"]=want["r6"]["faces"]
  want[name]=REF[i](**dd)
 return dict(schema=1,name="geometry69",inputs=ports,steps=steps,outputs=out),"loom 1;\nformula geometry69;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+"\n".join(lines)+"\n"+"".join(f"output {k}=$steps.{k};\n" for k in out),data,want
def main():
 only=sys.argv[1]=="--oracle-only";cli=sys.argv[1];rng=random.Random(69);good=bad=0
 with tempfile.TemporaryDirectory() as tmp:
  p=Path(tmp);fj=p/"probe.json";ft=p/"probe.loom";fi=p/"input.json"
  def run(i,d,reject=False):
   nonlocal good,bad
   if only:
    if reject:return
    good+=1;return REF[i](**d)
   op=OPS[i]+"@1.0.0";ports=PORTS[i]
   fj.write_text(json.dumps(dict(schema=1,name="probe",inputs=ports,steps=[dict(id="r",use=op,**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.r")))))
   ft.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+"let r="+op+"("+",".join(k+"=$inputs."+k for k in ports)+");\noutput result=$steps.r;\n")
   fi.write_text(json.dumps(d));rs=[subprocess.run([cli,cmd,fp,"--input",fi],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,fp in [("run",fj),("run-text",ft)]]
   if reject:
    assert all(x.returncode==1 and not x.stdout.strip() for x in rs),(i,[(x.returncode,x.stderr) for x in rs]);bad+=1;return
   assert all(x.returncode==0 and not x.stderr for x in rs),(i,[(x.returncode,x.stderr) for x in rs]);assert rs[0].stdout==rs[1].stdout
   strict(json.loads(rs[0].stdout)["result"],REF[i](**d));good+=1
  for i,s in enumerate(S):run(i,s)
  # Every nonempty subset of tetra faces and every winding of the full tetra.
  for m in range(1,16):
   fs=[f for j,f in enumerate(TET) if m>>j&1]
   for i in (5,6,7):run(i,dict(vertex_count=4,faces=fs))
   run(1,dict(points=[p for j,p in enumerate(SQUARE) if m>>j&1]))
  for m in range(16):
   fs=[f if not m>>j&1 else [f[0],f[2],f[1]] for j,f in enumerate(TET)]
   run(6,dict(vertex_count=4,faces=fs));fixed=orient(4,fs)["faces"];run(8,dict(vertices=V,faces=fixed))
  for _ in range(16):
   w,h=rng.randint(4,12),rng.randint(4,12);p=[P(0,0),P(w,0),P(w,h),P(0,h)]
   if rng.randrange(2):p=p[::-1]
   run(0,dict(points=p));conc=[P(0,0),P(w,0),P(w,h),P(w//2,h//2),P(0,h)];run(0,dict(points=conc if rng.randrange(2) else conc[::-1]))
   sites=[P(x,y) for x,y in rng.sample(list(it.product(range(1,w),range(1,h))),3)];cells=[voronoi(p,sites,j) for j in range(3)];assert sum(F(c["area"]) for c in cells)==w*h
   for j in range(3):run(3,dict(polygon=p,sites=sites,site=j))
   a=[P(x,y) for x,y in rng.sample(list(it.product(range(-3,4),repeat=2)),4)];run(1,dict(points=a));run(2,dict(left=a,right=sites))
   path=lambda ts:[T(t,rng.randint(-4,4),rng.randint(-4,4)) for t in ts]
   run(4,dict(left=path([0,2,5]),right=path([1,3,6])))
   origin=[rng.randint(-10,10) for _ in range(3)];scale=rng.randint(1,5);vv=[Z(*(origin[i]+scale*v[k] for i,k in enumerate("xyz"))) for v in V];run(8,dict(vertices=vv,faces=TET));assert F(volume(vv,TET)["signed_volume"])==F(scale**3,6)
   run(9,dict(vertices=p,faces=FACES,values=[2*x["x"]-x["y"] for x in p],queries=[P(1,1),P(w,h),P(w+1,h)]))
  run(2,dict(left=[P(2**63-1,0)],right=[P(2**63-1,0)]));run(1,dict(points=[P(-2**63,0),P(2**63-1,0)]))
  run(4,dict(left=[T(-2**63,0,0),T(2**63-1,0,0)],right=[T(-2**63,-1,0),T(2**63-1,1,0)]))
  run(4,dict(left=[T(0,0,0),T(1,1,0)],right=[T(2,0,0),T(3,1,0)]))
  run(7,dict(vertex_count=5,faces=[[0,1,2],[0,3,4]]));run(5,dict(vertex_count=5,faces=[[0,1,2],[0,1,3],[0,1,4]]))
  for i,d in [(0,dict(points=[P(0,0),P(4,4),P(0,4),P(4,0)])),(1,dict(points=[P(0,0)]*2)),(2,dict(left=[],right=SQUARE)),(3,dict(polygon=SQUARE,sites=[P(0,0)],site=0)),(4,dict(left=[T(0,0,0),T(0,1,0)],right=S[4]["right"])),(5,dict(vertex_count=4,faces=[[0,1,2],[2,1,0]])),(6,dict(vertex_count=5,faces=[[0,1,2],[0,1,3],[0,1,4]])),(7,dict(vertex_count=4,faces=[[0,0,1]])),(8,dict(vertices=V,faces=[[0,1,2]])),(9,dict(vertices=SQUARE,faces=FACES,values=[0],queries=[]))]:run(i,d,True)
  here=Path(__file__).parent;j,t,d,e=bundle();strict(json.loads((here/"formula.json").read_text()),j);assert (here/"formula.loom").read_text()==t;strict(json.loads((here/"input.json").read_text()),d);strict(json.loads((here/"expected.json").read_text()),e)
  if only:print(f"{good} planned positive references; 15 tetra subsets,16 windings,16 exact Voronoi area partitions; fixture exact; no native");return
  rs=[subprocess.run([cli,cmd,here/f,"--input",here/"input.json"],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,f in [("run","formula.json"),("run-text","formula.loom")]]
  assert all(x.returncode==0 and not x.stderr for x in rs) and rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout),e)
 print(f"{good} positive, {bad} whole refusals both DSL; 11-step geometry lab")
if __name__=="__main__":main()
