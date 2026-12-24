"""Independent finite saved-lineage and reproducibility evidence references."""
import itertools,json,sys,tempfile,subprocess,random,hashlib,struct
from pathlib import Path
P=Path(__file__).parent
OPS=[
("bases","records.maximal_common_revision_ancestors_int",dict(parents="array",heads="array"),"r132Bases"),
("fingerprint","digest.fingerprint_declared_artifact_dependency_graph",dict(artifacts="records"),"r132Fingerprint"),
("receipts","records.group_declared_reproducibility_run_receipts",dict(receipts="records"),"r132Receipts"),
("frontier","records.audit_paired_step_divergence_frontier_int",dict(parents="array",left="records",right="records"),"r132Frontier"),
("replica","storage.minimum_cost_fault_domain_replica_repair_int",dict(contents="records",stores="records",existing="records"),"r132Replica"),
("cuts","storage.minimal_source_loss_reconstruction_cut_sets_int",dict(recipes="array",sources="array",target="int64"),"r132Cuts"),
("migration","schema.compare_finite_version_migration_path_outputs_int",dict(sizes="array",edges="records",source="int64",target="int64"),"r132Migration"),
("polynomial","records.evaluate_declared_provenance_polynomial_int",dict(variables="int64",nodes="records"),"r132Polynomial"),
("leakage","records.audit_cross_split_declared_source_lineage_int",dict(parents="array",left="array",right="array",exempt_sources="array"),"r132Leakage"),
("merkle","digest.verify_saved_merkle_prefix_frontier_consistency",dict(old_count="int64",new_count="int64",old_root="string",new_root="string",old_frontier="array",suffix="array"),"r132Merkle"),
("retention","storage.union_artifact_dependency_retention_windows_int",dict(parents="array",digests="array",roots="records"),"r132Retention")]
def exact(a,b):
 assert type(a) is type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:exact(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):exact(x,y)
 else:assert a==b,(a,b)
def H(x):return hashlib.sha256(x).digest()
def D(x):return H(str(x).encode()).hex()
def ancestor(p,i):
 return {i}.union(*(ancestor(p,j) for j in p[i]))
def bases(d):
 p=d["parents"];z=set.intersection(*(ancestor(p,i) for i in d["heads"]));return dict(merge_bases=sorted(v for v in z if not any(v!=x and v in ancestor(p,x) for x in z)),common_count=len(z))
def fingerprint(d):
 a=d["artifacts"]
 def fp(i):
  x=a[i];parts=[b"AtomLoom:artifact:v1\x00",bytes.fromhex(x["digest"]),struct.pack(">I",len(x["inputs"]))]
  for e in sorted(x["inputs"],key=lambda r:r["role"].encode()):
   role=e["role"].encode();parts.extend([struct.pack(">I",len(role)),role,fp(e["artifact"])])
  return H(b"".join(parts))
 return dict(fingerprints=[fp(i).hex() for i in range(len(a))])
def receipts(d):
 a=d["receipts"];missing=[i for i,r in enumerate(a) if None in r.values()];g={}
 for i,r in enumerate(a):
  if i not in missing:g.setdefault(tuple(r[k] for k in ("code","environment","config","inputs","seed")),[]).append(i)
 out=[]
 for v in g.values():
  z=sorted({a[i]["output"] for i in v});out.append(dict(ordinals=v,status="single" if len(v)==1 else "matching" if len(z)==1 else "divergent",outputs=z))
 return dict(groups=out,incomplete=missing)
def frontier(d):
 p=d["parents"];st=[]
 for a,b in zip(d["left"],d["right"]):
  st.append("incomplete" if None in tuple(a.values())+tuple(b.values()) else "changed_pin" if a["pin"]!=b["pin"] else "same_pin_divergent" if a["output"]!=b["output"] else "same_pin_matching")
 u=[any(st[j]!="same_pin_matching" for j in ancestor(p,i)-{i}) for i in range(len(p))]
 return dict(rows=[dict(node=i,status=s,upstream_discrepancy=x) for i,(s,x) in enumerate(zip(st,u))],frontier=[i for i,(s,x) in enumerate(zip(st,u)) if not x and s!="same_pin_matching"])
def replica(d):
 cs,ss=d["contents"],d["stores"];old={(r["content"],r["store"]) for r in d["existing"]};candidates=[(i,j) for i in range(len(cs)) for j in range(len(ss)) if (i,j) not in old]
 opts=[]
 for mask in range(1<<len(candidates)):
  new={x for k,x in enumerate(candidates) if mask>>k&1};allp=new|old
  if any(sum(cs[i]["size"] for i in range(len(cs)) if (i,j) in allp)>s["capacity"] for j,s in enumerate(ss)):continue
  if any(len({ss[j]["domain"] for j in range(len(ss)) if (i,j) in allp})<x["required_domains"] for i,x in enumerate(cs)):continue
  cost=sum(cs[i]["size"]*ss[j]["write_cost"] for i,j in new);tie=tuple(sum(1<<j for c,j in new if c==i) for i in range(len(cs)));opts.append((cost,tie,new))
 if not opts:return dict(found=False,cost=None,additions=[])
 co,_,v=min(opts,key=lambda x:x[:2]);return dict(found=True,cost=co,additions=[dict(content=i,store=j) for i,j in sorted(v)])
