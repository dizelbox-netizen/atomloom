"""Independent exact finite synthetic terrain, drainage and stage model references."""
import itertools,json,sys,tempfile,subprocess,random
from fractions import Fraction as F
from pathlib import Path
P=Path(__file__).parent
OPS=[
("d8","geo.strict_d8_downhill_receivers_int",dict(grid="array"),"t133D8"),
("accumulate","geo.fractional_drainage_source_accumulation_int",dict(nodes="records",source_mass="array"),"t133Accumulate"),
("orders","geo.single_receiver_stream_orders_int",dict(receivers="array"),"t133Orders"),
("segments","geo.contract_single_receiver_stream_segments_int",dict(receivers="array"),"t133Segments"),
("contour","geo.exact_triangular_surface_contour_int",dict(vertices="array",faces="array",level="int64"),"t133Contour"),
("stage","geo.piecewise_affine_terrain_stage_storage_int",dict(vertices="array",faces="array",levels="array"),"t133Stage"),
("arrival","geo.finite_fractional_drainage_arrival_distribution_int",dict(nodes="records",events="records",horizon="int64"),"t133Arrival"),
("runoff","geo.declared_cumulative_curve_runoff_trace_int",dict(rainfall="array",retention="int64",initial_abstraction="int64"),"t133Runoff"),
("horizon","geo.sampled_profile_line_of_sight_envelope_int",dict(profile="records",observer_height="int64"),"t133Horizon"),
("routes","geo.pareto_simple_grid_distance_ascent_routes_int",dict(grid="array",source="int64",target="int64"),"t133Routes"),
("interval","geo.interval_d8_receiver_possibility_witnesses_int",dict(grid="array"),"t133Interval")]
def exact(a,b):
 assert type(a) is type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:exact(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):exact(x,y)
 else:assert a==b,(a,b)
