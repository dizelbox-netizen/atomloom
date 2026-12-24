"""Independent exact saved JSON, route-language and byte reconstruction oracles."""
import base64
import copy
import itertools
import json
import random
import subprocess
import sys
import tempfile
from pathlib import Path

ids=["merge","merge_plan","ordered","rollback","intersections","dispatch","exclusives","fragments"]
ops=["json.apply_saved_merge_patch","json.build_representable_merge_patch","json.apply_ordered_saved_patch",
 "json.invert_ordered_saved_patch","api.audit_route_table_intersections","api.dispatch_decoded_route_table",
 "api.synthesize_exclusive_route_paths","http.reassemble_saved_byte_fragments"]
ports=[dict(document="string",patch="string"),dict(before="string",after="string"),dict(document="string",patch="string"),dict(document="string",patch="string"),
 dict(routes="records"),dict(routes="records",method="string",segments="array"),dict(routes="records"),dict(total_bytes="int64",fragments="records")]
outputs=["object","object","object","object","records","object","records","object"]
def canonical(v):
 s=json.dumps(v,ensure_ascii=False,separators=(",",":"),sort_keys=True)
 for k in "<>&\u2028\u2029":s=s.replace(k,"\\u%04x"%ord(k))
 return s
def eq(a,b):
 if type(a) is not type(b):return False
 if isinstance(a,dict):return a.keys()==b.keys() and all(eq(a[k],b[k]) for k in a)
 if isinstance(a,list):return len(a)==len(b) and all(eq(x,y) for x,y in zip(a,b))
 return a==b
def merge_value(a,p):
 if not isinstance(p,dict):return copy.deepcopy(p)
 a=copy.deepcopy(a) if isinstance(a,dict) else {}
 return {**{k:v for k,v in a.items() if k not in p},
         **{k:merge_value(a.get(k),v) for k,v in p.items() if v is not None}}
def merge(document,patch):
 d=merge_value(json.loads(document),json.loads(patch))
 return dict(document=d,document_json=canonical(d))
def pointer(p):return "".join("/"+k.replace("~","~0").replace("/","~1") for k in p)
def build_merge(before,after):
 a,b=json.loads(before),json.loads(after);impossible=[]
 def build(a,b,path):
  if type(b) is not dict:return b
  a=a if type(a) is dict else {}
  result={k:None for k in a.keys()-b.keys()}
  for k,v in sorted(b.items()):
   if k in a and eq(v,a[k]):continue
   if v is None:impossible.append(pointer(path+[k]))
   else:result[k]=build(a.get(k),v,path+[k])
  return result
 r=build(a,b,[])
 if impossible:return dict(representable=False,patch=None,patch_json=None,unrepresentable_paths=impossible)
 assert eq(merge_value(a,r),b)
 return dict(representable=True,patch=r,patch_json=canonical(r),unrepresentable_paths=[])
def tokens(path):
 return [] if path=="" else [x.replace("~1","/").replace("~0","~") for x in path[1:].split("/")]
def get(root,p):
 for k in p:root=root[int(k)] if type(root) is list else root[k]
 return root
def patch_value(doc,ops):
 root=copy.deepcopy(doc);undo=[]
 def primitive(op,path,value=None):
  nonlocal root
  p=tokens(path);v=copy.deepcopy(value)
  if not p:
   undo.insert(0,dict(op="replace",path="",value=copy.deepcopy(root)));root=v;return
  parent=get(root,p[:-1]);k=p[-1]
  if isinstance(parent,list):
   i=len(parent) if k=="-" else int(k);actual=pointer(p[:-1]+[str(i)])
   if op=="add":parent.insert(i,v);undo.insert(0,dict(op="remove",path=actual))
   elif op=="remove":undo.insert(0,dict(op="add",path=actual,value=copy.deepcopy(parent.pop(i))))
   else:undo.insert(0,dict(op="replace",path=actual,value=copy.deepcopy(parent[i])));parent[i]=v
  else:
   if op=="remove":undo.insert(0,dict(op="add",path=path,value=copy.deepcopy(parent.pop(k))))
   else:
    undo.insert(0,dict(op="replace",path=path,value=copy.deepcopy(parent[k])) if k in parent else dict(op="remove",path=path))
    parent[k]=v
 for r in ops:
  op,path=r["op"],r["path"]
  if op=="test":assert eq(get(root,tokens(path)),r["value"]);continue
  if op in ("move","copy"):
   value=copy.deepcopy(get(root,tokens(r["from"])))
   if op=="move":
    if tokens(path)==tokens(r["from"]):continue
    primitive("remove",r["from"])
   primitive("add",path,value)
  else:primitive(op,path,r.get("value"))
 return root,undo
