#!/usr/bin/env python3
"""Independent static source/typed-display audit; no Go or browser execution."""
import argparse,hashlib,json,re,sys,stat
from pathlib import Path,PurePosixPath
INDEX_SHA="b5580f7632244ad4640ad688550bddc3f3f1850cb44ecbee07762c70ffcc5fca"
ROSTER_SHA="afd18aa310b480eb92edd0c71546fb097853a6f3793855d699d45645d89037e8"
LEDGER_SHA="1004e8aaae38675bf90e2afbdfadfb228b4a0cf4136642ce9fe618248625a51f"
ROSTER_1984_SHA="7d064a12b0ce8a7f706c2209032f7e4b0a1d1fb183b0098a4cc7b20e287571c4"
LEDGER_1984_SHA="9a60bcf6aeefb2c2fb716af8434d772e4dc81a713e1bdc2ef57bd2b0039d0468"
KINDS={"bool","string","int64","object","array","records","money","null"}
class AuditError(Exception):pass
def need(ok,label):
 if not ok:raise AuditError(label)
def sha(x):return hashlib.sha256(x).hexdigest()
def parse(raw):
 def pairs(xs):
  out={}
  for k,v in xs:need(k not in out,"duplicate JSON member");out[k]=v
  return out
 def integer(s):
  n=int(s);need(-(1<<63)<=n<(1<<63),"non-int64 integer");return n
 def reject(_):raise AuditError("non-integer JSON number")
 if isinstance(raw,bytes):raw=raw.decode("utf-8","strict")
 return json.loads(raw,object_pairs_hook=pairs,parse_int=integer,parse_float=reject,parse_constant=reject)
def compact(v):return json.dumps(v,ensure_ascii=False,separators=(",",":"),allow_nan=False)
def equal(a,b):return json.dumps(a,sort_keys=True,ensure_ascii=False,allow_nan=False)==json.dumps(b,sort_keys=True,ensure_ascii=False,allow_nan=False)
def keys(o,n,label):need(type(o) is dict and set(o)==set(n),label+" fields")
def pin(h):need(type(h) is str and re.fullmatch("[0-9a-f]{64}",h),"bad SHA256")
def local(root,name):
 need(type(name) is str and len(name)<=256 and "\\" not in name and all(ord(c)>=32 for c in name),"bad path")
 p=PurePosixPath(name);need(not p.is_absolute() and p.as_posix()==name and all(q not in {"",".",".."} for q in name.split("/")),"unsafe relative path")
 q=root
 for x in p.parts:q=q/x;need(not q.is_symlink(),"symlink artifact")
 need(q.is_file(),"missing artifact");return q
def read(p,cap):
 need(p.is_file() and not p.is_symlink() and stat.S_ISREG(p.stat().st_mode) and p.stat().st_size<=cap,"not bounded regular file")
 with p.open("rb") as f:r=f.read(cap+1)
 need(len(r)<=cap,"file cap");return r
def ref(root,r,prefix):
 keys(r,("path","sha256"),"index ref");pin(r["sha256"]);need(r["path"].startswith(prefix),"artifact outside lab")
 raw=read(local(root,r["path"]),4<<20);need(sha(raw)==r["sha256"],"artifact drift "+r["path"]);return raw
def match(k,v):
 if k=="null":return v is None
 if k=="bool":return type(v) is bool
 if k=="int64":return type(v) is int and -(1<<63)<=v<(1<<63)
 if k=="string":return type(v) is str
 if k=="array":return type(v) is list
 if k=="records":return type(v) is list and all(type(x) is dict for x in v)
 if k=="object":return type(v) is dict
 if k=="money":return type(v) is dict and set(v)=={"currency","minor"} and match("int64",v["minor"]) and type(v["currency"]) is str and re.fullmatch("[A-Z]{3}",v["currency"]) is not None
 return False
def check_values(p,v):
 need(type(v) is dict and set(v)==set(p),"input/output port set")
 for k,t in p.items():need(match(t,v[k]),"value kind "+k)
def wide(x):
 if type(x) is int:return int(abs(x)>2**53-1)
 if type(x) is list:return sum(map(wide,x))
 if type(x) is dict:return sum(map(wide,x.values()))
 return 0