def flat(g):return sum(g,[])
def neighbors(i,h,w,diag=True):
 r,c=divmod(i,w);return [j for j in range(h*w) if j!=i and max(abs(j//w-r),abs(j%w-c))==1 and (diag or abs(j//w-r)+abs(j%w-c)==1)]
def choose(z,i,h,w):
 r,c=divmod(i,w);opts=[(F((z[i]-z[j])**2,(j//w-r)**2+(j%w-c)**2),j) for j in neighbors(i,h,w) if z[j] is not None and z[j]<z[i]]
 if not opts:return None,F(0)
 v,j=min(opts,key=lambda a:(-a[0],a[1]));return j,v
def d8(d):
 g=d["grid"];h,w=len(g),len(g[0]);z=flat(g);rows=[]
 for i,x in enumerate(z):
  if x is None:rows.append(dict(cell=i,status="missing",receiver=None,slope_squared=None))
  else:
   j,v=choose(z,i,h,w);rows.append(dict(cell=i,status="downhill" if j is not None else "sink_or_flat",receiver=j,slope_squared=str(v)))
 return dict(height=h,width=w,cells=rows)
def accumulate(d):
 ns=d["nodes"];M=d["source_mass"];v=[[F(0) for x in ns] for y in ns]
 def visit(i,j,w):
  v[i][j]+=w;es=ns[i]["edges"];z=sum(x["weight"] for x in es)
  for x in es:visit(x["to"],j,w*F(x["weight"],z))
 for j,w in enumerate(M):visit(j,j,F(w))
 return dict(accumulation=[str(sum(x)) for x in v],sinks=[dict(node=i,mass=str(sum(v[i])),source_contributions=list(map(str,v[i]))) for i,n in enumerate(ns) if not n["edges"]])
def orders(d):
 r=d["receivers"];u=[[i for i,v in enumerate(r) if v==j] for j in range(len(r))]
 def rec(i):
  if not u[i]:return 1,1
  a=[rec(j) for j in u[i]];v=max(x[0] for x in a);return v+int(sum(x[0]==v for x in a)>1),sum(x[1] for x in a)
 a=[rec(i) for i in range(len(r))];return dict(strahler=[x[0] for x in a],shreve=[x[1] for x in a])
def segments(d):
 r=d["receivers"];u=[[i for i,v in enumerate(r) if v==j] for j in range(len(r))];junctions=[i for i,j in enumerate(r) if len(u[i])!=1 or j is None];rows=[]
 # Trace backwards from each terminal junction through degree-one ancestors.
 for j in junctions:
  for i in u[j]:
   p=[j,i]
   while len(u[i])==1:i=u[i][0];p.append(i)
   rows.append({"from":p[-1],"to":j,"path":p[::-1],"edges":len(p)-1})
 return dict(junctions=junctions,isolated=[i for i in junctions if r[i] is None and not u[i]],segments=sorted(rows,key=lambda a:a["from"]))
def contour(d):
 V=d["vertices"];l=d["level"];rows=[]
 for i,f in enumerate(d["faces"]):
  vs=[V[j] for j in f];same=[tuple(map(F,a[:2])) for a in vs if a[2]==l];pts=set(same)
  for a,b in itertools.combinations(vs,2):
   if min(a[2],b[2])<l<max(a[2],b[2]):
    # Solve axis interpolation by weighted endpoints.
    k=F(l-a[2],b[2]-a[2]);pts.add(tuple(F(x)*(1-k)+F(y)*k for x,y in zip(a[:2],b[:2])))
  s="plateau" if len(same)==3 else "level_edge" if len(same)==2 else "segment" if len(pts)==2 else "point" if pts else "none"
  rows.append(dict(face=i,status=s,points=[list(map(str,p)) for p in sorted(pts)]))
 return dict(faces=rows)
def stage(d):
 # Closed-form simplex height-distribution integral (independent of polygon clipping).
 V=d["vertices"];out=[]
 for h in d["levels"]:
  area,vol=F(0),F(0)
  for face in d["faces"]:
   a,b,c=[V[i] for i in face];A=F(abs((b[0]-a[0])*(c[1]-a[1])-(b[1]-a[1])*(c[0]-a[0])),2);lo,mid,hi=sorted(x[2] for x in [a,b,c])
   if h>=hi:area+=A;vol+=A*(h-F(lo+mid+hi,3))
   elif h<lo:continue
   elif h<mid:
    area+=A*F((h-lo)**2,(mid-lo)*(hi-lo));vol+=A*F((h-lo)**3,3*(mid-lo)*(hi-lo))
   else:
    area+=A*(1-F((hi-h)**2,(hi-lo)*(hi-mid)));vol+=A*(h-F(lo+mid+hi,3)+F((hi-h)**3,3*(hi-lo)*(hi-mid)))
  out.append(dict(level=h,sublevel_area=str(area),depth_integral=str(vol)))
 return dict(rows=out)
def arrival(d):
 ns=d["nodes"];out={}
 def route(i,t,q):
  es=ns[i]["edges"]
  if not es:out[i,t]=out.get((i,t),F(0))+q;return
  z=sum(e["weight"] for e in es)
  for e in es:route(e["to"],t+e["travel"],q*F(e["weight"],z))
 for x in d["events"]:route(x["node"],x["time"],F(x["amount"]))
 return dict(input_mass=str(sum(x["amount"] for x in d["events"])),outlet_mass=str(sum(out.values())),arrivals=[dict(sink=i,time=t,mass=str(q)) for (i,t),q in sorted(out.items())])
def runoff(d):
 S,I=d["retention"],d["initial_abstraction"];p=0;q=F(0);rows=[];first=None
 for i,x in enumerate(d["rainfall"]):
  p+=x;v=F(0);z=p-I
  if z>0:
   if first is None:first=i
   v=F(z-S)+F(S*S,z+S)
  inc=v-q;assert 0<=inc<=x and v<=p
  rows.append(dict(rain_increment=x,cumulative_rain=p,runoff_increment=str(inc),cumulative_runoff=str(v),cumulative_nonrunoff=str(p-v)));q=v
 return dict(threshold_crossing=first,rows=rows,total_rain=p,total_runoff=str(q),total_nonrunoff=str(p-q))
def horizon(d):
 a=d["profile"];z=a[0]["elevation"]+d["observer_height"];sl=[F(v["elevation"]-z,v["distance"]) for v in a[1:]];rows=[]
 for i,x in enumerate(sl):
  v=max(sl[:i+1]);wi=sl.index(v)+1;visible=wi==i+1
  rows.append(dict(sample=i+1,slope=str(x),visible=visible,blocking_sample=None if visible else wi,horizon_slope=str(v),horizon_sample=wi))
 return dict(observer_elevation=z,rows=rows)
def routes(d):
 g=d["grid"];h,w=len(g),len(g[0]);z=flat(g);s,t=d["source"],d["target"];opts={}
 if s==t:opts[0,0]=[s]
 else:
  others=[i for i,x in enumerate(z) if x is not None and i not in (s,t)]
  for k in range(len(others)+1):
   for p in itertools.permutations(others,k):
    q=[s,*p,t]
    if all(b in neighbors(a,h,w,False) for a,b in zip(q,q[1:])):
     c=(len(q)-1,sum(max(0,z[b]-z[a]) for a,b in zip(q,q[1:])))
     if c not in opts or q<opts[c]:opts[c]=q
 frontier=[dict(distance=a,ascent=b,path=opts[a,b]) for a,b in sorted(opts) if not any(c<=a and e<=b and (c,e)!=(a,b) for c,e in opts)]
 return dict(found=bool(frontier),frontier=frontier)
def interval(d):
 g=d["grid"];h,w=len(g),len(g[0]);bounds=flat(g);opts=[{} for _ in bounds]
 # Full grid assignments, independent of local-neighborhood search.
 for z in itertools.product(*(range(x[0],x[1]+1) if x is not None else [None] for x in bounds)):
  for i,x in enumerate(z):
   if x is None:continue
   j,_=choose(z,i,h,w);ids=sorted([i]+[k for k in neighbors(i,h,w) if bounds[k] is not None]);opts[i].setdefault(j,[dict(cell=k,elevation=z[k]) for k in ids])
 out=[]
 for i,x in enumerate(bounds):out.append(dict(cell=i,missing=x is None,necessary=x is not None and len(opts[i])==1,possibilities=[dict(receiver=j,local_assignment=opts[i][j]) for j in sorted(opts[i],key=lambda x:-1 if x is None else x)]))
 return dict(height=h,width=w,cells=out)
REF=[d8,accumulate,orders,segments,contour,stage,arrival,runoff,horizon,routes,interval]
def fixture():
 vs=[[0,0,0],[4,0,4],[0,4,2],[4,4,4]];fs=[[0,1,2],[1,3,2]]
 net=[dict(edges=[dict(to=1,weight=1),dict(to=2,weight=2)]),dict(edges=[dict(to=3,weight=1)]),dict(edges=[dict(to=3,weight=1),dict(to=4,weight=1)]),dict(edges=[]),dict(edges=[])]
 timed=[dict(edges=[dict(**a,travel=j+1) for j,a in enumerate(n["edges"])]) for n in net]
 return [
 dict(grid=[[5,4,None],[1,3,0],[2,0,0]]),dict(nodes=net,source_mass=[6,1,0,2,1]),
 dict(receivers=[2,2,4,4,None,None]),dict(receivers=[2,2,4,4,None,None]),
 dict(vertices=vs,faces=fs,level=2),dict(vertices=vs,faces=fs,levels=[-1,0,1,2,3,4,5]),
 dict(nodes=timed,events=[dict(node=0,time=0,amount=6),dict(node=2,time=1,amount=3)],horizon=10),
 dict(rainfall=[0,2,1,2,4,0],retention=5,initial_abstraction=3),
 dict(profile=[dict(distance=0,elevation=2),dict(distance=1,elevation=4),dict(distance=2,elevation=6),dict(distance=3,elevation=9),dict(distance=4,elevation=7)],observer_height=1),
 dict(grid=[[0,6,2],[0,0,2]],source=0,target=2),
 dict(grid=[[[0,1],[0,1]],[[1,2],None]])]
def cases():
 for i,d in enumerate(fixture()):yield i,d
 r=random.Random(133)
 for _ in range(9):
  yield 0,dict(grid=[[r.choice([None,0,1,2,3]) for i in range(3)] for j in range(2)])
  d=fixture()[1];d["source_mass"]=[r.randrange(6) for i in range(5)];d["nodes"][0]["edges"][0]["weight"]=r.randrange(1,5);yield 1,d
  rec=[r.choice([None,*range(i+1,6)]) for i in range(6)];yield 2,dict(receivers=rec);yield 3,dict(receivers=rec)
  d=fixture()[4];d["level"]=r.randrange(-1,6);[v.__setitem__(2,r.randrange(5)) for v in d["vertices"]];yield 4,d
  d=fixture()[5];[v.__setitem__(2,r.randrange(5)) for v in d["vertices"]];yield 5,d
  d=fixture()[6];d["events"][0]["amount"]=r.randrange(1,9);yield 6,d
  yield 7,dict(rainfall=[r.randrange(7) for i in range(5)],retention=r.randrange(6),initial_abstraction=r.randrange(6))
  d=fixture()[8];[x.update(elevation=r.randrange(-4,6)) for x in d["profile"]];yield 8,d
  d=fixture()[9];d["grid"]=[[r.randrange(6) for i in range(3)] for j in range(2)];yield 9,d
  d=fixture()[10];d["grid"]=[[[r.randrange(2),2] for i in range(2)] for j in range(2)];yield 10,d
 yield 5,dict(vertices=[[0,0,1],[2,0,1],[0,2,1]],faces=[[0,1,2]],levels=[0,1,2])
 yield 4,dict(vertices=[[0,0,1],[2,0,1],[0,2,1]],faces=[[0,1,2]],level=1)
 yield 9,dict(grid=[[1,None,3]],source=0,target=2)
 yield 9,dict(grid=[[1]],source=0,target=0)
 yield 7,dict(rainfall=[0,1,2,0],retention=0,initial_abstraction=0)
def refusals():
 for i,d in enumerate(fixture()):
  d[next(iter(d))]=False;yield i,d
 d=fixture()[1];d["nodes"][3]["edges"]=[dict(to=0,weight=1)];yield 1,d
 yield 2,dict(receivers=[1,0])
 d=fixture()[4];d["faces"]=[[0,0,1]];yield 4,d
 d=fixture()[8];d["profile"][2]["distance"]=1;yield 8,d
 d=fixture()[9];d["grid"][0][0]=None;yield 9,d
 d=fixture()[10];d["grid"][0][0]=[2,1];yield 10,d
 d=fixture()[6];d["horizon"]=0;yield 6,d
 d=fixture()[7];d["retention"]=1000001;yield 7,d
 d=fixture()[10];d["grid"][0][0]=[0,5];yield 10,d
def examples():
 inputs={};ports={};steps=[];out={};source="loom 1;\nformula terrain_wave133;\n"
 for (name,op,ps,_),d,f in zip(OPS,fixture(),REF):
  for k,t in ps.items():key=name+"_"+k;inputs[key]=d[k];ports[key]=t;source+=f"input {key}: {t};\n"
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+name+"_"+k) for k in ps}}));out[name]=f(d)
 for name,op,ps,_ in OPS:source+=f"let {name} = {op}@1.0.0("+", ".join(k+"=$inputs."+name+"_"+k for k in ps)+");\n"
 for name,*_ in OPS:source+=f"output {name} = $steps.{name};\n"
 return inputs,dict(schema=1,name="terrain_wave133",inputs=ports,steps=steps,outputs={name:dict(ref="steps."+name) for name,*_ in OPS}),source,out
def main():
 inputs,formula,source,out=examples()
 if sys.argv[1:]==["--write-fixtures"]:
  for k,v in (("input.json",inputs),("formula.json",formula),("expected.json",out)):(P/k).write_text(json.dumps(v,indent=2)+"\n")
  (P/"formula.loom").write_text(source);return
 exact(inputs,json.loads((P/"input.json").read_text()));exact(formula,json.loads((P/"formula.json").read_text()));exact(out,json.loads((P/"expected.json").read_text()));assert source==(P/"formula.loom").read_text()
 tests=[(i,d,REF[i](d)) for i,d in cases()];assert len(tests)==115
 # Exhaustive full 2x2 integer grid inside [0,2] and local possibility witnesses.
 g=[[[0,2],[0,2]],[[0,2],[0,2]]];q=interval(dict(grid=g))
 for a in itertools.product(range(3),repeat=4):
  z=d8(dict(grid=[list(a[:2]),list(a[2:])]))
  for i,r in enumerate(z["cells"]):assert r["receiver"] in [x["receiver"] for x in q["cells"][i]["possibilities"]]
 # Closed-form stage integral: all 27 integer height triples, exact monotone area/depth.
 for a in itertools.product(range(3),repeat=3):
  d=dict(vertices=[[0,0,a[0]],[2,0,a[1]],[0,2,a[2]]],faces=[[0,1,2]],levels=[-1,0,1,2,3]);rows=stage(d)["rows"]
  assert all(F(x["sublevel_area"])<=F(y["sublevel_area"]) and F(x["depth_integral"])<=F(y["depth_integral"]) for x,y in zip(rows,rows[1:]))
  assert F(rows[-1]["sublevel_area"])==2 and F(rows[-1]["depth_integral"])==2*(3-F(sum(a),3))
 print(f"oracle-only {len(tests)} finite positives + bundle +81 receiver and27 triangle-height exhaustive properties; native {len(tests)}/{len(list(refusals()))} planned")
 if sys.argv[1:]==["--oracle-only"]:return
 if len(sys.argv)!=2:raise SystemExit("provide exact native binary")
 exe=str(Path(sys.argv[1]).resolve(strict=True))
 def call(*args):return subprocess.run([exe,*map(str,args)],capture_output=True,timeout=60)
 a=call("run-text",P/"formula.loom","--input",P/"input.json");b=call("run",P/"formula.json","--input",P/"input.json")
 assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout;exact(json.loads(a.stdout),out)
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);i=p/"input.json";j=p/"formula.json";l=p/"formula.loom"
  for ix,d,w,bad in [(x,y,z,False) for x,y,z in tests]+[(x,y,None,True) for x,y in refusals()]:
   name,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name="terrain133_"+name,inputs=ports,steps=[dict(id="result",use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.result")))))
   l.write_text("loom 1; formula terrain133_"+name+"; "+"".join("input "+k+": "+v+"; " for k,v in ports.items())+"let result = "+op+"@1.0.0("+", ".join(k+"=$inputs."+k for k in ports)+"); output result=$steps.result;\n");i.write_text(json.dumps(d))
   a=call("run-text",l,"--input",i);b=call("run",j,"--input",i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print("native dual DSL PASS")
if __name__=="__main__":main()