def ordered(document,patch):
 p=json.loads(patch);d,_=patch_value(json.loads(document),p)
 return dict(document=d,document_json=canonical(d),operation_count=len(p))
def inverse(document,patch):
 original=json.loads(document);p=json.loads(patch);d,undo=patch_value(original,p)
 restored,_=patch_value(d,undo);assert eq(restored,original)
 # An inverse root replacement can be required only by a real primitive
 # root mutation (including move/copy to root), not by an unrelated edit.
 assert all(r["path"]!="" for r in undo) or any(r["path"]=="" and r["op"]!="test" for r in p)
 return dict(document=d,document_json=canonical(d),operation_count=len(p),inverse=undo,inverse_json=canonical(undo))
def param(name,*values):return dict(name=name,values=list(values))
def route(id,method,priority,tail,*segments):return dict(id=id,method=method,priority=priority,tail=tail,segments=list(segments))
def domain(r,i):
 if i>=len(r["segments"]):return None
 s=r["segments"][i]
 return [s] if isinstance(s,str) else sorted(s["values"]) or None
def length_ok(r,n):return n==len(r["segments"]) or r["tail"] and n>=len(r["segments"])
def matches(r,method,path):
 return r["method"]==method and length_ok(r,len(path)) and all(domain(r,i) is None or s in domain(r,i) for i,s in enumerate(path))
def other(set_):
 return next("~"+str(i) for i in itertools.count() if "~"+str(i) not in set_)
def exhaustive_language(rs,method):
 # For small fixtures choose the finite alphabet of every mentioned segment
 # plus a distinct representative for all unmentioned values; enumerate
 # every word through maximum prefix+1 (nothing new beyond for tail rules).
 rs=[r for r in rs if r["method"]==method]
 vals={v for r in rs for i in range(len(r["segments"])) for v in (domain(r,i) or [])};vals.add(other(vals))
 return [w for n in range(max((len(r["segments"]) for r in rs),default=0)+2) for w in itertools.product(sorted(vals),repeat=n)]
def intersections(routes):
 out=[]
 for i,a in enumerate(routes):
  for b in routes[i+1:]:
   method=a["method"]
   if method!=b["method"]:continue
   universe=exhaustive_language([a,b],method)
   l={w for w in universe if matches(a,method,w)};r={w for w in universe if matches(b,method,w)}
   inter=l&r;witness=None
   if inter:
    n=min(map(len,inter));witness=[]
    for pos in range(n):
     x,y=domain(a,pos),domain(b,pos)
     witness.append("0" if x is None and y is None else min((set(x)&set(y)) if x is not None and y is not None else x or y))
    assert matches(a,method,witness) and matches(b,method,witness)
   out.append(dict(left=a["id"],right=b["id"],method=method,overlap=bool(inter),witness=witness,left_subset_of_right=l<=r,right_subset_of_left=r<=l))
 return out
def dispatch(routes,method,segments):
 rows=[]
 for r in routes:
  if matches(r,method,segments):
   c={s["name"]:segments[i] for i,s in enumerate(r["segments"]) if type(s) is dict}
   rows.append(dict(id=r["id"],priority=r["priority"],captures=c,tail=segments[len(r["segments"]):]))
 top=[r["id"] for r in rows if r["priority"]==max(x["priority"] for x in rows)] if rows else []
 return dict(matches=rows,top_priority_ids=top,winner=top[0] if len(top)==1 else None,ambiguous=len(top)>1)
