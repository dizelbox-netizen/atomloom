"""Independent exact scientific numerical raster references; no images/audio."""
import itertools as it,json,random,subprocess,sys,tempfile
from fractions import Fraction as F
from pathlib import Path
OPS=["image.resample_pixel_area_average_exact_int","image.integer_cdf53_lifting_grid_int","image.discrete_radon_line_sums_int","image.signed_squared_template_correlation_int","image.grayscale_geodesic_reconstruction_int","image.seeded_minimax_topographic_flood_int","image.gray_level_cooccurrence_texture_int","image.sauvola_dark_threshold_exact_int","image.local_structure_tensor_harris_int","image.superlevel_component_persistence_int","image.label_region_geometric_moments_int"]
PORTS=[dict(grid="array",rows="int64",columns="int64"),dict(grid="array",inverse="bool"),dict(grid="array",dx="int64",dy="int64"),dict(grid="array",template="array"),dict(marker="array",mask="array",mode="string",connectivity="int64"),dict(grid="array",seeds="records",connectivity="int64"),dict(grid="array",levels="int64",dx="int64",dy="int64"),dict(grid="array",radius="int64",k_numerator="int64",k_denominator="int64",dynamic_range="int64"),dict(grid="array",radius="int64",k_numerator="int64",k_denominator="int64"),dict(grid="array",connectivity="int64"),dict(grid="array",background="int64")]
def dims(g):return len(g),len(g[0])
def coords(g):return list(it.product(range(len(g)),range(len(g[0]))))
def matrix(h,w,f):return [[f(y,x) for x in range(w)] for y in range(h)]
def neigh(g,p,c):
 h,w=dims(g);y,x=p
 return [(j,k) for j in range(max(0,y-1),min(h,y+2)) for k in range(max(0,x-1),min(w,x+2)) if (j,k)!=p and (c==8 or j==y or k==x)]
def area(grid,rows,columns):
 h,w=dims(grid)
 def avg(y,x):
  a,b=F(y*h,rows),F((y+1)*h,rows);c,d=F(x*w,columns),F((x+1)*w,columns)
  def overlap(p,q,i):return max(F(0),min(q,i+1)-max(p,i))
  return sum(grid[i][j]*overlap(a,b,i)*overlap(c,d,j) for i,j in coords(grid))/((b-a)*(d-c))
 vals=matrix(rows,columns,avg);assert sum(map(sum,vals))*F(h*w,rows*columns)==sum(map(sum,grid))
 return dict(samples=[[str(x) for x in row] for row in vals])
