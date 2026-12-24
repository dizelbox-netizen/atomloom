"""Independent finite logistics mathematical model references; no real actions."""
import itertools as it,json,random,subprocess,sys,tempfile
from fractions import Fraction as F
from functools import lru_cache
from pathlib import Path
OPS=["optimization.minimum_kerf_cutting_stock_bars_int","optimization.minimum_integral_strip_packing_height_int","optimization.minimum_all_units_supplier_order_cost_int","optimization.minimum_fixed_charge_transport_int","optimization.minimum_pickup_delivery_time_window_tour_int","optimization.discrete_candidate_p_center_int","optimization.maximum_fixed_count_service_coverage_int","optimization.minimum_empirical_newsvendor_cost_int","records.replay_fefo_expiring_stock_int","optimization.minimum_independent_demand_reorder_point_int","optimization.minimum_two_item_joint_replenishment_int"]
PORTS=[dict(stock_length="int64",kerf="int64",pieces="array"),dict(width="int64",height_limit="int64",rectangles="records"),dict(quantity="int64",suppliers="records"),dict(supply="array",demand="array",lanes="array"),dict(travel="array",requests="records",capacity="int64",start="int64",deadline="int64"),dict(distances="array",count="int64"),dict(distances="array",weights="array",radius="int64",count="int64"),dict(scenarios="records",underage="int64",overage="int64",maximum_order="int64"),dict(lots="records",demands="records",horizon="int64"),dict(periods="array",service_numerator="int64",service_denominator="int64"),dict(capacity="array",initial="array",terminal="array",periods="records")]
def cut(stock_length,kerf,pieces):
 # Enumerate unrestricted set partitions by canonical first-use bin.
 best=None;groups=[]
 def visit(i):
  nonlocal best
  if i==len(pieces):
   masks=tuple(sum(1<<j for j in g) for g in groups);key=(len(groups),masks)
   if best is None or key<best[0]:best=(key,[list(g) for g in groups])
   return
  for g in groups:
   if sum(pieces[j] for j in g)+pieces[i]+len(g)*kerf<=stock_length:g.append(i);visit(i+1);g.pop()
  groups.append([i]);visit(i+1);groups.pop()
 visit(0);out=[]
 for g in best[1]:
  used=sum(pieces[j] for j in g)+(len(g)-1)*kerf;out.append(dict(pieces=g,used_length=used,unused_length=stock_length-used))
 return dict(bar_count=len(out),bars=out)
def Rect(w,h,rot=False):return dict(width=w,height=h,rotate=rot)
def strip(width,height_limit,rectangles):
 if not rectangles:return dict(feasible=True,height=0,placements=[])
 for H in range(1,height_limit+1):
  options=[]
  for j,r in enumerate(rectangles):
   o=[]
   for y in range(H):
    for x in range(width):
     for rotate in [False,True]:
      w,h=r["width"],r["height"]
      if rotate:
       if not r["rotate"] or w==h:continue
       w,h=h,w
      if x+w<=width and y+h<=H:o.append((dict(rectangle=j,x=x,y=y,width=w,height=h,rotated=rotate),{(i,k) for i in range(y,y+h) for k in range(x,x+w)}))
   options.append(o)
  for combo in it.product(*options):
   if sum(len(s) for _,s in combo)==len(set().union(*(s for _,s in combo))):return dict(feasible=True,height=H,placements=[p for p,_ in combo])
 return dict(feasible=False,height=None,placements=[])
def Tier(q,p):return dict(minimum=q,price=p)
def Supplier(lo,hi,f,tiers):return dict(minimum=lo,maximum=hi,fixed=f,tiers=tiers)
def supplier(quantity,suppliers):
 options=[[0]+list(range(s["minimum"],s["maximum"]+1)) for s in suppliers]
 def cost(s,q):return 0 if not q else s["fixed"]+q*max((t for t in s["tiers"] if t["minimum"]<=q),key=lambda t:t["minimum"])["price"]
 a=[(sum(cost(s,q) for s,q in zip(suppliers,qs)),qs) for qs in it.product(*options) if sum(qs)==quantity]
 if not a:return dict(feasible=False,cost=None,quantities=[])
 v,q=min(a);return dict(feasible=True,cost=str(v),quantities=list(q))