def exclusives(routes):
 out=[]
 for a in routes:
  method=a["method"];competitors=[r for r in routes if r is not a and r["method"]==method]
  universe=exhaustive_language([a]+competitors,method)
  has=any(matches(a,method,w) and not any(matches(r,method,w) for r in competitors) for w in universe)
  witness=None
  # Brute search of each positional partition instead of a state-mask memo.
  lengths=[len(a["segments"])] if not a["tail"] else range(len(a["segments"]),max(len(r["segments"]) for r in [a]+competitors)+2)
  for n in lengths:
   cand=[]
   for i in range(n):
    d=domain(a,i)
    if d is None:
     vals={v for r in competitors if length_ok(r,n) for v in (domain(r,i) or [])};vals.add(other(vals));d=sorted(vals)
    cand.append(d)
   witness=next((list(w) for w in itertools.product(*cand) if not any(matches(r,method,w) for r in competitors)),None)
   if witness is not None:break
  assert has==(witness is not None)
  if has:assert matches(a,method,witness)
  out.append(dict(id=a["id"],method=method,exclusive=has,segments=witness))
 return out
def fragment(offset,s):return dict(offset=offset,data_base64=base64.b64encode(s).decode())
def fragments(total_bytes,fragments):
 observed=[set() for _ in range(total_bytes)]
 for r in fragments:
  for i,v in enumerate(base64.b64decode(r["data_base64"])):observed[i+r["offset"]].add(v)
 def ranges(test):
  hits=[i for i,v in enumerate(observed) if test(v)];rows=[]
  for _,group in itertools.groupby(enumerate(hits),lambda x:x[1]-x[0]):
   a=[x[1] for x in group];rows.append(dict(start=a[0],end=a[-1]+1))
  return rows
 missing,conflicts=ranges(lambda v:not v),ranges(lambda v:len(v)>1)
 complete=not missing and not conflicts
 return dict(complete=complete,total_bytes=total_bytes,covered_bytes=sum(bool(v) for v in observed),missing_ranges=missing,
             conflict_ranges=conflicts,data_base64=base64.b64encode(bytes(next(iter(v)) for v in observed)).decode() if complete else None)
oracles=[merge,build_merge,ordered,inverse,intersections,dispatch,exclusives,fragments]
before=canonical({"service":{"version":1,"limit":5,"keep":None},"items":[1,2]})
target=canonical({"service":{"version":2,"limit":5,"keep":None},"items":[1,2],"mode":"review"})
plan=build_merge(before,target)
patch=canonical([dict(op="test",path="/service/version",value=2),dict(op="move",**{"from":"/items/0"},path="/items/-"),
                 dict(op="copy",**{"from":"/service"},path="/previous"),dict(op="replace",path="/service/limit",value=9)])
routes=[route("literal","GET",2,False,"items","new"),route("enum","GET",1,False,"items",param("id","new","old")),
 route("wild","GET",1,True,"items",param("id")),route("post","POST",3,False,"items")]
sample=[dict(document=before,patch=plan["patch_json"]),dict(before=before,after=target),dict(document=target,patch=patch),
 dict(document=target,patch=patch),dict(routes=routes),dict(routes=routes,method="GET",segments=["items","old"]),
 dict(routes=routes),dict(total_bytes=6,fragments=[fragment(2,b"cdef"),fragment(0,b"abc")])]
def strict(got,want):assert eq(got,want),(got,want)
def bundle():
 inputs={};data={};steps=[];lines=[];outs={};expected={}
 def add(id,op,bindings,expect):
  enc=lambda x:dict(ref=x) if isinstance(x,str) and (x.startswith("steps.") or x.startswith("inputs.")) else dict(value=x)
  arg=lambda x:"$"+x if isinstance(x,str) and (x.startswith("steps.") or x.startswith("inputs.")) else json.dumps(x,ensure_ascii=False)
  steps.append(dict(id=id,use=op+"@1.0.0",**{"with":{k:enc(v) for k,v in bindings.items()}}))
  lines.append("let "+id+" = "+op+"@1.0.0("+", ".join(k+" = "+arg(v) for k,v in bindings.items())+");")
  outs[id]=dict(ref="steps."+id);expected[id]=expect
 def inp(k,t,v):inputs[k]=t;data[k]=v;return "inputs."+k
 add("merge_plan",ops[1],dict(before=inp("before","string",before),after=inp("target","string",target)),plan)
 add("merge_patch_json","object.get_string",dict(object="steps.merge_plan",field="patch_json"),plan["patch_json"])
 a=merge(**sample[0]);add("merge",ops[0],dict(document="inputs.before",patch="steps.merge_patch_json"),a)
 add("merged_json","object.get_string",dict(object="steps.merge",field="document_json"),a["document_json"])
 q=inp("ordered_patch","string",patch)
 add("ordered",ops[2],dict(document="steps.merged_json",patch=q),ordered(**sample[2]))
 inv=inverse(**sample[3]);add("rollback",ops[3],dict(document="steps.merged_json",patch=q),inv)
 add("changed_json","object.get_string",dict(object="steps.rollback",field="document_json"),inv["document_json"])
 add("inverse_json","object.get_string",dict(object="steps.rollback",field="inverse_json"),inv["inverse_json"])
 add("restored",ops[2],dict(document="steps.changed_json",patch="steps.inverse_json"),ordered(inv["document_json"],inv["inverse_json"]))
 r=inp("routes","records",routes)
 add("intersections",ops[4],dict(routes=r),intersections(routes))
 add("dispatch",ops[5],dict(routes=r,method=inp("method","string","GET"),segments=inp("segments","array",["items","old"])),dispatch(**sample[5]))
 add("exclusives",ops[6],dict(routes=r),exclusives(routes))
 add("fragments",ops[7],dict(total_bytes=inp("total_bytes","int64",6),fragments=inp("fragments","records",sample[7]["fragments"])),fragments(**sample[7]))
 text="loom 1;\nformula web_contract55;\n"+"".join(f"input {k}: {v};\n" for k,v in inputs.items())+"\n".join(lines)+"\n"+"".join(f"output {k} = $steps.{k};\n" for k in outs)
 return dict(schema=1,name="web_contract55",inputs=inputs,steps=steps,outputs=outs),text,data,expected
