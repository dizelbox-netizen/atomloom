"""Independent saved systems models and exact native dual-DSL runner."""
import itertools as it
import json
import random
import subprocess
import sys
import tempfile
from pathlib import Path

OPS=["metrics.replay_set_associative_writeback_cache_int","metrics.replay_asid_tagged_tlb_int",
 "metrics.replay_buddy_allocator_int","metrics.replay_copy_on_write_pages_int","metrics.replay_wal_checkpoint_crashes_int",
 "metrics.replay_append_only_segment_cleaning_int","metrics.replay_disk_sstf_arrivals_int","metrics.account_batched_parity_stripe_writes_int"]
PORTS=[dict(events="records",block_size="int64",sets="int64",ways="int64"),dict(events="records",entries="int64",walk_levels="int64"),
 dict(events="records",arena_order="int64"),dict(events="records"),dict(events="records"),
 dict(events="records",segments="int64",segment_capacity="int64"),dict(requests="records",start_tick="int64",initial_head="int64",seek_ticks="int64",service_ticks="int64"),dict(writes="records",data_disks="int64")]
def ev(kind,**k):return dict(kind=kind,**k)
def cache(events,block_size,sets,ways):
 # Timestamps rather than a mutable LRU list.
 lines=[{} for _ in range(sets)];hits=misses=wbs=0;trace=[]
 for i,r in enumerate(events):
  b=r["address"]//block_size;s=b%sets;m=lines[s];hit=b in m;victim=None;wb=False
  if hit:hits+=1
  else:
   misses+=1
   if len(m)==ways:victim=min(m,key=lambda x:m[x][0]);wb=m.pop(victim)[1];wbs+=wb
  dirty=r["kind"]=="write" or (m[b][1] if hit else False);m[b]=(i,dirty)
  trace.append(dict(ordinal=i,block=b,set=s,hit=hit,evicted_block=victim,writeback=wb))
 final=[dict(set=s,lines=[dict(block=b,dirty=m[b][1]) for b in sorted(m,key=lambda x:m[x][0])]) for s,m in enumerate(lines)]
 return dict(hits=hits,misses=misses,line_reads=misses,dirty_writebacks=wbs,trace=trace,sets=final)
def tlb(events,entries,walk_levels):
 last={};current=None;hits=misses=walks=invalidated=evictions=0;trace=[]
 for i,r in enumerate(events):
  k=r["kind"];hit=None;walk=inv=0;victim=None
  if k=="switch":current=r["asid"]
  elif k=="access":
   q=(current,r["page"]);hit=q in last
   if hit:hits+=1
   else:
    misses+=1;walk=walk_levels;walks+=walk
    if len(last)==entries:
     v=min(last,key=last.get);del last[v];victim=dict(asid=v[0],page=v[1]);evictions+=1
   last[q]=i
  else:
   gone=[q for q in last if k=="flush" or (q[0]==r["asid"] and (k=="invalidate_asid" or q[1]==r["page"]))]
   for q in gone:del last[q]
   inv=len(gone);invalidated+=inv
  trace.append(dict(ordinal=i,kind=k,hit=hit,walk_reads=walk,invalidated=inv,evicted=victim,current_asid=current))
 return dict(current_asid=current,hits=hits,misses=misses,walk_reads=walks,invalidated=invalidated,evictions=evictions,trace=trace,entries=[dict(asid=q[0],page=q[1]) for q in sorted(last,key=last.get)])