def Lane(c,u,f):return dict(capacity=c,unit=u,fixed=f)
def transport(supply,demand,lanes):
 # Complete Cartesian row allocations, filter mass conservation.
 opts=[]
 for u,r in zip(supply,lanes):opts.append([q for q in it.product(*(range(x["capacity"]+1) for x in r)) if sum(q)==u])
 best=None
 for rows in it.product(*opts):
  if list(map(sum,zip(*rows)))!=demand:continue
  c=sum(q*l["unit"]+(l["fixed"] if q else 0) for r,ls in zip(rows,lanes) for q,l in zip(r,ls));key=(c,rows)
  if best is None or key<best:best=key
 if best is None:return dict(feasible=False,cost=None,shipments=[])
 return dict(feasible=True,cost=str(best[0]),shipments=[list(r) for r in best[1]])
def Window(a,b,s):return dict(earliest=a,latest=b,service=s)
def tour(travel,requests,capacity,start,deadline):
 best=None;n=len(requests)
 for seq in it.permutations(range(1,2*n+1)):
  if any(seq.index(2*j+1)>seq.index(2*j+2) for j in range(n)):continue
  t=start;load=cost=last=0;vis=[];ok=True
  for node in seq:
   r=requests[(node-1)//2];pick=node%2==1;load+=r["quantity"]*(1 if pick else -1)
   if load>capacity:ok=False;break
   w=r["pickup" if pick else "delivery"];cost+=travel[last][node];t=max(t+travel[last][node],w["earliest"])
   if t>w["latest"]:ok=False;break
   vis.append(dict(node=node,service_start=t,load_after=load));t+=w["service"];last=node
  if not ok:continue
  t+=travel[last][0];cost+=travel[last][0]
  if t<=deadline and (best is None or (cost,seq)<best[:2]):best=(cost,seq,t,vis)
 if best is None:return dict(feasible=False,travel_cost=None,finish=None,route=[],visits=[])
 c,s,t,v=best;return dict(feasible=True,travel_cost=str(c),finish=t,route=[0,*s,0],visits=v)
def nearest(d,ids):return min((d[i],i) for i in ids)
def center(distances,count):
 r,ids=min((max(nearest(d,s)[0] for d in distances),s) for s in it.combinations(range(len(distances[0])),count))
 return dict(radius=r,sites=list(ids),assignment=[nearest(d,ids)[1] for d in distances])
def coverage(distances,weights,radius,count):
 c,ids=min((-sum(w for d,w in zip(distances,weights) if nearest(d,s)[0]<=radius),s) for s in it.combinations(range(len(distances[0])),count))
 a=[nearest(d,ids)[1] if nearest(d,ids)[0]<=radius else None for d in distances];return dict(covered_weight=str(-c),sites=list(ids),assignment=a,covered_demands=[i for i,v in enumerate(a) if v is not None])
def Demand(d,w):return dict(demand=d,weight=w)
def news(scenarios,underage,overage,maximum_order):
 den=sum(x["weight"] for x in scenarios)
 def cost(q):return F(sum(x["weight"]*(underage*max(0,x["demand"]-q)+overage*max(0,q-x["demand"])) for x in scenarios),den)
 q=min(range(maximum_order+1),key=lambda q:(cost(q),q));return dict(quantity=q,expected_cost=str(cost(q)))
def Lot(i,a,e,q):return dict(id=i,arrival=a,expiry=e,quantity=q)
def fefo(lots,demands,horizon):
 left={l["id"]:l["quantity"] for l in lots};cons={k:0 for k in left};out=[]
 for i,d in enumerate(demands):
  rem=d["quantity"];a=[]
  eligible=sorted((l for l in lots if l["arrival"]<=d["time"]<l["expiry"]),key=lambda l:(l["expiry"],l["arrival"],l["id"]))
  for l in eligible:
   k=l["id"];v=min(rem,left[k])
   if v:a.append(dict(lot=k,quantity=v));left[k]-=v;cons[k]+=v;rem-=v
  out.append(dict(demand=i,filled=d["quantity"]-rem,unfilled=rem,allocations=a))
 return dict(demands=out,lots=[dict(lot=k,consumed=cons[k],expired=left[k] if l["expiry"]<=horizon else 0,remaining=0 if l["expiry"]<=horizon else left[k]) for l in sorted(lots,key=lambda l:l["id"]) for k in [l["id"]]])
def reorder(periods,service_numerator,service_denominator):
 # Direct Cartesian weighted scenarios, small reference fixtures.
 p={}
 for c in it.product(*periods):
  d=sum(x["demand"] for x in c);w=__import__("math").prod(x["weight"] for x in c);p[d]=p.get(d,0)+w
 total=sum(p.values());target=F(service_numerator,service_denominator);q=next(q for q in range(max(p)+1) if F(sum(v for k,v in p.items() if k<=q),total)>=target)
 return dict(reorder_point=q,service_probability=str(F(sum(v for k,v in p.items() if k<=q),total)),total_weight=str(total),distribution=[dict(demand=k,weight=str(v)) for k,v in sorted(p.items())])
def Period(d,u,h,f):return dict(demand=d,unit=u,holding=h,fixed=f)
def joint(capacity,initial,terminal,periods):
 # Forward DP over end-stock with lex tie full order vector.
 states={tuple(initial):(0,(),[])}
 for t,p in enumerate(periods):
  nxt={}
  for s,(cost,lex,steps) in states.items():
   for q in it.product(*(range(c-v+1) for c,v in zip(capacity,s))):
    end=tuple(v+x-d for v,x,d in zip(s,q,p["demand"]))
    if min(end)<0:continue
    c=cost+(p["fixed"] if any(q) else 0)+sum(x*u+y*h for x,u,y,h in zip(q,p["unit"],end,p["holding"]));key=(c,lex+q)
    if end not in nxt or key<nxt[end][:2]:nxt[end]=(c,lex+q,steps+[dict(period=t,order=list(q),end_stock=list(end))])
  states=nxt
 r=states.get(tuple(terminal))
 return dict(feasible=r is not None,cost=str(r[0]) if r else None,periods=r[2] if r else [])
REF=[cut,strip,supplier,transport,tour,center,coverage,news,fefo,reorder,joint]
S=[dict(stock_length=10,kerf=1,pieces=[4,5,6]),dict(width=3,height_limit=4,rectangles=[Rect(2,2),Rect(1,2,True)]),dict(quantity=4,suppliers=[Supplier(1,4,2,[Tier(1,4),Tier(4,1)])]),dict(supply=[2,1],demand=[1,2],lanes=[[Lane(2,1,1),Lane(2,1,1)],[Lane(2,1,1),Lane(2,1,1)]]),dict(travel=[[0,1,1],[1,0,1],[1,1,0]],requests=[dict(quantity=1,pickup=Window(2,5,0),delivery=Window(3,7,0))],capacity=1,start=0,deadline=8),dict(distances=[[1,4],[5,1]],count=1),dict(distances=[[1,4],[5,1]],weights=[9,1],radius=1,count=1),dict(scenarios=[Demand(1,1),Demand(3,1)],underage=1,overage=1,maximum_order=5),dict(lots=[Lot("a",0,2,4),Lot("b",0,4,2)],demands=[dict(time=1,quantity=2),dict(time=2,quantity=3)],horizon=3),dict(periods=[[Demand(0,1),Demand(1,1)]]*2,service_numerator=3,service_denominator=4),dict(capacity=[2,2],initial=[0,0],terminal=[0,0],periods=[Period([1,1],[2,3],[0,0],4)])]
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
  if i==0:
   steps.extend([dict(id="bars",use="object.get_records@1.0.0",**{"with":dict(object=dict(ref="steps.r0"),field=dict(value="bars"))}),dict(id="bar_count",use="records.count@1.0.0",**{"with":dict(rows=dict(ref="steps.bars"))})]);lines.extend(['let bars=object.get_records@1.0.0(object=$steps.r0,field="bars");','let bar_count=records.count@1.0.0(rows=$steps.bars);']);outputs["bar_count"]=dict(ref="steps.bar_count");want["bar_count"]=len(want[name]["bars"])
 return dict(schema=1,name="logistics79",inputs=ports,steps=steps,outputs=outputs),"loom 1;\nformula logistics79;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+"\n".join(lines)+"\n"+"".join(f"output {k}=$steps.{k};\n" for k in outputs),data,want
def main():
 only=sys.argv[1]=="--oracle-only";cli=sys.argv[1];rng=random.Random(79);good=bad=0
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
   assert all(x.returncode==0 and not x.stderr for x in rs),(i,[(x.returncode,x.stderr) for x in rs]);assert rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout)["result"],REF[i](**d));good+=1
  for i,s in enumerate(S):run(i,s)
  for m,ps in enumerate(it.product(range(1,4),repeat=4)):
   d=dict(stock_length=5,kerf=1,pieces=list(ps));cut(**d)
   if m%3==0:run(0,d)
  for m,rs in enumerate(it.product([Rect(1,1),Rect(1,2),Rect(2,1,True),Rect(2,2)],repeat=3)):
   d=dict(width=3,height_limit=3,rectangles=list(rs));strip(**d)
   if m%4==0:run(1,d)
  for _ in range(20):
   ds=[rng.randrange(4) for _ in range(3)];ss=[Supplier(1,4,rng.randrange(4),[Tier(1,rng.randrange(6)),Tier(3,rng.randrange(6))]) for _ in range(3)];run(2,dict(quantity=sum(ds),suppliers=ss))
   a=[rng.randrange(4),rng.randrange(4)];v=rng.randrange(sum(a)+1);b=[v,sum(a)-v];ls=[[Lane(rng.randrange(5),rng.randrange(4),rng.randrange(4)) for _ in range(2)] for _ in range(2)];run(3,dict(supply=a,demand=b,lanes=ls))
   tr=[[0 if i==j else rng.randrange(1,5) for j in range(5)] for i in range(5)];rs=[dict(quantity=rng.randrange(1,3),pickup=Window(0,rng.randrange(4,9),1),delivery=Window(2,rng.randrange(8,14),1)) for _ in range(2)];run(4,dict(travel=tr,requests=rs,capacity=3,start=0,deadline=20))
   d=[[rng.randrange(10) for _ in range(4)] for _ in range(4)];k=rng.randrange(1,5);run(5,dict(distances=d,count=k));run(6,dict(distances=d,weights=[rng.randrange(5) for _ in d],radius=rng.randrange(5),count=k))
   run(7,dict(scenarios=[Demand(rng.randrange(8),rng.randrange(1,5)) for _ in range(5)],underage=rng.randrange(5),overage=rng.randrange(5),maximum_order=8))
   lots=[Lot(str(i),i,i+rng.randrange(1,5),rng.randrange(1,6)) for i in range(4)];run(8,dict(lots=lots,demands=[dict(time=i,quantity=rng.randrange(5)) for i in range(6)],horizon=6))
   periods=[[Demand(rng.randrange(4),rng.randrange(1,5)) for _ in range(3)] for _ in range(3)];run(9,dict(periods=periods,service_numerator=rng.randrange(5),service_denominator=4))
   run(10,dict(capacity=[3,3],initial=[0,0],terminal=[0,0],periods=[Period([rng.randrange(3),rng.randrange(3)],[rng.randrange(5),rng.randrange(5)],[rng.randrange(3),rng.randrange(3)],rng.randrange(5)) for _ in range(3)]))
  run(2,dict(quantity=2,suppliers=[Supplier(1,2,2**63-1,[Tier(1,2**63-1)])]));run(6,dict(distances=[[0],[0]],weights=[2**63-1,2**63-1],radius=0,count=1))
  run(9,dict(periods=[[Demand(0,2**63-1),Demand(1,2**63-1)]]*4,service_numerator=1,service_denominator=1));run(9,dict(periods=[[Demand(2,1)]],service_numerator=0,service_denominator=1))
  run(4,dict(travel=[[0,1,1],[1,0,1],[1,1,0]],requests=[dict(quantity=1,pickup=Window(-2**63,-2**63+2,0),delivery=Window(-2**63,-2**63+4,0))],capacity=1,start=-2**63,deadline=-2**63+5))
  for i,d in [(0,dict(stock_length=1,kerf=0,pieces=[2])),(1,dict(width=0,height_limit=3,rectangles=[])),(2,dict(quantity=2,suppliers=[Supplier(1,2,0,[Tier(2,1)])])),(3,dict(supply=[1],demand=[2],lanes=[[Lane(2,1,1)]])),(4,dict(travel=[[1]],requests=[],capacity=1,start=0,deadline=1)),(5,dict(distances=[[1]],count=2)),(6,dict(distances=[[1]],weights=[],radius=1,count=1)),(7,dict(scenarios=[Demand(1,0)],underage=1,overage=1,maximum_order=1)),(8,dict(lots=[Lot("a",0,0,1)],demands=[],horizon=1)),(9,dict(periods=[[Demand(1,0)]],service_numerator=1,service_denominator=1)),(10,dict(capacity=[1,1],initial=[2,0],terminal=[0,0],periods=[]))]:run(i,d,True)
  here=Path(__file__).parent;j,t,d,e=bundle();strict(json.loads((here/"formula.json").read_text()),j);assert (here/"formula.loom").read_text()==t;strict(json.loads((here/"input.json").read_text()),d);strict(json.loads((here/"expected.json").read_text()),e)
  if only:print(f"{good} planned positive references;81 cutting partitions and64 strip grids; exact 13-step fixture; no native");return
  rs=[subprocess.run([cli,cmd,here/f,"--input",here/"input.json"],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,f in [("run","formula.json"),("run-text","formula.loom")]]
  assert all(x.returncode==0 and not x.stderr for x in rs) and rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout),e)
 print(f"{good} positive, {bad} whole refusals both DSL; 13-step logistics lab")
if __name__=="__main__":main()
