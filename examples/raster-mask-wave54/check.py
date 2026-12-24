"""Independent exact set/brute raster oracles using synthetic arrays only."""
from collections import Counter
from fractions import Fraction
from itertools import product
from pathlib import Path
import json
import random
import subprocess
import sys
import tempfile

ids=["morph","fill","distance","threshold","summed","adjacency","contours","convolution","thin","align"]
ops=["image."+v for v in ("binary_mask_morphology","fill_enclosed_mask_holes","mask_squared_euclidean_distance_int",
 "otsu_integer_threshold","summed_area_rectangles_int","label_grid_boundary_adjacency_int","trace_binary_mask_boundary_loops",
 "convolve_integer_grid","thin_binary_mask_zhang_suen","align_binary_masks_iou_int")]
ports=[dict(grid="array",offsets="records",operation="string"),dict(grid="array",background_connectivity="int64",max_area="int64"),
 dict(grid="array"),dict(grid="array"),dict(grid="array",rectangles="records"),dict(grid="array"),
 dict(grid="array"),dict(grid="array",kernel="array",anchor_row="int64",anchor_col="int64"),dict(grid="array"),
 dict(reference="array",moving="array",shifts="records")]
outputs=["array","object","object","object","records","object","records","array","object","object"]
def coords(g):return set(product(range(len(g)),range(len(g[0]))))
def mask(g):return {p for p in coords(g) if g[p[0]][p[1]]}
def matrix(g,fn):return [[fn(y,x) for x in range(len(g[0]))] for y in range(len(g))]
def shift(s,dy,dx):return {(y+dy,x+dx) for y,x in s}
def off(y,x):return dict(dy=y,dx=x)
def rat(n,d=1):
 v=Fraction(n,d);return dict(numerator=str(v.numerator),denominator=str(v.denominator))
def morph(grid,offsets,operation):
 u=coords(grid);s=mask(grid);k=[(r["dy"],r["dx"]) for r in offsets]
 def dil(s):return u.intersection(set.union(*(shift(s,y,x) for y,x in k)))
 def ero(s):return u.intersection(set.intersection(*(shift(s,-y,-x) for y,x in k)))
 v={"dilate":lambda:dil(s),"erode":lambda:ero(s),"open":lambda:dil(ero(s)),"close":lambda:ero(dil(s))}[operation]()
 return matrix(grid,lambda y,x:(y,x) in v)
def fill(grid,background_connectivity,max_area):
 universe=coords(grid);s=mask(grid);todo=universe-s;holes=[];added=set()
 # Direct fixed-point growth over complement sets, independent of queue order.
 dirs=[(y,x) for y,x in product([-1,0,1],repeat=2) if (y or x) and (background_connectivity==8 or abs(y)+abs(x)==1)]
 while todo:
  p=min(todo);c={p}
  while True:
   nxt=c|set.union(*(shift(c,y,x)&todo for y,x in dirs))
   if nxt==c:break
   c=nxt
  todo-=c
  if any(y in (0,len(grid)-1) or x in (0,len(grid[0])-1) for y,x in c):continue
  yes=len(c)<=max_area;holes.append(dict(row=p[0],col=p[1],area=len(c),filled=yes))
  if yes:added|=c
 return dict(grid=matrix(grid,lambda y,x:(y,x) in (s|added)),holes=holes,filled_cells=len(added))
def distance(grid):
 s=mask(grid)
 def v(y,x):
  return min(((y-a)**2+(x-b)**2,a,b) for a,b in s) if s else None
 ds=matrix(grid,lambda y,x:v(y,x))
 return dict(distance_squared=matrix(grid,lambda y,x:None if ds[y][x] is None else ds[y][x][0]),
 nearest=matrix(grid,lambda y,x:None if ds[y][x] is None else dict(row=ds[y][x][1],col=ds[y][x][2])))