def cuts(d):
 ss=sorted(d["sources"]);rs=d["recipes"];target=d["target"]
 def good(loss):
  a=set(ss)-loss
  while True:
   b=a|{i for i,r in enumerate(rs) if any(set(p)<=a for p in r)}
   if a==b:return target in a
   a=b
 bad=[]
 for k in range(len(ss)+1):
  for z in itertools.combinations(ss,k):
   if not good(set(z)) and not any(set(x)<=set(z) for x in bad):bad.append(z)
 bad.sort(key=lambda v:sum(1<<ss.index(i) for i in v))
 return dict(initially_reconstructible=good(set()),minimal_loss_sets=[list(v) for v in bad])
def migration(d):
 edges=d["edges"];dst=d["target"]
 def paths(i):
  if i==dst:yield [];return
  for j,e in enumerate(edges):
   if e["from"]==i:
    for p in paths(e["to"]):yield [j]+p
 ps=list(paths(d["source"]));rows=[];disc=None
 for v in range(d["sizes"][d["source"]]):
  m={}
  for p in ps:
   z=v
   for j in p:z=None if z is None else edges[j]["map"][z]
   m.setdefault(z,p)
  if disc is None and len(m)>1:disc=v
  rows.append(dict(input=v,outcomes=[dict(value=z,path=m[z]) for z in sorted(m,key=lambda x:-1 if x is None else x)]))
 return dict(paths=len(ps),agree=bool(ps) and disc is None,first_disagreement=disc,rows=rows)
def polynomial(d):
 # Expand monomial derivation list before grouping (small independent fixtures).
 def expand(i):
  r=d["nodes"][i]
  if "variable" in r:return [(r["variable"],)]
  if "sum" in r:return sum((expand(j) for j in r["sum"]),[])
  return [sum(x,()) for x in itertools.product(*(expand(j) for j in r["product"]))]
 z={}
 for x in expand(len(d["nodes"])-1):
  exp=tuple(x.count(i) for i in range(d["variables"]));z[exp]=z.get(exp,0)+1
 return dict(terms=[dict(exponents=list(x),coefficient=str(z[x])) for x in sorted(z)])
def leakage(d):
 p=d["parents"]
 def paths(i):
  if not p[i]:yield [i]
  for j in p[i]:
   for a in paths(j):yield [i]+a
 def best(ids):
  g={}
  for i in ids:
   for a in paths(i):
    v=a[-1]
    if v not in g or (len(a),a)<(len(g[v]),g[v]):g[v]=a
  return g
 a,b=best(d["left"]),best(d["right"]);o=[dict(source=i,left_path=a[i],right_path=b[i]) for i in sorted(a.keys()&b.keys())];e=set(d["exempt_sources"])
 return dict(shared_sources=[x for x in o if x["source"] not in e],exempt_shared_sources=[x for x in o if x["source"] in e])
def root(leaves):
 if not leaves:return H(b"")
 if len(leaves)==1:return leaves[0]
 k=2**((len(leaves)-1).bit_length()-1);return H(b"\x01"+root(leaves[:k])+root(leaves[k:]))
def merkle_fixture(n,m):
 leaves=[H(b"\0"+str(i).encode()) for i in range(m)]
 a=[];i=0;remaining=n
 while remaining:
  k=2**(remaining.bit_length()-1);a.append(root(leaves[i:i+k]).hex());i+=k;remaining-=k
 b=[]
 while i<m:
  k=max(k for k in (1<<j for j in range(m.bit_length())) if k<=m-i and i%k==0);b.append(root(leaves[i:i+k]).hex());i+=k
 return dict(old_count=n,new_count=m,old_root=root(leaves[:n]).hex(),new_root=root(leaves).hex(),old_frontier=a,suffix=b)
def merkle(d):
 # Independently reconstruct range root from interval-indexed complete subtree commitments.
 n,m=d["old_count"],d["new_count"];blocks={};i=0;remaining=n
 for x in d["old_frontier"]:
  k=2**(remaining.bit_length()-1);blocks[(i,i+k)]=bytes.fromhex(x);i+=k;remaining-=k
 for x in d["suffix"]:
  k=max(k for k in (1<<j for j in range(m.bit_length())) if k<=m-i and i%k==0);blocks[(i,i+k)]=bytes.fromhex(x);i+=k
 def rebuild(a,b):
  if a==b:return H(b"")
  if (a,b) in blocks:return blocks[(a,b)]
  k=2**((b-a-1).bit_length()-1);return H(b"\x01"+rebuild(a,a+k)+rebuild(a+k,b))
 a,b=rebuild(0,n).hex(),rebuild(0,m).hex();q=a==d["old_root"];r=b==d["new_root"];return dict(computed_old_root=a,computed_new_root=b,old_matches=q,new_matches=r,consistent=q and r)