def lift(a,inverse):
 if len(a)<=1:return list(a)
 n=(len(a)+1)//2
 if not inverse:
  ev=a[::2];odd=a[1::2];right=ev[1:]+ev[-1:];hi=[v-(x+y)//2 for v,x,y in zip(odd,ev,right)]
  l=hi[:1]+hi;r=hi+hi[-1:];lo=[v+(x+y+2)//4 for v,x,y in zip(ev,l,r)]
  return lo+hi
 lo,hi=a[:n],a[n:];l=hi[:1]+hi;r=hi+hi[-1:];ev=[v-(x+y+2)//4 for v,x,y in zip(lo,l,r)];right=ev[1:]+ev[-1:];odd=[v+(x+y)//2 for v,x,y in zip(hi,ev,right)]
 return [ev[i//2] if i%2==0 else odd[i//2] for i in range(len(a))]
def wave(grid,inverse):
 h,w=dims(grid)
 row=lambda x:[lift(list(r),inverse) for r in x]
 trans=lambda x:[list(r) for r in zip(*x)]
 g= row(trans(row(trans(grid)))) if inverse else trans(row(trans(row(grid))))
 return dict(grid=g,low_rows=(h+1)//2,low_columns=(w+1)//2)
def radon(grid,dx,dy):
 bins={}
 for y,x in coords(grid):bins.setdefault(dx*y-dy*x,[]).append(grid[y][x])
 return dict(bins=[dict(offset=k,count=len(v),sum=str(sum(v))) for k,v in sorted(bins.items())])
def ncc(grid,template):
 h,w=dims(grid);a,b=dims(template);t=sum(template,[]);mt=F(sum(t),len(t));vt=sum((v-mt)**2 for v in t)
 def score(y,x):
  q=[grid[y+i][x+j] for i,j in coords(template)];m=F(sum(q),len(q));vq=sum((v-m)**2 for v in q);c=sum((u-m)*(v-mt) for u,v in zip(q,t))
  if not vq:return None
  return (1 if c>=0 else -1)*c*c/(vq*vt)
 o=matrix(h-a+1,w-b+1,score);p=[(o[y][x],-y,-x) for y,x in coords(o) if o[y][x] is not None];best=None
 if p:s,y,x=max(p);best=dict(row=-y,column=-x,signed_squared=str(s))
 return dict(scores=[[None if x is None else str(x) for x in row] for row in o],best=best)
def reconstruct(marker,mask,mode,connectivity):
 g=[list(r) for r in marker];h,w=dims(g)
 while True:
  nxt=matrix(h,w,lambda y,x:min(mask[y][x],max([g[y][x]]+[g[i][j] for i,j in neigh(g,(y,x),connectivity)])) if mode=="dilation" else max(mask[y][x],min([g[y][x]]+[g[i][j] for i,j in neigh(g,(y,x),connectivity)])))
  if nxt==g:return dict(grid=g)
  g=nxt
def components(grid,threshold,connectivity):
 active={p for p in coords(grid) if grid[p[0]][p[1]]>=threshold};out=[]
 while active:
  p=min(active);active.remove(p);seen={p};todo=[p]
  while todo:
   for q in neigh(grid,todo.pop(),connectivity):
    if q in active:active.remove(q);seen.add(q);todo.append(q)
  out.append(seen)
 return out
def flood(grid,seeds,connectivity):
 # Threshold sublevel connectivity, not priority-queue paths. First level connecting to each label.
 h,w=dims(grid);labels=sorted({s["label"] for s in seeds});values=sorted(set(sum(grid,[])));cost={}
 neg=[[-x for x in row] for row in grid]
 for level in values:
  for c in components(neg,-level,connectivity):
   ls={s["label"] for s in seeds if (s["row"],s["column"]) in c}
   for p in c:
    for l in ls:cost.setdefault((p,l),level)
 def scores(y,x):return [(cost[((y,x),l)],l) for l in labels]
 def pick(y,x):return min(scores(y,x))[1]
 def low(y,x):return min(v for v,l in scores(y,x))
 def ties(y,x):return sum(v==low(y,x) for v,l in scores(y,x))
 return dict(labels=matrix(h,w,pick),costs=matrix(h,w,low),tie_counts=matrix(h,w,ties))
def glcm(grid,levels,dx,dy):
 h,w=dims(grid);counts={}
 for y,x in coords(grid):
  a,b=y+dy,x+dx
  if 0<=a<h and 0<=b<w:
   k=(grid[y][x],grid[a][b]);counts[k]=counts.get(k,0)+1
 n=sum(counts.values());out=[dict(first=a,second=b,count=v) for (a,b),v in sorted(counts.items())]
 if not n:return dict(pairs=0,counts=[],contrast=None,dissimilarity=None,angular_second_moment=None,homogeneity=None)
 p={k:F(v,n) for k,v in counts.items()}
 return dict(pairs=n,counts=out,contrast=str(sum((a-b)**2*v for (a,b),v in p.items())),dissimilarity=str(sum(abs(a-b)*v for (a,b),v in p.items())),angular_second_moment=str(sum(v*v for v in p.values())),homogeneity=str(sum(v/(1+(a-b)**2) for (a,b),v in p.items())))
def window(g,y,x,r):
 h,w=dims(g);return list(it.product(range(max(0,y-r),min(h,y+r+1)),range(max(0,x-r),min(w,x+r+1))))
def sauvola(grid,radius,k_numerator,k_denominator,dynamic_range):
 h,w=dims(grid);k=F(k_numerator,k_denominator)
 def dark(y,x):
  vals=[grid[i][j] for i,j in window(grid,y,x,radius)];m=F(sum(vals),len(vals));v=sum((x-m)**2 for x in vals)/len(vals);delta=grid[y][x]-m*(1-k);scale=m*k/dynamic_range
  return delta<=0 or delta*delta<=scale*scale*v
 return dict(dark=matrix(h,w,dark))
def harris(grid,radius,k_numerator,k_denominator):
 h,w=dims(grid);k=F(k_numerator,k_denominator)
 def grad(y,x):return grid[y][min(w-1,x+1)]-grid[y][max(0,x-1)],grid[min(h-1,y+1)][x]-grid[max(0,y-1)][x]
 def tensor(y,x):
  q=[grad(i,j) for i,j in window(grid,y,x,radius)];a=sum(x*x for x,y in q);b=sum(y*y for x,y in q);c=sum(x*y for x,y in q)
  return dict(xx=str(a),yy=str(b),xy=str(c),response=str(a*b-c*c-k*(a+b)**2))
 return dict(tensor=matrix(h,w,tensor))
def persistence(grid,connectivity):
 # Explicit component overlap across simultaneous thresholds, elder ordering.
 previous=[];intervals=[]
 for level in sorted(set(sum(grid,[])),reverse=True):
  nxt=[]
  for c in components(grid,level,connectivity):
   ancestors=[j for old,j in previous if old&c]
   if not ancestors:
    y,x=min(c);j=len(intervals);intervals.append(dict(row=y,column=x,birth=level,death=None,persistence=None))
   else:
    j=min(ancestors,key=lambda i:(-intervals[i]["birth"],intervals[i]["row"],intervals[i]["column"]))
    for i in ancestors:
     if i!=j:intervals[i]["death"]=level;intervals[i]["persistence"]=str(intervals[i]["birth"]-level)
   nxt.append((c,j))
  previous=nxt
 return dict(intervals=sorted(intervals,key=lambda v:(-v["birth"],v["row"],v["column"])))
def region(grid,background):
 h,w=dims(grid);labels=sorted(set(sum(grid,[]))-{background});out=[]
 for k in labels:
  p=[(y,x) for y,x in coords(grid) if grid[y][x]==k];n=len(p);ys,xs=zip(*p);Y=F(sum(ys),n);X=F(sum(xs),n)
  # Four sides per pixel minus two per same-label undirected shared edge.
  shared=sum(abs(y-a)+abs(x-b)==1 for (y,x),(a,b) in it.combinations(p,2));per=4*n-2*shared
  out.append(dict(label=k,area=n,perimeter=per,min_row=min(ys),min_column=min(xs),end_row=max(ys)+1,end_column=max(xs)+1,centroid_row=str(Y),centroid_column=str(X),variance_row=str(sum((y-Y)**2 for y in ys)/n),variance_column=str(sum((x-X)**2 for x in xs)/n),covariance=str(sum((y-Y)*(x-X) for y,x in p)/n)))
 return dict(regions=out)
REF=[area,wave,radon,ncc,reconstruct,flood,glcm,sauvola,harris,persistence,region]
G=[[1,2,3],[4,5,6],[7,8,9]]
S=[dict(grid=G,rows=2,columns=2),dict(grid=G,inverse=False),dict(grid=G,dx=1,dy=-1),dict(grid=G,template=[[1,2],[4,5]]),dict(marker=[[3,0,0]],mask=[[3,1,3]],mode="dilation",connectivity=4),dict(grid=[[0,2,0],[1,3,1]],seeds=[dict(row=0,column=0,label=1),dict(row=0,column=2,label=2)],connectivity=4),dict(grid=[[0,1,0],[1,0,1]],levels=2,dx=1,dy=0),dict(grid=G,radius=1,k_numerator=1,k_denominator=2,dynamic_range=4),dict(grid=G,radius=1,k_numerator=1,k_denominator=25),dict(grid=[[3,1,3],[2,2,2]],connectivity=4),dict(grid=[[1,1,0],[0,1,2]],background=0)]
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
 ports={};data={};steps=[];lines=[];outputs={};want={}
 for i,(op,p,d) in enumerate(zip(OPS,PORTS,S)):
  name="r"+str(i);args={}
  for k,kind in p.items():
   key=f"i{i}_{k}";ports[key]=kind;data[key]=d[k];args[k]=dict(ref="inputs."+key)
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":args}));lines.append("let "+name+"="+op+"@1.0.0("+",".join(k+"=$"+v["ref"] for k,v in args.items())+");");outputs[name]=dict(ref="steps."+name);want[name]=REF[i](**d)
  if i==1:
   steps.extend([dict(id="coefficients",use="object.get_array@1.0.0",**{"with":dict(object=dict(ref="steps.r1"),field=dict(value="grid"))}),dict(id="recovered",use=op+"@1.0.0",**{"with":dict(grid=dict(ref="steps.coefficients"),inverse=dict(value=True))})])
   lines.extend(['let coefficients=object.get_array@1.0.0(object=$steps.r1,field="grid");',f'let recovered={op}@1.0.0(grid=$steps.coefficients,inverse=true);']);outputs["recovered"]=dict(ref="steps.recovered");want["recovered"]=wave(want[name]["grid"],True)
 return dict(schema=1,name="raster75",inputs=ports,steps=steps,outputs=outputs),"loom 1;\nformula raster75;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+"\n".join(lines)+"\n"+"".join(f"output {k}=$steps.{k};\n" for k in outputs),data,want
def main():
 only=sys.argv[1]=="--oracle-only";cli=sys.argv[1];rng=random.Random(75);good=bad=0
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
  for m,vals in enumerate(it.product([-2,3],repeat=6)):
   g=[list(vals[:3]),list(vals[3:])];f=wave(g,False);assert wave(f["grid"],True)["grid"]==g
   if m%4==0:
    run(1,dict(grid=g,inverse=False));run(1,dict(grid=f["grid"],inverse=True));run(0,dict(grid=g,rows=3,columns=2))
  for m,z in enumerate(it.product(range(3),repeat=4)):
   a=[[int(x==2) for x in z[:2]],[int(x==2) for x in z[2:]]];b=[[int(x>0) for x in z[:2]],[int(x>0) for x in z[2:]]];reconstruct(a,b,"dilation",4)
   if m%4==0:run(4,dict(marker=a,mask=b,mode="dilation",connectivity=4));run(4,dict(marker=b,mask=a,mode="erosion",connectivity=8))
  for m,z in enumerate(it.product(range(3),repeat=4)):
   g=[list(z[:2]),list(z[2:])];persistence(g,4)
   if m%4==0:
    run(9,dict(grid=g,connectivity=4));run(5,dict(grid=g,seeds=[dict(row=0,column=0,label=2),dict(row=1,column=1,label=1)],connectivity=4))
  for _ in range(16):
   h,w=rng.randint(1,5),rng.randint(1,5);g=matrix(h,w,lambda y,x:rng.randrange(5));run(0,dict(grid=g,rows=rng.randint(1,6),columns=rng.randint(1,6)));run(2,dict(grid=g,dx=rng.choice([-1,1]),dy=rng.randint(-2,2)))
   run(6,dict(grid=g,levels=5,dx=rng.choice([-1,1]),dy=rng.randint(-2,2)));run(7,dict(grid=g,radius=rng.randrange(3),k_numerator=1,k_denominator=2,dynamic_range=3));run(8,dict(grid=g,radius=rng.randrange(3),k_numerator=1,k_denominator=5));run(10,dict(grid=g,background=0))
   if w>=2:run(3,dict(grid=g,template=[[0,1]]))
  run(0,dict(grid=[[-2**63,2**63-1]],rows=1,columns=1));run(9,dict(grid=[[2**63-1,-2**63,2**63-1]],connectivity=4));run(7,dict(grid=[[0,2**63-1]],radius=1,k_numerator=2**63-2,k_denominator=2**63-1,dynamic_range=2**63-1));run(8,dict(grid=[[-2**63,2**63-1]],radius=1,k_numerator=1,k_denominator=2));run(3,dict(grid=[[1,1,1]],template=[[0,1]]))
  for i,d in [(0,dict(grid=[[1],[1,2]],rows=1,columns=1)),(1,dict(grid=[[-2**63,2**63-1]],inverse=False)),(2,dict(grid=G,dx=2,dy=2)),(3,dict(grid=G,template=[[1,1]])),(4,dict(marker=[[1]],mask=[[0]],mode="dilation",connectivity=4)),(5,dict(grid=G,seeds=[],connectivity=4)),(6,dict(grid=G,levels=2,dx=1,dy=0)),(7,dict(grid=[[-1]],radius=0,k_numerator=1,k_denominator=2,dynamic_range=1)),(8,dict(grid=G,radius=9,k_numerator=1,k_denominator=2)),(9,dict(grid=G,connectivity=6)),(10,dict(grid=[],background=0))]:run(i,d,True)
  here=Path(__file__).parent;j,t,d,e=bundle();strict(json.loads((here/"formula.json").read_text()),j);assert (here/"formula.loom").read_text()==t;strict(json.loads((here/"input.json").read_text()),d);strict(json.loads((here/"expected.json").read_text()),e)
  if only:print(f"{good} planned positive references;64 signed lifting roundtrips,81 reconstruction and81 persistence model grids; exact 13-step fixture; no native");return
  rs=[subprocess.run([cli,cmd,here/f,"--input",here/"input.json"],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,f in [("run","formula.json"),("run-text","formula.loom")]]
  assert all(x.returncode==0 and not x.stderr for x in rs) and rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout),e)
 print(f"{good} positive, {bad} whole refusals both DSL; 13-step numeric-raster lab")
if __name__=="__main__":main()
