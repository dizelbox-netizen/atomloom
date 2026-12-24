"""Independent finite storage index and query-work models; no database I/O."""
import argparse,base64,hashlib,json,random,subprocess,tempfile
from itertools import product
from functools import lru_cache
from pathlib import Path
HERE=Path(__file__).resolve().parent
OPS=[
("tree","storage.bplus_balanced_bulk_index_int",dict(keys="array",leaf_capacity="int64",fanout="int64")),
("seek","storage.bplus_checked_range_seek_int",dict(tree="object",lower="int64",upper="int64")),
("visible","storage.lsm_snapshot_visibility_int",dict(runs="array",cutoff="int64")),
("compact","storage.lsm_retain_pinned_versions_int",dict(runs="array",snapshots="array")),
("closure","storage.leveled_overlap_closure_int",dict(files="records",start_ordinal="int64",maximum_bytes="int64")),
("bloom","storage.bloom_build_int",dict(keys="array",width="int64",hash_count="int64",salt="int64")),
("query","storage.bloom_query_int",dict(filter="object",keys="array")),
("robin","storage.robin_hood_table_replay_int",dict(slots="int64",operations="records")),
("linear","storage.linear_hash_split_replay_int",dict(keys="array",target_load="int64")),
("merge","storage.external_merge_pass_plan_int",dict(run_pages="array",fan_in="int64")),
("join","storage.minimum_bushy_join_work_int",dict(relation_count="int64",subset_cardinalities="array"))]
def balanced_groups(a,c):
 g=max(1,(len(a)+c-1)//c);q,r=divmod(len(a),g);return [a[i*q+min(i,r):(i+1)*q+min(i+1,r)] for i in range(g)]
def bloom_positions(v,f):
 p=b"atomloom.storage.bloom.v1\x00"+f["salt"].to_bytes(8,"big",signed=True)+v.to_bytes(8,"big",signed=True)
 return [int.from_bytes(hashlib.sha256(p+bytes([i])).digest()[:8],"big")%f["width"] for i in range(f["hash_count"])]
def reference(k,x):
 if k=="tree":
  keys=x["keys"];leaf=x["leaf_capacity"];fan=x["fanout"];leaves=balanced_groups(keys,leaf);pages=[];minima=[]
  for i,r in enumerate(leaves):pages.append(dict(id=i,leaf=True,keys=r,children=[],next=i+1 if i+1<len(leaves) else None));minima.append(r[0] if r else 0)
  level=list(range(len(leaves)))
  while len(level)>1:
   ids=[]
   for group in balanced_groups(level,fan):
    ids.append(len(pages));pages.append(dict(id=len(pages),leaf=False,keys=[minima[j] for j in group[1:]],children=group,next=None));minima.append(minima[group[0]])
   level=ids
  return dict(leaf_capacity=leaf,fanout=fan,root=level[0],pages=pages)
 if k=="seek":
  t=x["tree"];lo,hi=x["lower"],x["upper"];pages=t["pages"];i=t["root"];path=[]
  while not pages[i]["leaf"]:
   p=pages[i];path.append(i);i=p["children"][sum(v<=lo for v in p["keys"])]
  visits=[];out=[]
  while i is not None:
   p=pages[i];visits.append(i);out.extend(v for v in p["keys"] if lo<=v<=hi)
   if any(v>hi for v in p["keys"]):break
   i=p["next"]
  assert out==[v for p in pages if p["leaf"] for v in p["keys"] if lo<=v<=hi]
  return dict(internal_path=path,leaf_visits=visits,keys=out)
 if k in ("visible","compact"):
  rows=sum(x["runs"],[]);keys=sorted({r["key"] for r in rows})
  def visible(t):
   out=[]
   for key in keys:
    a=[r for r in rows if r["key"]==key and r["sequence"]<=t]
    if a:out.append(max(a,key=lambda r:r["sequence"]))
   return out
  if k=="visible":return dict(visible=visible(x["cutoff"]))
  retained=visible(2**63-1)
  for p in x["snapshots"]:retained+=visible(p)
  retained+=[r for r in rows if r["tombstone"]]
  out=sorted((r for r in rows if r in retained),key=lambda r:(r["key"],-r["sequence"]))
  for t in x["snapshots"]+[2**63-1]:assert reference("visible",dict(runs=[out],cutoff=t))==dict(visible=visible(t))
  return dict(retained=out,removed_count=len(rows)-len(out),snapshots=x["snapshots"])
 if k=="closure":
  a=x["files"];s=x["start_ordinal"];l=a[s]["level"];selected={s}
  while True:
   lo=min(a[i]["minimum"] for i in selected);hi=max(a[i]["maximum"] for i in selected)
   all_={i for i,r in enumerate(a) if r["level"] in (l,l+1) and r["maximum"]>=lo and r["minimum"]<=hi}
   if all_==selected:break
   selected=all_
  size=sum(a[i]["bytes"] for i in selected);return dict(selected=sorted(selected),minimum=lo,maximum=hi,total_bytes=str(size),fits_budget=size<=x["maximum_bytes"])
 if k=="bloom":
  f={p:x[p] for p in ("width","hash_count","salt")};positions={j for v in x["keys"] for j in bloom_positions(v,f)};bits=sum(1<<j for j in positions);f["bits_base64"]=base64.b64encode(bits.to_bytes((f["width"]+7)//8,"little")).decode();return f
 if k=="query":
  f=x["filter"];b=int.from_bytes(base64.b64decode(f["bits_base64"]),"little")
  return dict(results=[dict(key=v,maybe_member=all(b&(1<<j) for j in bloom_positions(v,f))) for v in x["keys"]])
 if k=="robin":
  n=x["slots"];a=[None]*n;trace=[];model=set()
  def distance(v,j):return (j-v%n)%n
  for i,r in enumerate(x["operations"]):
   k=r["key"];op=r["op"];probes=[];ins=[];shifts=[];slot=None
   for d in range(n):
    j=(k+d)%n;probes.append(j)
    if a[j] is None or distance(a[j],j)<d:break
    if a[j]==k:slot=j;break
   assert (slot is not None)==(k in model)
   if op=="search":status="found" if slot is not None else "missing"
   elif op=="insert":
    if k in model:status="exists"
    elif len(model)==n:status="full"
    else:
     status="inserted";model.add(k);v=k
     for j in [(k+d)%n for d in range(n)]:
      ins.append(j)
      if a[j] is None:a[j]=v;break
      if distance(a[j],j)<distance(v,j):a[j],v=v,a[j]
     slot=a.index(k)
   else:
    if slot is None:status="missing"
    else:
     status="deleted";model.remove(k);j=slot;a[j]=None
     for _ in range(n-1):
      q=(j+1)%n
      if a[q] is None or distance(a[q],q)==0:break
      v=a[q];a[j]=v;a[q]=None;shifts.append(dict(key=v,from_=q,to=j));shifts[-1]["from"]=shifts[-1].pop("from_");j=q
   assert {v for v in a if v is not None}==model
   trace.append(dict(ordinal=i,status=status,slot=slot,search_probes=probes,insert_probes=ins,shifts=shifts))
  return dict(slots=[None if v is None else dict(key=v,distance=distance(v,i)) for i,v in enumerate(a)],trace=trace)
 if k=="linear":
  a=x["keys"];trace=[];count=2
  def routing(v,c):
   base=2**(c.bit_length()-1);split=c-base;j=v%base
   return v%(2*base) if j<split else j
  for i,v in enumerate(a):
   j=routing(v,count);split=None
   if i+1>x["target_load"]*count:
    base=2**(count.bit_length()-1);split=dict(from_=count-base,new_bucket=count);split["from"]=split.pop("from_");count+=1
   trace.append(dict(ordinal=i,insert_bucket=j,split=split))
  # Directly rebuild each final bucket from original input and final hash rule.
  b=[[v for v in a if routing(v,count)==j] for j in range(count)];base=2**(count.bit_length()-1)
  return dict(buckets=b,base=base,split_pointer=count-base,trace=trace)
 if k=="merge":
  a=x["run_pages"];f=x["fan_in"];out=[];total=0
  while len(a)>1:
   groups=[a[i:i+f] for i in range(0,len(a),f)];r=sum(sum(g) for g in groups if len(g)>1);a=list(map(sum,groups));out.append(dict(runs=list(map(str,a)),read_pages=str(r),write_pages=str(r)));total+=r
  return dict(passes=out,total_read_pages=str(total),total_write_pages=str(total))
 if k=="join":
  c=[0]+x["subset_cardinalities"];full=2**x["relation_count"]-1
  @lru_cache(None)
  def solve(m):
   if m&(m-1)==0:return 0,[]
   all_=[]
   for l in range(1,m):
    if l&m!=l or not l&(m&-m):continue
    r=m^l;a,pa=solve(l);b,pb=solve(r);w=c[l]*c[r]+c[m];all_.append((a+b+w,l,pa+pb+[dict(mask=m,left=l,right=r,local_work=str(w))]))
   best=min(all_,key=lambda v:v[:2]);return best[0],best[2]
  w,p=solve(full);return dict(total_work=str(w),joins=p)
 raise ValueError(k)
def row(k,s,v):return dict(key=k,sequence=s,tombstone=v is None,value=v)
def file(l,a,b,n):return dict(level=l,minimum=a,maximum=b,bytes=n)
RUNS=[[row(1,5,"a"),row(1,2,"old"),row(2,7,None)],[row(1,8,None),row(2,3,"b"),row(3,6,"c")]]
TREE=dict(keys=[-8,-2,0,1,5,6,7,20],leaf_capacity=3,fanout=2)
BLOOM=dict(keys=[-2,0,4,7],width=17,hash_count=3,salt=-7)
FIX={"tree":TREE,"seek":dict(tree=reference("tree",TREE),lower=-2,upper=6),"visible":dict(runs=RUNS,cutoff=6),"compact":dict(runs=RUNS,snapshots=[3,6]),"closure":dict(files=[file(0,1,3,8),file(1,3,9,9),file(0,8,12,4),file(2,1,12,1),file(1,20,22,4)],start_ordinal=0,maximum_bytes=20),"bloom":BLOOM,"query":dict(filter=reference("bloom",BLOOM),keys=[-2,0,4,7,5,8]),"robin":dict(slots=4,operations=[dict(op=o,key=k) for o,k in [("insert",0),("insert",1),("insert",4),("insert",8),("insert",9),("search",4),("delete",0),("search",8),("search",0)]]),"linear":dict(keys=[0,2,4,6,-2,1,3,5],target_load=1),"merge":dict(run_pages=[4,2,3,7,5],fan_in=2),"join":dict(relation_count=3,subset_cardinalities=[3,4,5,2,9,6,3])}
def bundle():
 ins={};data={};steps=[];outs={};want={}
 for k,op,ports in OPS:
  args={}
  for p,t in ports.items():
   if k=="seek" and p=="tree":args[p]=dict(ref="steps.tree")
   elif k=="query" and p=="filter":args[p]=dict(ref="steps.bloom")
   else:key=k+"_"+p;ins[key]=t;data[key]=FIX[k][p];args[p]=dict(ref="inputs."+key)
  steps.append(dict(id=k,use=op+"@1.0.0",**{"with":args}));outs[k]=dict(ref="steps."+k);want[k]=reference(k,FIX[k])
 return dict(schema=1,name="storage_lab",inputs=ins,steps=steps,outputs=outs),data,want
def loom(d):
 s="loom 1;\nformula "+d["name"]+";\n"
 for p,t in d["inputs"].items():s+=f"input {p}: {t};\n"
 for st in d["steps"]:
  a=", ".join(p+" = "+("$"+v["ref"] if "ref" in v else json.dumps(v["value"])) for p,v in st["with"].items());s+=f"let {st['id']} = {st['use']}({a});\n"
 return s+"".join(f"output {k} = ${v['ref']};\n" for k,v in d["outputs"].items())
def cases():
 yield from FIX.items();rng=random.Random(99)
 for i in range(8):
  tree=dict(keys=sorted(rng.sample(range(-30,30),i*3)),leaf_capacity=rng.randint(2,5),fanout=rng.randint(2,4));yield "tree",tree;yield "seek",dict(tree=reference("tree",tree),lower=-7,upper=9)
  runs=[[row(j,3,None if rng.randrange(2) else "x"),row(j,1,"old")] for j in range(3)];yield "visible",dict(runs=runs,cutoff=rng.randrange(5));yield "compact",dict(runs=runs,snapshots=[0,2])
  files=[file(rng.randrange(3),j,j+rng.randrange(4),rng.randrange(9)) for j in range(5)];yield "closure",dict(files=files,start_ordinal=rng.randrange(5),maximum_bytes=9)
  f=dict(keys=rng.sample(range(-20,20),i),width=rng.randint(1,32),hash_count=rng.randint(1,8),salt=rng.randrange(-10,10));yield "bloom",f;yield "query",dict(filter=reference("bloom",f),keys=f["keys"]+[99])
  yield "robin",dict(slots=rng.randint(1,6),operations=[dict(op=rng.choice(["insert","search","delete"]),key=rng.randrange(-6,6)) for _ in range(20)])
  yield "linear",dict(keys=rng.sample(range(-30,30),i*4),target_load=rng.randint(1,3))
  yield "merge",dict(run_pages=[rng.randrange(1,20) for _ in range(i)],fan_in=rng.randint(2,4))
  n=rng.randint(1,5);yield "join",dict(relation_count=n,subset_cardinalities=[rng.randrange(20) for _ in range(2**n-1)])
 yield "tree",dict(keys=[-2**63,2**63-1],leaf_capacity=2,fanout=2)
 yield "merge",dict(run_pages=[2**63-1,2**63-1],fan_in=2)
 yield "join",dict(relation_count=2,subset_cardinalities=[2**63-1,2**63-1,2**63-1])
 yield "compact",dict(runs=[[row(1,3,None),row(1,2,"old"),row(1,1,None)]],snapshots=[])
def strict(a,b):
 assert type(a)is type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:strict(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):strict(x,y)
 else:assert a==b,(a,b)
def main():
 p=argparse.ArgumentParser();p.add_argument("--oracle-only",action="store_true");p.add_argument("--binary",type=Path);p.add_argument("--write-fixture",action="store_true");a=p.parse_args();d,x,y=bundle()
 if a.write_fixture:
  for n,v in (("formula.json",d),("input.json",x),("expected.json",y)):(HERE/n).write_text(json.dumps(v,indent=2)+"\n")
  (HERE/"formula.loom").write_text(loom(d));return
 for n,v in (("formula.json",d),("input.json",x),("expected.json",y)):strict(json.loads((HERE/n).read_text()),v)
 assert (HERE/"formula.loom").read_text()==loom(d)
 checks=list(cases())
 for k,x in checks:reference(k,x)
 if a.oracle_only:print("PASS independent fixture and",len(checks),"positive references; native not run");return
 ops={k:(op,p) for k,op,p in OPS};binary=str(a.binary.resolve(strict=True))
 bad=[("tree","keys",[1,1]),("seek","tree",dict(FIX["seek"]["tree"],root=999)),("visible","runs",[[row(1,1,"a"),row(1,1,"a")]]),("compact","snapshots",[1,1]),("closure","start_ordinal",99),("bloom","width",0),("query","filter",dict(FIX["query"]["filter"],bits_base64="////")),("robin","operations",[dict(op="unknown",key=1)]),("linear","keys",[0,0]),("merge","run_pages",[0]),("join","subset_cardinalities",[1])]
 with tempfile.TemporaryDirectory() as td:
  root=Path(td)
  def one(k):
   op,p=ops[k];return dict(schema=1,name="storage_case",inputs=p,steps=[dict(id="r",use=op+"@1.0.0",**{"with":{f:dict(ref="inputs."+f) for f in p}})],outputs=dict(result=dict(ref="steps.r")))
  def run(d,x,y,refuse=False):
   p=root/"formula.json";l=root/"formula.loom";i=root/"input.json";p.write_text(json.dumps(d));l.write_text(loom(d));i.write_text(json.dumps(x))
   rs=[subprocess.run([binary,cmd,str(f),"--input",str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30) for cmd,f in (("run",p),("run-text",l))]
   if refuse:assert all(r.returncode==1 and not r.stdout.strip() for r in rs);return
   assert all(r.returncode==0 and not r.stderr for r in rs),[(r.returncode,r.stderr) for r in rs];assert rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout),y)
  d,x,y=bundle();run(d,x,y)
  for k,x in checks:run(one(k),x,dict(result=reference(k,x)))
  for k,p,v in bad:run(one(k),dict(FIX[k],**{p:v}),None,True)
 print("PASS",len(checks),"dual positives",len(bad),"whole refusals and 11-step fixture")
if __name__=="__main__":main()