def section(f,defs,cat,done,stack,used):
 keys(f,("schema","name","inputs","steps","outputs"),"formula");need(type(f["schema"]) is int and f["schema"]==1,"formula schema")
 ins=f["inputs"];need(type(ins) is dict and all(v in KINDS for v in ins.values()),"input types")
 typ={"inputs."+k:v for k,v in ins.items()};seen=set();views=[]
 for s in f["steps"]:
  need(type(s) is dict and {"id","use","with"}<=set(s)<={"id","use","with","control","depends_on"},"step shape")
  id,u=s["id"],s["use"];need(type(id) is str and id and id not in seen,"duplicate step")
  if u in cat:
   c=cat[u];need(c["effect"]=="pure" and not c.get("capabilities"),"non-pure selector")
   used.add(u);p=c["inputs"].copy();o=c["output"]
  else:
   need(u in defs and u not in stack,"missing/recursive local definition")
   if u not in done:done[u]=section(defs[u],defs,cat,done,stack|{u},used)
   loc=done[u];need(len(loc["outputs"])==1,"local output count")
   p=loc["inputs"].copy();o=next(iter(loc["outputs"].values()))["type"]
  target=p.copy()
  c=s.get("control")
  if c is not None:
   keys(c,("op",),"control")
   if c["op"]=="assert":need("when" not in p,"control collision");p["when"]="bool"
   elif c["op"]=="transform":
    need(p.get("item")=="object" and o=="object" and "items" not in p,"transform kind")
    del p["item"];p["items"]="records";o="records"
   else:raise AuditError("unexpected cookbook control")
  need(o in KINDS and set(s["with"])==set(p),"binding port/output kind")
  explicit=s.get("depends_on",[]);need(type(explicit) is list and len(explicit)==len(set(explicit)) and all(v in seen for v in explicit),"explicit deps")
  dep=set(explicit);w={}
  for k,v in s["with"].items():
   need(type(v) is dict and len(v)==1,"binding shape")
   if "ref" in v:
    r=v["ref"];need(type(r) is str and r in typ and typ[r]==p[k],"reference kind "+id+"/"+k)
    if r.startswith("steps."):dep.add(r[6:])
    w[k]={"ref":r,"source_type":typ[r]}
   else:
    need("value" in v and match(p[k],v["value"]),"literal kind "+id+"/"+k)
    val=v["value"];lit={type(None):"null",bool:"bool",int:"int64",str:"string",list:"array",dict:"object"}[type(val)]
    w[k]={"literal":compact(val),"literal_type":lit}
   dst=("item" if c and c["op"]=="transform" and k=="items" else k)
   w[k].update(expected_type=p[k],target_port=dst if dst in target else None,target_type=target.get(dst))
  views.append(dict(id=id,use=u,output_type=o,control=c,depends_on=explicit,dependencies=sorted(dep),**{"with":w,"with_json":compact(s["with"])}))
  seen.add(id);typ["steps."+id]=o
 outputs={}
 for k,v in f["outputs"].items():
  keys(v,("ref",),"output ref");r=v["ref"];need(r in typ,"unknown output ref");outputs[k]={"type":typ[r],"ref":r}
 return dict(title=f["name"],inputs=ins,outputs=outputs,steps=views)