def retention(d):
 p=d["parents"];ds=d["digests"];out=[]
 for x in sorted(set(ds)):
  intervals=[(r["start"],r["end"]) for r in d["roots"] if any(ds[i]==x for i in ancestor(p,r["node"]))]
  # Independent segment reconstruction on endpoint partition.
  ts=sorted({t for a in intervals for t in a});z=[]
  for a,b in zip(ts,ts[1:]):
   if any(l<=a and h>=b for l,h in intervals):
    if z and z[-1]["end"]==a:z[-1]["end"]=b
    else:z.append(dict(start=a,end=b))
  out.append(dict(digest=x,windows=z,last_needed_until=z[-1]["end"] if z else None))
 return dict(contents=out)
REF=[bases,fingerprint,receipts,frontier,replica,cuts,migration,polynomial,leakage,merkle,retention]
def fixture():
 p=[[],[],[0,1],[0,1],[2,3],[2,3]]
 R=dict(code=D(1),environment=D(2),config=D(3),inputs=D(4),seed=D(5),output=D(6))
 return [
 dict(parents=p,heads=[4,5]),
 dict(artifacts=[dict(digest=D(0),inputs=[]),dict(digest=D(1),inputs=[dict(role="left",artifact=0)]),dict(digest=D(2),inputs=[dict(role="b",artifact=1),dict(role="a",artifact=0)])]),
 dict(receipts=[R,{**R,"output":D(7)},{**R,"seed":None},{**R,"code":D(9)}]),
 dict(parents=[[],[0],[0],[1,2]],left=[dict(pin=D(i),output=D(i+10)) for i in range(4)],right=[dict(pin=D(0),output=D(20)),dict(pin=D(1),output=D(11)),dict(pin=D(22),output=D(12)),dict(pin=D(3),output=None)]),
 dict(contents=[dict(size=2,required_domains=2),dict(size=3,required_domains=2)],stores=[dict(domain=0,capacity=5,write_cost=1),dict(domain=1,capacity=3,write_cost=3),dict(domain=2,capacity=4,write_cost=2)],existing=[dict(content=0,store=0),dict(content=1,store=0)]),
 dict(recipes=[[],[],[],[[0,1],[2]],[[3]]],sources=[0,1,2],target=4),
 dict(sizes=[2,2,2,2],edges=[{"from":0,"to":1,"map":[0,1]},{"from":1,"to":3,"map":[1,0]},{"from":0,"to":2,"map":[1,0]},{"from":2,"to":3,"map":[1,None]}],source=0,target=3),
 dict(variables=2,nodes=[dict(variable=0),dict(variable=1),dict(sum=[0,1]),dict(product=[2,2]),dict(sum=[3,0])]),
 dict(parents=p,left=[4],right=[5],exempt_sources=[1]),
 merkle_fixture(5,11),
 dict(parents=p,digests=[D(0),D(1),D(2),D(2),D(4),D(5)],roots=[dict(node=4,start=-5,end=10),dict(node=5,start=10,end=20),dict(node=0,start=30,end=40)])]
def cases():
 for i,d in enumerate(fixture()):yield i,d
 r=random.Random(132)
 for _ in range(9):
  p=[sorted(set(r.randrange(i) for j in range(r.randrange(3)))) if i else [] for i in range(6)]
  yield 0,dict(parents=p,heads=[4,5])
  d=fixture()[1];d["artifacts"][2]["inputs"].reverse();d["artifacts"][1]["digest"]=D(r.randrange(10));yield 1,d
  d=fixture()[2];d["receipts"][1]["output"]=r.choice([D(6),D(7),None]);yield 2,d
  d=fixture()[3];d["right"][0]["output"]=r.choice([D(10),D(11),None]);yield 3,d
  d=fixture()[4];d["stores"][1]["capacity"]=r.randrange(1,6);d["stores"][2]["write_cost"]=r.randrange(1,5);yield 4,d
  d=fixture()[5];d["recipes"][3]=[[r.randrange(3)] for j in range(r.randrange(1,4))];yield 5,d
  d=fixture()[6];d["edges"][3]["map"]=[r.choice([0,1,None]) for j in range(2)];yield 6,d
  d=fixture()[7];d["nodes"][4]={"product":[3,r.randrange(3)]};yield 7,d
  yield 8,dict(parents=p,left=[4],right=[5],exempt_sources=[])
  m=r.randrange(1,16);n=r.randrange(m+1);d=merkle_fixture(n,m);yield 9,d
  d=fixture()[10];d["roots"][1]["start"]=r.randrange(0,15);yield 10,d
 yield 9,merkle_fixture(0,0)
 yield 9,merkle_fixture(7,7)
 d=merkle_fixture(3,9);d["suffix"][0]=D(888);yield 9,d
 yield 5,dict(recipes=[[],[[2]],[[1]]],sources=[0],target=2)
 yield 6,dict(sizes=[2,2],edges=[],source=0,target=1)
 yield 7,dict(variables=1,nodes=[dict(sum=[]),dict(product=[]),dict(sum=[0,1])])