def buddy(events,arena_order):
 n=1<<arena_order;owners=[None]*n;alloc={};trace=[];failed=peak=0
 # Reconstruct maximal aligned free blocks from unit occupancy, independent
 # of split/coalesce state. Small reference arenas only.
 def freeblocks(start,size):
  if all(v is None for v in owners[start:start+size]):return [(size,start)]
  if size==1:return []
  return freeblocks(start,size//2)+freeblocks(start+size//2,size//2)
 for i,r in enumerate(events):
  id=r["id"];base=units=None
  if r["kind"]=="alloc":
   requested=r["size"];units=1<<(requested-1).bit_length()
   options=[(s,b) for s,b in freeblocks(0,n) if s>=units]
   if not options:state="unavailable";failed+=1;units=None
   else:
    _,base=min(options);alloc[id]=(base,requested,units);owners[base:base+units]=[id]*units;state="allocated"
  else:
   base,requested,units=alloc.pop(id);owners[base:base+units]=[None]*units;state="freed"
  requested=sum(x[1] for x in alloc.values());reserved=sum(x[2] for x in alloc.values());peak=max(peak,reserved)
  trace.append(dict(ordinal=i,id=id,state=state,base=base,reserved_units=units,requested_total=requested,reserved_total=reserved))
 requested=sum(x[1] for x in alloc.values());reserved=sum(x[2] for x in alloc.values())
 return dict(arena_size=n,requested_total=requested,reserved_total=reserved,internal_fragmentation=reserved-requested,peak_reserved=peak,failed_allocations=failed,allocations=[dict(id=k,base=v[0],requested=v[1],reserved=v[2]) for k,v in sorted(alloc.items())],free_blocks=[dict(base=b,size=s) for s,b in sorted(freeblocks(0,n))],trace=trace)
def cow(events):
 procs={};next_=peak=copies=0;trace=[]
 def counts():
  d={}
  for p in procs.values():
   for x in p.values():d[x]=d.get(x,0)+1
  return d
 for i,r in enumerate(events):
  k,p=r["kind"],r["pid"];physical=None
  if k=="create":procs[p]={};state="created"
  elif k=="fork":procs[r["child"]]=dict(procs[p]);state="forked"
  elif k=="map":physical=next_;next_+=1;procs[p][r["page"]]=physical;state="mapped"
  elif k=="write":
   physical=procs[p][r["page"]];state="private_write"
   if counts()[physical]>1:physical=next_;next_+=1;copies+=1;procs[p][r["page"]]=physical;state="copied"
  elif k=="unmap":physical=procs[p].pop(r["page"]);state="unmapped"
  else:del procs[p];state="exited"
  d=counts();peak=max(peak,len(d));trace.append(dict(ordinal=i,pid=p,state=state,physical_page=physical,live_physical=len(d),mappings=sum(d.values())))
 d=counts()
 return dict(live_physical=len(d),peak_physical=peak,cow_copies=copies,allocated_physical_total=next_,mappings=sum(d.values()),processes=[dict(pid=p,pages=[dict(page=page,physical_page=x,references=d[x]) for page,x in sorted(q.items())]) for p,q in sorted(procs.items())],trace=trace)
def wal(events):
 # Durable/visible are always recomputed from checkpoint base and two
 # explicit lists; this is independent of incremental visible maps.
 snapshot={};committed=[];pending=[];lost=0;trace=[]
 def replay(base,rows):
  d=dict(base)
  for r in rows:
   if r["value"] is None:d.pop(r["key"],None)
   else:d[r["key"]]=r["value"]
  return d
 for i,r in enumerate(events):
  k=r["kind"];discard=applied=0
  if k=="append":pending.append(r)
  elif k=="flush":applied=len(pending);committed+=pending;pending=[]
  elif k=="checkpoint":applied=len(committed);snapshot=replay(snapshot,committed);committed=[]
  else:discard=len(pending);lost+=discard;pending=[];applied=len(committed)
  trace.append(dict(ordinal=i,kind=k,durable_log_records=len(committed),volatile_log_records=len(pending),applied_or_trimmed=applied,discarded=discard))
 rows=lambda d:[dict(key=k,value=v) for k,v in sorted(d.items())]
 durable=replay(snapshot,committed)
 return dict(snapshot=rows(snapshot),durable=rows(durable),visible=rows(replay(durable,pending)),durable_log_records=len(committed),volatile_log_records=len(pending),lost_records=lost,trace=trace)
def segments(events,segments,segment_capacity):
 # Cell stores mutable live flag, no reverse-location map or comparison of
 # latest ordinal; invalidate matching live old labels by direct scan.
 cells=[[] for _ in range(segments)];active=0;writes=copies=erases=drops=0;trace=[]
 def empty(exclude=-1):return next((i for i,s in enumerate(cells) if not s and i!=exclude),None)
 def invalidate(key):
  for s in cells:
   for x in s:
    if x[0]==key and x[1]:x[1]=False
 for i,r in enumerate(events):
  k=r["kind"];segment=None;moved=0
  if k=="put":
   target=active if len(cells[active])<segment_capacity else empty()
   if target is None:state="unavailable"
   else:
    invalidate(r["key"]);cells[target].append([r["key"],True]);active=target;writes+=1;segment=target;state="written"
  elif k=="drop":invalidate(r["key"]);drops+=1;state="dropped"
  else:
   segment=r["segment"];old=cells[segment]
   if not old:state="already_empty"
   else:
    keep=[x for x in old if x[1]]
    target=empty(segment)
    if keep and target is None:state="unavailable"
    else:
     if keep:cells[target]=[list(x) for x in keep];moved=len(keep);copies+=moved
     cells[segment]=[];erases+=1;state="cleaned"
  trace.append(dict(ordinal=i,kind=k,state=state,segment=segment,copied=moved))
 finals=[dict(segment=i,occupied=len(s),live=sum(x[1] for x in s),invalid=sum(not x[1] for x in s)) for i,s in enumerate(cells)]
 locations=sorted([dict(key=x[0],segment=i,slot=j) for i,s in enumerate(cells) for j,x in enumerate(s) if x[1]],key=lambda x:x["key"])
 occupied=sum(len(s) for s in cells)
 return dict(logical_writes=writes,copy_writes=copies,physical_writes=writes+copies,erases=erases,drops=drops,occupied=occupied,live=len(locations),invalid=occupied-len(locations),segments=finals,locations=locations,trace=trace)
def disk(requests,start_tick,initial_head,seek_ticks,service_ticks):
 pending=set(range(len(requests)));t=start_tick;head=initial_head;dist=seek=0;trace=[]
 while pending:
  ready=[i for i in pending if requests[i]["arrival"]<=t]
  if not ready:t=min(requests[i]["arrival"] for i in pending);continue
  i=min(ready,key=lambda i:(abs(head-requests[i]["cylinder"]),i));r=requests[i];d=abs(head-r["cylinder"]);start=t;t+=d*seek_ticks+service_ticks
  trace.append({"ordinal":i,"from":head,"to":r["cylinder"],"start":str(start),"end":str(t),"distance":d});head=r["cylinder"];dist+=d;seek+=d*seek_ticks;pending.remove(i)
 return dict(distance=str(dist),seek_time=str(seek),end_tick=str(t),final_head=head,schedule=trace)
def raid(writes,data_disks):
 groups={}
 for r in writes:
  s,p=divmod(r["block"],data_disks);groups.setdefault((r["batch"],s),set()).add(p)
 trace=[]
 for (batch,s),positions in sorted(groups.items()):
  t=len(positions)
  if t==data_disks:reads,kind=0,"full_stripe"
  else:reads,_,kind=min((t+1,0,"read_modify_write"),(data_disks-t,1,"reconstruct_write"))
  trace.append(dict(batch=batch,stripe=s,positions=sorted(positions),strategy=kind,reads=reads,writes=t+1))
 unique=sum(len(x["positions"]) for x in trace)
 return dict(logical_requests=len(writes),unique_data_writes=unique,coalesced_duplicates=len(writes)-unique,physical_reads=sum(x["reads"] for x in trace),physical_writes=sum(x["writes"] for x in trace),stripes=trace)
ORACLES=[cache,tlb,buddy,cow,wal,segments,disk,raid]
SAMPLES=[
 dict(events=[ev("write",address=0),ev("read",address=4),ev("read",address=1),ev("write",address=8),ev("read",address=12)],block_size=4,sets=1,ways=2),
 dict(events=[ev("switch",asid="p"),ev("access",page=1),ev("switch",asid="q"),ev("access",page=1),ev("switch",asid="p"),ev("access",page=1),ev("invalidate_asid",asid="p"),ev("access",page=1)],entries=2,walk_levels=4),
 dict(events=[ev("alloc",id="a",size=3),ev("alloc",id="b",size=1),ev("alloc",id="c",size=4),ev("free",id="a"),ev("free",id="b")],arena_order=3),
 dict(events=[ev("create",pid="p"),ev("map",pid="p",page=0),ev("fork",pid="p",child="q"),ev("write",pid="q",page=0),ev("write",pid="p",page=0),ev("exit",pid="q")]),
 dict(events=[ev("append",key="a",value=1),ev("flush"),ev("append",key="a",value=2),ev("checkpoint"),ev("append",key="b",value=3),ev("crash")]),
 dict(events=[ev("put",key="a"),ev("put",key="b"),ev("put",key="a"),ev("clean",segment=0)],segments=3,segment_capacity=2),
 dict(requests=[dict(arrival=0,cylinder=9),dict(arrival=0,cylinder=2),dict(arrival=4,cylinder=1)],start_tick=0,initial_head=0,seek_ticks=1,service_ticks=2),
 dict(writes=[dict(batch=0,block=0),dict(batch=0,block=0),dict(batch=0,block=1),dict(batch=1,block=3)],data_disks=3)]
def strict(a,b):
 assert type(a)==type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys(),(a,b)
  for k in a:strict(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):strict(x,y)
 else:assert a==b,(a,b)
def bundle():
 inp={};data={};steps=[];lines=[];out={};expected={}
 def add(id,op,args,want):
  ref=lambda x:isinstance(x,str) and x.startswith(("steps.","inputs."))
  steps.append(dict(id=id,use=op+"@1.0.0",**{"with":{k:dict(ref=v) if ref(v) else dict(value=v) for k,v in args.items()}}));out[id]=dict(ref="steps."+id);expected[id]=want
  lines.append("let "+id+"="+op+"@1.0.0("+",".join(k+"="+("$"+v if ref(v) else json.dumps(v)) for k,v in args.items())+");")
 for i,id in enumerate(["cache","tlb","buddy","cow","wal","segments","disk","raid"]):
  args={}
  for k,v in SAMPLES[i].items():key=id+"_"+k;inp[key]=PORTS[i][k];data[key]=v;args[k]="inputs."+key
  add(id,OPS[i],args,ORACLES[i](**SAMPLES[i]))
 reads=expected["raid"]["physical_reads"];writes=expected["raid"]["physical_writes"]
 add("stripe_reads","object.get_int64",dict(object="steps.raid",field="physical_reads"),reads)
 add("stripe_writes","object.get_int64",dict(object="steps.raid",field="physical_writes"),writes)
 add("stripe_io_total","integer.add",dict(left="steps.stripe_reads",right="steps.stripe_writes"),reads+writes)
 text="loom 1;\nformula systems61;\n"+"".join(f"input {k}: {v};\n" for k,v in inp.items())+"\n".join(lines)+"\n"+"".join(f"output {k}=$steps.{k};\n" for k in out)
 return dict(schema=1,name="systems61",inputs=inp,steps=steps,outputs=out),text,data,expected
def main():
 only=sys.argv[1]=="--oracle-only";cli=None if only else Path(sys.argv[1]).resolve(strict=True);rng=random.Random(612081);good=bad=0
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);fj=p/"f.json";ft=p/"f.loom";fi=p/"input.json"
  def run(i,data,reject=False):
   nonlocal good,bad
   if only:
    if reject:return
    good+=1;return ORACLES[i](**data)
   op=OPS[i]+"@1.0.0";ports=PORTS[i]
   fj.write_text(json.dumps(dict(schema=1,name="probe",inputs=ports,steps=[dict(id="r",use=op,**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.r")))))
   ft.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+"let r="+op+"("+",".join(k+"=$inputs."+k for k in ports)+");\noutput result=$steps.r;\n")
   fi.write_text(json.dumps(data))
   rs=[subprocess.run([cli,cmd,fp,"--input",fi],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,fp in [("run",fj),("run-text",ft)]]
   if reject:
    assert all(x.returncode==1 and not x.stdout.strip() for x in rs),(i,[(x.returncode,x.stderr) for x in rs]);bad+=1;return
   assert all(x.returncode==0 and not x.stderr for x in rs),(i,[(x.returncode,x.stderr) for x in rs]);assert rs[0].stdout==rs[1].stdout
   got=json.loads(rs[0].stdout)["result"];strict(got,ORACLES[i](**data));good+=1;return got
  for i,s in enumerate(SAMPLES):run(i,s)
  for _ in range(14):
   run(0,dict(events=[ev(rng.choice(["read","write"]),address=rng.randrange(0,24)) for _ in range(12)],block_size=rng.randrange(1,5),sets=rng.randrange(1,4),ways=rng.randrange(1,4)))
   rows=[ev("switch",asid="a")]
   for __ in range(12):
    kind=rng.choice(["switch","access","access","invalidate","invalidate_asid","flush"])
    if kind in ("switch","invalidate_asid"):rows.append(ev(kind,asid=rng.choice(["a","b"])))
    elif kind=="access":rows.append(ev(kind,page=rng.randrange(3)))
    elif kind=="invalidate":rows.append(ev(kind,asid=rng.choice(["a","b"]),page=rng.randrange(3)))
    else:rows.append(ev(kind))
   run(1,dict(events=rows,entries=rng.randrange(1,4),walk_levels=rng.randrange(1,6)))
   rows=[]
   for j in range(6):
    rows.append(ev("alloc",id=str(j),size=rng.randrange(1,8)))
    result=buddy(rows,3)
    if result["allocations"] and rng.choice([True,False]):rows.append(ev("free",id=rng.choice(result["allocations"])["id"]))
   run(2,dict(events=rows,arena_order=3))
   rows=[ev("create",pid="p"),ev("map",pid="p",page=0),ev("map",pid="p",page=1),ev("fork",pid="p",child="q")]
   for __ in range(5):rows.append(ev("write",pid=rng.choice(["p","q"]),page=rng.randrange(2)))
   rows.extend([ev("unmap",pid="q",page=1),ev("fork",pid="p",child="r"),ev("exit",pid="p"),ev("write",pid="r",page=1)])
   run(3,dict(events=rows))
   rows=[]
   for __ in range(12):
    k=rng.choice(["append","append","flush","checkpoint","crash"])
    rows.append(ev(k,key=rng.choice(["a","b"]),value=rng.choice([0,1,None])) if k=="append" else ev(k))
   run(4,dict(events=rows))
   rows=[]
   for __ in range(10):
    now=segments(rows,3,2);k=rng.choice(["put","put","clean","drop"])
    if k=="drop" and now["locations"]:rows.append(ev(k,key=rng.choice(now["locations"])["key"]))
    elif k=="clean":rows.append(ev(k,segment=rng.randrange(3)))
    else:rows.append(ev("put",key=rng.choice(["a","b","c","d"])))
   run(5,dict(events=rows,segments=3,segment_capacity=2))
   run(6,dict(requests=[dict(arrival=rng.randrange(-3,7),cylinder=rng.randrange(8)) for _ in range(8)],start_tick=rng.randrange(-3,4),initial_head=rng.randrange(8),seek_ticks=rng.randrange(0,4),service_ticks=rng.randrange(1,4)))
   run(7,dict(writes=[dict(batch=b,block=rng.randrange(12)) for b in range(3) for __ in range(rng.randrange(1,6))],data_disks=rng.randrange(2,7)))
  # Exhaust every short two-address read/write trace and every touched-mask
  # cardinality across small parity disks.
  for seq in it.product(range(4),repeat=3):
   run(0,dict(events=[ev("write" if x&1 else "read",address=x//2) for x in seq],block_size=1,sets=1,ways=1))
  for d in range(2,5):
   for mask in range(1,1<<d):run(7,dict(writes=[dict(batch=0,block=i) for i in range(d) if mask&(1<<i)],data_disks=d))
  for a,b in it.product(range(1,5),repeat=2):
   run(2,dict(events=[ev("alloc",id="a",size=a),ev("alloc",id="b",size=b),ev("free",id="a"),ev("free",id="b")],arena_order=3))
  M=2**63-1;N=-(2**63)
  run(6,dict(requests=[dict(arrival=N,cylinder=M),dict(arrival=M,cylinder=0)],start_tick=N,initial_head=0,seek_ticks=M,service_ticks=M))
  run(2,dict(events=[ev("alloc",id="a",size=M)],arena_order=0))
  run(7,dict(writes=[dict(batch=M,block=M),dict(batch=M,block=M-1)],data_disks=16))
  for i,s in enumerate(SAMPLES):
   d=dict(s)
   for k in ["events","requests","writes"]:
    if k in d:d[k]=[]
   run(i,d)
  for i,x in [
   (0,dict(SAMPLES[0],events=[ev("read",address=-1)])),(0,dict(SAMPLES[0],sets=65)),
   (1,dict(SAMPLES[1],events=[ev("access",page=0)])),(1,dict(SAMPLES[1],events=[ev("flush",asid="x")])),
   (2,dict(SAMPLES[2],arena_order=21)),(2,dict(SAMPLES[2],events=[ev("free",id="a")])),
   (3,dict(events=[ev("write",pid="p",page=0)])),(3,dict(events=[ev("create",pid="p"),ev("fork",pid="p",child="p")])),
   (4,dict(events=[ev("append",key="k",value=True)])),(4,dict(events=[ev("flush",key="k")])),
   (5,dict(SAMPLES[5],events=[ev("drop",key="x")])),(5,dict(SAMPLES[5],events=[ev("clean",segment=3)])),
   (6,dict(SAMPLES[6],initial_head=-1)),(6,dict(SAMPLES[6],service_ticks=0)),
   (7,dict(SAMPLES[7],writes=[dict(batch=1,block=0),dict(batch=0,block=0)])),(7,dict(SAMPLES[7],data_disks=17))
  ]:run(i,x,True)
  here=Path(__file__).parent;j,t,d,e=bundle()
  strict(json.loads((here/"formula.json").read_text()),j);assert (here/"formula.loom").read_text()==t
  strict(json.loads((here/"input.json").read_text()),d);strict(json.loads((here/"expected.json").read_text()),e)
  if only:print(f"{good} planned positive reference cases; fixture exact; no native execution");return
  rs=[subprocess.run([cli,cmd,here/f,"--input",here/"input.json"],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,f in [("run","formula.json"),("run-text","formula.loom")]]
  assert all(x.returncode==0 and not x.stderr for x in rs) and rs[0].stdout==rs[1].stdout
  strict(json.loads(rs[0].stdout),e)
 print(f"{good} positive, {bad} whole refusals, both DSL; 11-step actual dataflow")
if __name__=="__main__":main()