def otsu(grid):
 values=[v for r in grid for v in r];keys=sorted(set(values))
 if len(keys)==1:return dict(threshold=None,maximizers=[],between_class_score=None,mask=None)
 scores={}
 for t in keys[:-1]:
  a=[v for v in values if v<=t];b=[v for v in values if v>t]
  scores[t]=len(a)*len(b)*(Fraction(sum(a),len(a))-Fraction(sum(b),len(b)))**2
 score=max(scores.values());wins=[v for v in scores if scores[v]==score];t=wins[0]
 return dict(threshold=t,maximizers=wins,between_class_score=rat(score),mask=matrix(grid,lambda y,x:grid[y][x]>t))
def rect(t,l,b,r):return dict(top=t,left=l,bottom=b,right=r)
def summed(grid,rectangles):
 out=[]
 for i,r in enumerate(rectangles):
  a=[grid[y][x] for y in range(r["top"],r["bottom"]) for x in range(r["left"],r["right"])]
  out.append(dict(ordinal=i,cells=len(a),sum=str(sum(a)),sum_squares=str(sum(v*v for v in a))))
 return out
def adjacency(grid):
 u=coords(grid);counts=Counter(v for row in grid for v in row);boundary=Counter();edges=Counter()
 for y,x in u:
  v=grid[y][x]
  for p in [(y+1,x),(y-1,x),(y,x+1),(y,x-1)]:
   if p not in u:boundary[v]+=1
   elif (y,x)<p:
    a,b=sorted([v,grid[p[0]][p[1]]])
    if a!=b:edges[a,b]+=1
 return dict(labels=[dict(label=v,cells=counts[v],outer_edges=boundary[v]) for v in sorted(counts)],
  adjacencies=[dict(left=a,right=b,shared_edges=n) for (a,b),n in sorted(edges.items())])
def contours(grid):
 # Construct a directed unit boundary by canceling shared edges of clockwise
 # unit squares, rather than testing four neighboring pixels.
 edges=set()
 for y,x in mask(grid):
  square=[(y,x),(y,x+1),(y+1,x+1),(y+1,x)]
  for a,b in zip(square,square[1:]+square[:1]):
   if (b,a) in edges:edges.remove((b,a))
   else:edges.add((a,b))
 def vector(e):return (e[1][0]-e[0][0],e[1][1]-e[0][1])
 def order(e):return e[0],[(0,1),(1,0),(0,-1),(-1,0)].index(vector(e))
 def turn(a,b):
  dy,dx=vector(a);ey,ex=vector(b);cross=dx*ey-dy*ex;dot=dx*ex+dy*ey
  return 0 if cross>0 else 1 if dot>0 else 2 if cross<0 else 3
 todo=set(edges);out=[]
 while todo:
  first=min(todo,key=order);e=first;points=[];area=0
  while True:
   assert e in todo;todo.remove(e);a,b=e;points.append(dict(row=a[0],col=a[1]));area+=a[1]*b[0]-b[1]*a[0]
   e=min((f for f in edges if f[0]==b),key=lambda f:turn(e,f))
   if e==first:break
  out.append(dict(vertices=points,perimeter=len(points),signed_area_twice=area))
 assert sum(r["perimeter"] for r in out)==len(edges)
 assert sum(r["signed_area_twice"] for r in out)==2*len(mask(grid))
 return out
def convolve(grid,kernel,anchor_row,anchor_col):
 # Scatter each input sample into in-bounds output coordinates.
 u=coords(grid);v=Counter()
 for y,x in u:
  for ky,kx in coords(kernel):
   p=(y+ky-anchor_row,x+kx-anchor_col)
   if p in u:v[p]+=grid[y][x]*kernel[ky][kx]
 return matrix(grid,lambda y,x:str(v[y,x]))