def audit(root,asset,roster_path=None,ledger_path=None):
 root=root.resolve(strict=True)
 if roster_path is None and ledger_path is None:
  roster_path=root.parent/"atoms.json";ledger_path=root.parent/"AtomLoom-1948-StudioDocRepair-5416-Source.tsv"
 need(roster_path is not None and ledger_path is not None,"supply both roster and ledger")
 r=read(roster_path,2<<20);pins=(sha(r),sha(read(ledger_path,4<<20)))
 profiles={(ROSTER_SHA,LEDGER_SHA):1948,(ROSTER_1984_SHA,LEDGER_1984_SHA):1984}
 need(pins in profiles,"wrong reviewed roster/ledger")
 docs=parse(r);cat={x["name"]+"@"+x["version"]:x for x in docs};need(len(docs)==len(cat)==profiles[pins],"roster shape")
 idx=read(local(root,"examples/lab-cookbook-index.json"),1<<20);need(sha(idx)==INDEX_SHA,"wrong reviewed index");idx=parse(idx)
 data=parse(read(asset,8<<20));keys(data,("format","version","fixture_kind","labs"),"asset")
 need(data["format"]=="atomloom.studio.lab-cookbook" and type(data["version"]) is int and data["version"]==1 and data["fixture_kind"]=="synthetic","asset profile")
 need(len(idx["labs"])==len(data["labs"])==13,"lab count")
 ids=set();files=set();variants=wide_count=sections=steps=bindings=refs=literals=0;atoms=set()
 for l,d in zip(idx["labs"],data["labs"]):
  keys(d,("id","title","topic","summary","source_sha256","portable_sha256","plan_sha256","source","portable","inputs","outputs","atoms","sections","variants"),"lab")
  id=l["id"];need(id==d["id"] and id not in ids and l["title"]==d["title"],"lab identity/order");ids.add(id)
  for k in ("title","topic","summary"):need(type(d[k]) is str and d[k] and len(d[k])<=4096 and all(ord(c)>=32 for c in d[k]),"bad human metadata")
  pin(l["plan_sha256"]);need(l["plan_sha256"]==d["plan_sha256"],"plan pin mismatch")
  prefix="examples/"+id+"/";src=ref(root,l["source"],prefix);port=ref(root,l["portable"],prefix)
  for k,v in (("source",src),("portable",port)):
   need(d[k].encode("utf-8")==v and d[k+"_sha256"]==sha(v),"source/portable bytes changed");files.add(l[k]["path"])
  f=parse(port);defs=f.get("definitions",{});entry=f.get("entry",f)
  if "entry" in f:keys(f,("schema","entry","definitions"),"bundle")
  used=set();done={};ent=section(entry,defs,cat,done,set(),used)
  for k,v in sorted(defs.items()):
   need(k not in cat,"definition/native collision")
   if k not in done:done[k]=section(v,defs,cat,done,{k},used)
  expected_sections=[{"id":"entry",**ent}]+[{"id":k,**done[k]} for k in sorted(defs)]
  need(equal(d["sections"],expected_sections),"typed section/step graph mismatch "+id)
  need(equal(d["inputs"],ent["inputs"]) and equal(d["outputs"],ent["outputs"]),"entry ports mismatch")
  need(d["atoms"]==sorted(used),"atom union/order mismatch");atoms|=used;sections+=len(expected_sections);steps+=sum(len(s["steps"]) for s in expected_sections)
  for sec in expected_sections:
   for step in sec["steps"]:
    for binding in step["with"].values():
     bindings+=1
     if "ref" in binding:refs+=1
     else:literals+=1
  need(len(l["variants"])==len(d["variants"]),"variant count");seen=set()
  for a,v in zip(l["variants"],d["variants"]):
   keys(v,("id","workspace_sha256","expected_sha256","workspace","expected"),"variant")
   need(a["id"]==v["id"] and a["id"] not in seen,"variant ordering");seen.add(a["id"])
   w=ref(root,a["workspace"],prefix);expected=ref(root,a["expected"],prefix)
   for k,raw in (("workspace",w),("expected",expected)):
    need(v[k].encode("utf-8")==raw and v[k+"_sha256"]==sha(raw),"raw variant bytes drift");files.add(a[k]["path"])
   workspace=parse(w);keys(workspace,("format","version","formula","inputs"),"workspace")
   need(workspace["format"]=="atomloom.studio.workspace" and type(workspace["version"]) is int and workspace["version"]==1,"workspace profile")
   need(workspace["formula"].encode("utf-8")==src,"workspace Loom differs")
   inp=parse(workspace["inputs"]);out=parse(expected)
   check_values(ent["inputs"],inp);check_values({k:v["type"] for k,v in ent["outputs"].items()},out)
   ip=a["workspace"]["path"].replace("/workspace","/input")
   if (root/ip).is_file():need(read(local(root,ip),4<<20)==workspace["inputs"].encode("utf-8"),"external sample input differs")
   wide_count+=wide(inp)+wide(out);variants+=1
 need(variants==41 and len(files)==108,"artifact counts")
 return dict(labs=len(ids),typed_bindings=bindings,reference_bindings=refs,literal_bindings=literals,workspaces=variants,pinned_source_portable_workspace_expected_files=len(files),sections=sections,steps=steps,unique_builtin_pure_selectors=len(atoms),input_expected_int64_outside_js_safe_range=wide_count,plan_sha256="exact index pins only; no native recomputation",execution="not performed")
def main():
 parser=argparse.ArgumentParser(description=__doc__);parser.add_argument("tree",type=Path);parser.add_argument("asset",type=Path);parser.add_argument("--roster",type=Path);parser.add_argument("--ledger",type=Path);a=parser.parse_args()
 need(compact(parse("[-9223372036854775808,9223372036854775807]"))=="[-9223372036854775808,9223372036854775807]","int64 parser self-check")
 print(json.dumps(audit(a.tree,a.asset,a.roster,a.ledger),sort_keys=True))
if __name__=="__main__":
 try:main()
 except (AuditError,KeyError,ValueError,TypeError,AttributeError,OSError,UnicodeError) as exc:
  print("Static cookbook verification refused: "+str(exc),file=sys.stderr);sys.exit(1)