def refusals():
 for i,d in enumerate(fixture()):
  d[next(iter(d))]=False;yield i,d
 d=fixture()[0];d["parents"][0]=[4];yield 0,d
 d=fixture()[1];d["artifacts"][1]["digest"]="G"*64;yield 1,d
 d=fixture()[4];d["existing"].append(d["existing"][0]);yield 4,d
 d=fixture()[6];d["edges"].append({"from":3,"to":0,"map":[0,1]});yield 6,d
 d=fixture()[9];d["suffix"]=[];yield 9,d
 d=fixture()[10];d["roots"][0]["end"]=-6;yield 10,d
 d=fixture()[4];d["contents"][0]["size"]=1000001;yield 4,d
 d=fixture()[7];d["variables"]=9;yield 7,d
 d=fixture()[9];d["new_count"]=1000000001;yield 9,d
def examples():
 inputs={};ports={};steps=[];out={};source="loom 1;\nformula reproducibility_wave132;\n"
 for (name,op,ps,_),d,f in zip(OPS,fixture(),REF):
  for k,t in ps.items():key=name+"_"+k;inputs[key]=d[k];ports[key]=t;source+=f"input {key}: {t};\n"
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+name+"_"+k) for k in ps}}));out[name]=f(d)
 for name,op,ps,_ in OPS:source+=f"let {name} = {op}@1.0.0("+", ".join(k+"=$inputs."+name+"_"+k for k in ps)+");\n"
 for name,*_ in OPS:source+=f"output {name} = $steps.{name};\n"
 return inputs,dict(schema=1,name="reproducibility_wave132",inputs=ports,steps=steps,outputs={name:dict(ref="steps."+name) for name,*_ in OPS}),source,out
def main():
 inputs,formula,source,out=examples()
 if sys.argv[1:]==["--write-fixtures"]:
  for k,v in (("input.json",inputs),("formula.json",formula),("expected.json",out)):(P/k).write_text(json.dumps(v,indent=2)+"\n")
  (P/"formula.loom").write_text(source);return
 exact(inputs,json.loads((P/"input.json").read_text()));exact(formula,json.loads((P/"formula.json").read_text()));exact(out,json.loads((P/"expected.json").read_text()));assert source==(P/"formula.loom").read_text()
 tests=[(i,d,REF[i](d)) for i,d in cases()];assert len(tests)==116
 for m in range(17):
  for n in range(m+1):
   d=merkle_fixture(n,m);assert merkle(d)==dict(computed_old_root=d["old_root"],computed_new_root=d["new_root"],old_matches=True,new_matches=True,consistent=True)
 print(f"oracle-only {len(tests)} finite positives + bundle +153 exhaustive Merkle prefix size pairs; native {len(tests)}/{len(list(refusals()))} planned")
 if sys.argv[1:]==["--oracle-only"]:return
 if len(sys.argv)!=2:raise SystemExit("provide exact native binary")
 exe=str(Path(sys.argv[1]).resolve(strict=True))
 def call(*args):return subprocess.run([exe,*map(str,args)],capture_output=True,timeout=60)
 a=call("run-text",P/"formula.loom","--input",P/"input.json");b=call("run",P/"formula.json","--input",P/"input.json")
 assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout;exact(json.loads(a.stdout),out)
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);i=p/"input.json";j=p/"formula.json";l=p/"formula.loom"
  for ix,d,w,bad in [(x,y,z,False) for x,y,z in tests]+[(x,y,None,True) for x,y in refusals()]:
   name,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name="reproducibility132_"+name,inputs=ports,steps=[dict(id="result",use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.result")))))
   l.write_text("loom 1; formula reproducibility132_"+name+"; "+"".join("input "+k+": "+v+"; " for k,v in ports.items())+"let result = "+op+"@1.0.0("+", ".join(k+"=$inputs."+k for k in ports)+"); output result=$steps.result;\n");i.write_text(json.dumps(d))
   a=call("run-text",l,"--input",i);b=call("run",j,"--input",i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print("native dual DSL PASS")
if __name__=="__main__":main()