def thin(grid):
 s=mask(grid);initial=len(s);rounds=0;around=[(-1,0),(-1,1),(0,1),(1,1),(1,0),(1,-1),(0,-1),(-1,-1)]
 while True:
  old=len(s)
  for phase in (0,1):
   rm=set()
   for y,x in s:
    present={i for i,(a,b) in enumerate(around) if (y+a,x+b) in s}
    transitions=sum((i+1)%8 in present for i in range(8) if i not in present)
    forbidden=({0,2,4},{2,4,6}) if phase==0 else ({0,2,6},{0,4,6})
    if 2<=len(present)<=6 and transitions==1 and not any(k<=present for k in forbidden):rm.add((y,x))
   s-=rm
  rounds+=1
  if len(s)==old:break
 assert rounds<=initial+1
 return dict(grid=matrix(grid,lambda y,x:(y,x) in s),deleted_cells=initial-len(s),rounds=rounds,converged=True)
def align(reference,moving,shifts):
 a,b=mask(reference),mask(moving);pairs=[]
 for s in shifts:
  t=shift(b,s["dy"],s["dx"]);pairs.append((len(a&t),len(a|t)))
 m=max(v[0] for v in pairs);ties=[i for i,v in enumerate(pairs) if v[0]==m];i=ties[0];n,u=pairs[i]
 return dict(ordinal=i,**shifts[i],intersection=n,union=u,iou=rat(n,u) if u else None,tied_ordinals=ties)
oracles=[morph,fill,distance,otsu,summed,adjacency,contours,convolve,thin,align]
gray=[[9 if y in range(1,6) and x in range(1,6) and (y in (1,5) or x in (1,5)) else 0 for x in range(7)] for y in range(7)]
threshold=otsu(gray);morphed=morph(threshold["mask"],[off(0,0),off(1,0)],"dilate")
filled=fill(morphed,4,16)
sample=[dict(grid=threshold["mask"],offsets=[off(0,0),off(1,0)],operation="dilate"),
 dict(grid=morphed,background_connectivity=4,max_area=16),dict(grid=filled["grid"]),dict(grid=gray),
 dict(grid=gray,rectangles=[rect(0,0,7,7),rect(1,1,6,6)]),dict(grid=gray),dict(grid=filled["grid"]),
 dict(grid=gray,kernel=[[1,0,-1]],anchor_row=0,anchor_col=1),dict(grid=filled["grid"]),
 dict(reference=threshold["mask"],moving=filled["grid"],shifts=[off(0,0),off(-1,0),off(1,0)])]
def strict(a,b):
 assert type(a) is type(b),(a,b)
 if isinstance(b,dict):
  assert a.keys()==b.keys(),(a,b)
  for k in b:strict(a[k],b[k])
 elif isinstance(b,list):
  assert len(a)==len(b),(a,b)
  for x,y in zip(a,b):strict(x,y)
 else:assert a==b,(a,b)
def bundle():
 inputs={};data={};steps=[];lines=[];outs={};expected={}
 def add(ident,op,bindings):
  steps.append(dict(id=ident,use=op+"@1.0.0",**{"with":{k:dict(ref=v) if isinstance(v,str) and (v.startswith("steps.") or v.startswith("inputs.")) else dict(value=v) for k,v in bindings.items()}}))
  def argument(v):return "$"+v if isinstance(v,str) and (v.startswith("steps.") or v.startswith("inputs.")) else json.dumps(v,ensure_ascii=False)
  lines.append("let "+ident+" = "+op+"@1.0.0("+", ".join(k+" = "+argument(v) for k,v in bindings.items())+");")
  outs[ident]=dict(ref="steps."+ident)
 # Threshold -> explicit array extraction -> morphology -> holes -> explicit
 # extraction -> geometry/thinning/alignment consumers, with parallel stats.
 order=[3,0,1,2,4,5,6,7,8,9]
 for i in order:
  ident,op,ps,ss=ids[i],ops[i],ports[i],sample[i];bindings={}
  for k,typ in ps.items():
   if k=="grid":
    if i==0:bindings[k]="steps.threshold_mask";continue
    if i==1:bindings[k]="steps.morph";continue
    if i in (2,6,8):bindings[k]="steps.filled_mask";continue
    if i in (3,4,5,7):name="gray"
    else:name=ident+"_"+k
   elif i==9 and k=="reference":bindings[k]="steps.threshold_mask";continue
   elif i==9 and k=="moving":bindings[k]="steps.filled_mask";continue
   else:name=ident+"_"+k
   inputs[name]=typ;data[name]=ss[k];bindings[k]="inputs."+name
  add(ident,op,bindings);expected[ident]=oracles[i](**ss)
  if i==3 or i==1:
   name="threshold_mask" if i==3 else "filled_mask";field="mask" if i==3 else "grid"
   add(name,"object.get_array",dict(object="steps."+ident,field=field));expected[name]=expected[ident][field]
 text="loom 1;\nformula raster_mask54;\n"+"".join(f"input {k}: {v};\n" for k,v in inputs.items())+"\n".join(lines)+"\n"+"".join(f"output {k} = $steps.{k};\n" for k in outs)
 return dict(schema=1,name="raster_mask54",inputs=inputs,steps=steps,outputs=outs),text,data,expected