def main():
 cli=Path(sys.argv[1]).resolve(strict=True);rng=random.Random(552030);count=refused=0
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);j=p/"f.json";t=p/"f.loom";q=p/"input.json"
  def run(i,inp,reject=False,expected=None):
   nonlocal count,refused
   op=ops[i]+"@1.0.0";ps=ports[i]
   j.write_text(json.dumps(dict(schema=1,name="probe",inputs=ps,steps=[dict(id="r",use=op,**{"with":{k:dict(ref="inputs."+k) for k in ps}})],outputs=dict(report=dict(ref="steps.r")))))
   t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ps.items())+"let r = "+op+"("+",".join(k+"=$inputs."+k for k in ps)+");\noutput report=$steps.r;\n")
   q.write_text(json.dumps(inp,ensure_ascii=False))
   rs=[subprocess.run([cli,cmd,f,"--input",q],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for cmd,f in (("run",j),("run-text",t))]
   if reject:
    assert all(r.returncode==1 and not r.stdout.strip() for r in rs),(i,inp,[(r.returncode,r.stderr,r.stdout) for r in rs]);refused+=1;return
   assert all(r.returncode==0 and not r.stderr for r in rs),(i,inp,[r.stderr for r in rs]);assert rs[0].stdout==rs[1].stdout
   got=json.loads(rs[0].stdout)["report"];strict(got,oracles[i](**inp) if expected is None else expected);count+=1;return got
  for i,s in enumerate(sample):run(i,s)
  vals=[None,True,False,0,1,-(2**63),2**63-1,"é<&>","",[],[None],{},{"x":None},{"x":1},{"x":{"z":None}}]
  for trial in range(12):
   a=rng.choice(vals);b=rng.choice(vals);p=rng.choice(vals)
   run(0,dict(document=canonical(a),patch=canonical(p)))
   got=run(1,dict(before=canonical(a),after=canonical(b)))
   if got["representable"]:strict(run(0,dict(document=canonical(a),patch=got["patch_json"]))["document"],b)
   # Every generated patch mutates arrays and independent copies of actual data.
   original=canonical({"a":[rng.choice(vals) for _ in range(3)],"x":rng.choice(vals)})
   moves=[dict(op="move",**{"from":"/a/0"},path="/a/-"),dict(op="copy",**{"from":"/a/1"},path="/x"),
          dict(op="add",path="/a/1",value=rng.choice(vals)),dict(op="replace",path="/a/2",value=rng.choice(vals)),dict(op="remove",path="/a/0")]
   s=dict(document=original,patch=canonical(moves));run(2,s);r=run(3,s)
   strict(run(2,dict(document=r["document_json"],patch=r["inverse_json"]))["document"],json.loads(original))
   rs=[]
   for route_index in range(rng.randrange(1,5)):
    seg=[rng.choice(["a","b",param("p"+str(i)),param("p"+str(i),"a","b")]) for i in range(rng.randrange(0,3))]
    rs.append(route("r"+str(route_index),rng.choice(["GET","POST"]),rng.randrange(-2,3),rng.choice([False,True]),*seg))
   run(4,dict(routes=rs));run(5,dict(routes=rs,method="GET",segments=[rng.choice(["a","b","c"]) for _ in range(rng.randrange(0,4))]));run(6,dict(routes=rs))
   total=8;fr=[]
   for _ in range(rng.randrange(0,6)):
    start=rng.randrange(total);size=rng.randrange(1,total-start+1);fr.append(fragment(start,bytes(rng.randrange(3) for _ in range(size))))
   run(7,dict(total_bytes=total,fragments=fr))
  # Exhaustive representability of one-level target values against a tiny
  # alphabet of candidate merge patches. Root/object cases and null presence
  # are distinct; existence of any candidate is the oracle, not roundtrip alone.
  objects=[{},{"x":None},{"x":0},{"x":1},{"x":{"y":None}},{"x":{"y":1}},0,None,[None]]
  patches=objects+[{"x":{"y":None}},{"x":{"y":0}},{"x":{"y":1}}]
  for a,b in itertools.product(objects,repeat=2):
   oracle=any(eq(merge_value(a,p),b) for p in patches)
   assert build_merge(canonical(a),canonical(b))["representable"]==oracle,(a,b)
   assert run(1,dict(before=canonical(a),after=canonical(b)))["representable"]==oracle
  for a,b in [(None,{"x":None}),({"x":None},{"x":None}),({"x":{"y":None}},{"x":{"y":None,"z":1}}),({},None),({"x":1},{"x":None}),({},{"x":[None]})]:
   run(1,dict(before=canonical(a),after=canonical(b)))
  for a,p in [
   ({"a":{"b":1},"k":[]},[dict(op="move",**{"from":"/a/b"},path="")]),
   ([1,2],[dict(op="copy",**{"from":""},path="/-"),dict(op="replace",path="/0",value=-(2**63))]),
   ({"a/b":1,"~":0,"":None},[dict(op="move",**{"from":"/a~1b"},path="/"),dict(op="replace",path="/~0",value=2**63-1)]),
   (None,[dict(op="add",path="",value={"x":None}),dict(op="test",path="/x",value=None)]),
  ]:
   r=run(3,dict(document=canonical(a),patch=canonical(p)));strict(run(2,dict(document=r["document_json"],patch=r["inverse_json"]))["document"],a)
  for rs in [[route("root","GET",0,False),route("tail","GET",0,True)],
             [route("a","GET",0,False,param("x","a")),route("b","GET",0,False,param("x","b")),route("union","GET",0,False,param("x","a","b"))],
             [route("wide","GET",0,True,param("p")),route("a","GET",0,True,"a"),route("b","GET",0,False,"~0")]]:
   run(4,dict(routes=rs));run(6,dict(routes=rs))
  raw=bytes(range(256))*1024
  run(7,dict(total_bytes=len(raw),fragments=[fragment(0,raw[:131072]),fragment(65536,raw[65536:])]))
  run(7,dict(total_bytes=0,fragments=[]))
  # Priority extrema, and a tail route whose exclusive shortest path has
  # length 9 because all lengths 0..8 are covered by other routes.
  rs=[route("low","GET",-(2**63),True),route("high","GET",2**63-1,True)]
  run(5,dict(routes=rs,method="GET",segments=["x"]))
  rs=[route("tail","GET",0,True)]+[route("fixed"+str(n),"GET",0,False,*[param("p"+str(i)) for i in range(n)]) for n in range(9)]
  result=run(6,dict(routes=rs));assert result[0]["exclusive"] and len(result[0]["segments"])==9
  # Full aggregate decoded limit, order-independent conflict evidence, and
  # the exact combined range-count boundary.
  parts=[fragment(0,b"ab"),fragment(1,b"xy"),fragment(4,b"z")]
  first=run(7,dict(total_bytes=5,fragments=parts))
  strict(run(7,dict(total_bytes=5,fragments=parts[::-1])),first)
  cap=fragment(0,raw);run(7,dict(total_bytes=len(raw),fragments=[cap]*4))
  alternate=bytes([1,0])*4096
  run(7,dict(total_bytes=len(alternate),fragments=[fragment(0,bytes(len(alternate))),fragment(0,alternate)]))
  run(7,dict(total_bytes=len(raw),fragments=[cap]*4+[fragment(0,b"x")]),True)
  overflow=bytes([1,0])*4097
  run(7,dict(total_bytes=len(overflow),fragments=[fragment(0,bytes(len(overflow))),fragment(0,overflow)]),True)
  # Canonical escaped pointer boundary: - is one byte, actual array
  # append ordinal 10 is two. Forward operation is valid at 4096, but
  # no inverse may claim success with a 4097-byte generated target.
  for n in (4095,4096):
   parts=["/"*511+"x","b"*1023,"c"*1023,"d"*(1020+n-4095)]
   path=pointer(parts)+"/-";assert len(path)==n
   root=list(range(10))
   for k in reversed(parts):root={k:root}
   root["source"]=77
   for op in ("add","copy","move"):
    row=dict(op=op,path=path)
    if op=="add":row["value"]=99
    else:row["from"]="/source"
    s=dict(document=canonical(root),patch=canonical([row]))
    run(2,s)
    if n==4096:run(3,s,True)
    else:
     got=run(3,s)
     assert len(got["inverse"][0]["path"])==4096 and got["inverse"][0]["path"].endswith("/10")
     strict(run(2,dict(document=got["document_json"],patch=got["inverse_json"]))["document"],root)
  bad=[
   (0,dict(document='{"x":1,"x":2}',patch="{}")),(0,dict(document="1.0",patch="{}")),
   (0,dict(document="{}",patch="1e0")),(1,dict(before="{}",after="9223372036854775808")),
   (2,dict(document="[]",patch='[{"op":"add","path":"/01","value":2}]')),
   (2,dict(document="{}",patch='[{"op":"remove","path":""}]')),
   (2,dict(document='{"x":1}',patch='[{"op":"test","path":"/x","value":true}]')),
   (2,dict(document='{"x":{}}',patch='[{"op":"move","from":"/x","path":"/x/z"}]')),
   (2,dict(document='{"x":[1]}',patch='[{"op":"replace","path":"/x/-","value":2}]')),
   (2,dict(document='{}',patch='[{"op":"add","path":"/x/y","value":2}]')),
   (2,dict(document='{}',patch='[{"op":"add","path":"/~2","value":2}]')),
   (3,dict(document="{}",patch='[{"op":"add","path":"/x","value":2,"extra":1}]')),
   (3,dict(document="{}",patch=canonical([dict(op="test",path="",value={})]*129))),
   (4,dict(routes=[route("x","get",0,False)])),(4,dict(routes=[route("x","GET",0,False,".")])) ,
   (4,dict(routes=[route("x","GET",0,False),route("x","POST",0,False)])),
   (5,dict(routes=[],method="GET",segments=["%2F"])),(5,dict(routes=[],method="GET",segments=[""])),
   (6,dict(routes=[route("x","GET",0,False,param("p","a","a"))])),
   (6,dict(routes=[route("x","GET",0,False,param("p"),param("p"))])),
   (6,dict(routes=[route("r"+str(i),"GET",0,False) for i in range(13)])),
   (7,dict(total_bytes=1,fragments=[dict(offset=0,data_base64="YR==")])),
   (7,dict(total_bytes=1,fragments=[fragment(1,b"x")])),
   (7,dict(total_bytes=262145,fragments=[])),
   (7,dict(total_bytes=1,fragments=[dict(offset=0,data_base64="YQ==\n")])),
  ]
  for i,s in bad:run(i,s,True)
  here=Path(__file__).parent;jj,tt,dd,ee=bundle()
  strict(json.loads((here/"formula.json").read_text()),jj);assert (here/"formula.loom").read_text()==tt
  strict(json.loads((here/"input.json").read_text()),dd);strict(json.loads((here/"expected.json").read_text()),ee)
  rs=[subprocess.run([cli,cmd,here/f,"--input",here/"input.json"],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for cmd,f in (("run","formula.json"),("run-text","formula.loom"))]
  assert all(r.returncode==0 and not r.stderr for r in rs) and rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout),ee)
 print(f"{count} positive oracle cases, {refused} whole refusals, both DSL; 81 exhaustive native merge-patch representability pairs; composed 13-step web contract lab")
if __name__=="__main__":main()