def main():
 cli=Path(sys.argv[1]).resolve(strict=True);rng=random.Random(542020);count=refused=0
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);j=p/"f.json";t=p/"f.loom";q=p/"input.json"
  def run(i,inp,reject=False,expected=None):
   nonlocal count,refused
   op=ops[i]+"@1.0.0";ps=ports[i]
   j.write_text(json.dumps(dict(schema=1,name="probe",inputs=ps,steps=[dict(id="r",use=op,**{"with":{k:dict(ref="inputs."+k) for k in ps}})],outputs=dict(report=dict(ref="steps.r")))))
   t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ps.items())+"let r = "+op+"("+",".join(k+"=$inputs."+k for k in ps)+");\noutput report=$steps.r;\n")
   q.write_text(json.dumps(inp))
   rs=[subprocess.run([cli,cmd,f,"--input",q],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for cmd,f in (("run",j),("run-text",t))]
   if reject:
    assert all(r.returncode==1 and not r.stdout.strip() for r in rs),(i,inp,[(r.returncode,r.stderr,r.stdout) for r in rs]);refused+=1;return
   assert all(r.returncode==0 and not r.stderr for r in rs),(i,inp,[r.stderr for r in rs]);assert rs[0].stdout==rs[1].stdout
   got=json.loads(rs[0].stdout)["report"];strict(got,oracles[i](**inp) if expected is None else expected);count+=1;return got
  for i,s in enumerate(sample):run(i,s)
  for code in range(512):
   g=[[bool(code&(1<<(3*y+x))) for x in range(3)] for y in range(3)]
   contours(g)
   if code in (0,1,10,16,17,21,68,85,170,257,341,495,511):run(6,dict(grid=g))
  for trial in range(12):
   h,w=rng.randrange(1,6),rng.randrange(1,6)
   g=[[rng.choice([True,False]) for _ in range(w)] for _ in range(h)]
   v=[[rng.randrange(-5,6) for _ in range(w)] for _ in range(h)]
   offsets=[off(0,0),off(-1,0),off(0,1)]
   shiftset=[off(y,x) for y,x in [(0,0),(-1,1),(2,-1),(1,0)]]
   kernel=[[rng.randrange(-3,4) for _ in range(3)] for _ in range(2)]
   args=[dict(grid=g,offsets=offsets,operation=["dilate","erode","open","close"][trial%4]),
    dict(grid=g,background_connectivity=4 if trial%2 else 8,max_area=trial%5),
    dict(grid=g),dict(grid=v),dict(grid=v,rectangles=[rect(0,0,h,w),rect(h-1,w-1,h,w)]),
    dict(grid=v),dict(grid=g),dict(grid=v,kernel=kernel,anchor_row=trial%2,anchor_col=trial%3),
    dict(grid=g),dict(reference=g,moving=matrix(g,lambda y,x:not g[y][x]),shifts=shiftset)]
   for i,s in enumerate(args):run(i,s)
  lo,hi=-(2**63),2**63-1
  g=[[lo,hi],[hi,lo]]
  for i,s in [(3,dict(grid=g)),(4,dict(grid=g,rectangles=[rect(0,0,2,2),rect(1,1,2,2)])),
   (5,dict(grid=g)),(7,dict(grid=g,kernel=[[lo,hi],[hi,lo]],anchor_row=1,anchor_col=1)),
   (9,dict(reference=[[False]],moving=[[False]],shifts=[off(0,0),off(1,1)])),
   (2,dict(grid=[[False]*64 for _ in range(64)])),(3,dict(grid=[[lo]])),
   (3,dict(grid=[[0,1,2]])),(1,dict(grid=[[False,True,True],[True,False,True],[True,True,True]],background_connectivity=8,max_area=1)),
   (1,dict(grid=[[False,True,True],[True,False,True],[True,True,True]],background_connectivity=4,max_area=1)),
   (9,dict(reference=[[True]],moving=[[True,True]],shifts=[off(0,0),off(0,-1),off(64,64)]))]:run(i,s)
  # Maximum contour-output support: closed-form 2048 clockwise unit squares.
  g=[[((y+x)%2)==0 for x in range(64)] for y in range(64)]
  expected=[dict(vertices=[dict(row=a,col=b) for a,b in [(y,x),(y,x+1),(y+1,x+1),(y+1,x)]],
                 perimeter=4,signed_area_twice=2) for y in range(64) for x in range(64) if g[y][x]]
  assert len(expected)==2048 and len(json.dumps(expected).encode())<2**20
  run(6,dict(grid=g),expected=expected)
  bad=[(0,dict(sample[0],offsets=[off(0,1)])),(0,dict(sample[0],operation="unknown")),
       (0,dict(sample[0],offsets=[off(0,0),off(0,0)])),(0,dict(sample[0],offsets=[off(0,0),off(17,0)])),
       (1,dict(sample[1],background_connectivity=5)),(1,dict(sample[1],max_area=4097)),
       (2,dict(grid=[[1]])),(2,dict(grid=[[True],[True,False]])),(2,dict(grid=[[False]*65])),
       (3,dict(grid=[[True]])),(3,dict(grid=[[0.5]])),(4,dict(grid=[[1]],rectangles=[rect(0,0,0,1)])),
       (4,dict(grid=[[1]],rectangles=[rect(0,0,1,2)])),(4,dict(grid=[[1]],rectangles=[dict(rect(0,0,1,1),extra=0)])),
       (5,dict(grid=[])),(6,dict(grid=[[]])),(7,dict(grid=[[1]],kernel=[[1]],anchor_row=-1,anchor_col=0)),
       (7,dict(grid=[[1]],kernel=[[1]*10],anchor_row=0,anchor_col=0)),(8,dict(grid=[[False],["true"]])),
       (9,dict(reference=[[True]],moving=[[True]],shifts=[])),
       (9,dict(reference=[[True]],moving=[[True]],shifts=[off(0,0),off(0,0)])),
       (9,dict(reference=[[True]],moving=[[True]],shifts=[off(65,0)]))]
  for i,s in bad:run(i,s,True)
  here=Path(__file__).parent;jj,tt,dd,ee=bundle()
  strict(json.loads((here/"formula.json").read_text()),jj);assert (here/"formula.loom").read_text()==tt
  strict(json.loads((here/"input.json").read_text()),dd);strict(json.loads((here/"expected.json").read_text()),ee)
  rs=[subprocess.run([cli,cmd,here/f,"--input",here/"input.json"],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for cmd,f in (("run","formula.json"),("run-text","formula.loom"))]
  assert all(r.returncode==0 and not r.stderr for r in rs) and rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout),ee)
 print(f"{count} positive oracle cases, {refused} whole refusals, both DSL; 512 contour oracle conservation checks; composed 12-step raster mask lab")
if __name__=="__main__":main()
