"""Independent synthetic messaging contract oracles, no actual messaging."""
import itertools,json,sys,tempfile,subprocess,random
from pathlib import Path
P=Path(__file__).parent
OPS=[
("match","messaging.match_bounded_mqtt_topic_filters",dict(topic="string",filters="array"),"m123Match"),
("inclusion","messaging.bounded_mqtt_filter_inclusion_witness",dict(subset="string",superset="string"),"m123Inclusion"),
("retained","messaging.replay_declared_retained_message_snapshot",dict(events="records"),"m123Retained"),
("qos","messaging.audit_saved_sender_qos_packet_lifecycle",dict(events="records"),"m123QoS"),
("assignment","messaging.minimum_move_partition_target_assignment_int",dict(owners="array",targets="array"),"m123Assignment"),
("visibility","messaging.replay_declared_queue_visibility_receipts_int",dict(messages="records",events="records",visibility="int64"),"m123Visibility"),
("outbox","messaging.audit_declared_outbox_commit_delivery_int",dict(transactions="records",messages="records",observations="records"),"m123Outbox"),
("ack","messaging.replay_contiguous_partition_ack_frontiers_int",dict(partitions="records",acks="records"),"m123Ack"),
("dedup","messaging.replay_fixed_expiry_message_dedup_int",dict(events="records",ttl="int64"),"m123Dedup"),
("fanout","messaging.plan_declared_shared_subscription_fanout",dict(subscriptions="records",topics="array"),"m123Fanout"),
("fence","messaging.audit_generation_fenced_partition_commits_int",dict(events="records"),"m123Fence")]
def exact(a,b):
 assert type(a) is type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:exact(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):exact(x,y)
 else:assert a==b,(a,b)
def matches(f,t):
 f=f.split("/");t=t.split("/")
 if t[0].startswith("$") and f[0] in ("+","#"):return False
 tail=f[-1]=="#";prefix=f[:-1] if tail else f
 if len(t)<len(prefix) or (not tail and len(t)!=len(prefix)):return False
 return all(x=="+" or x==y for x,y in zip(prefix,t))
def match(d):return dict(matching_ordinals=[i for i,f in enumerate(d["filters"]) if matches(f,d["topic"])])
def inclusion(d):
 a=d["subset"].split("/");b=d["superset"].split("/");lit={""}|{x for f in (a,b) for x in f if x not in ("+","#")}
 for pre in ("x","$x"):
  lit.add(next(pre+str(i) for i in itertools.count() if pre+str(i) not in lit))
 alphabet=sorted(lit)
 # Length-specific product language, directly construct minimum counterexample
 # by violating one superset position or its length (no automaton traversal).
 def allowed(f,n):
  tail=f[-1]=="#";p=f[:-1] if tail else f
  if len(p)>n or not tail and len(p)!=n:return None
  out=[]
  for j in range(n):
   pat=p[j] if j<len(p) else "#";s=[v for v in alphabet if pat in ("+","#") or v==pat]
   if j==0 and f[0] in ("+","#"):s=[v for v in s if not v.startswith("$")]
   if n==1:s=[v for v in s if v]
   if not s:return None
   out.append(s)
  return out
 for n in range(1,9):
  A=allowed(a,n);B=allowed(b,n)
  if A is None:continue
  candidates=[]
  if B is None:candidates.append(tuple(x[0] for x in A))
  else:
   for j in range(n):
    bad=sorted(set(A[j])-set(B[j]))
    if bad:candidates.append(tuple(bad[0] if i==j else s[0] for i,s in enumerate(A)))
  if candidates:
   t="/".join(min(candidates));assert matches(d["subset"],t) and not matches(d["superset"],t);return dict(included=False,witness=t)
 return dict(included=True,witness=None)
def retained(d):
 events=d["events"];last={x["topic"]:i for i,x in enumerate(events)}
 return dict(retained=[dict(topic=t,payload=events[i]["payload"],ordinal=i) for t,i in sorted(last.items()) if events[i]["kind"]=="put"])
def qos(d):
 pending={};rows=[]
 transition={(1,"published","puback"):"completed",(2,"published","pubrec"):"received",(2,"received","pubrel"):"released",(2,"released","pubcomp"):"completed"}
 for i,x in enumerate(d["events"]):
  k=x["id"];kind=x["kind"];p=pending.get(k);s="unexpected"
  if p is None:
   if kind=="publish":pending[k]=dict(id=k,qos=x["qos"],digest=x["digest"],phase="published");s="opened"
  elif (p["qos"],p["digest"])!=(x["qos"],x["digest"]):s="identity_conflict"
  else:
   key=(p["qos"],p["phase"],kind)
   if key in transition:
    z=transition[key]
    if z=="completed":del pending[k];s=z
    else:p["phase"]=z;s="advanced"
   elif (kind=="publish" and p["phase"]=="published") or key in [(2,"received","pubrec"),(2,"released","pubrec"),(2,"released","pubrel")]:s="repeat"
  rows.append(dict(ordinal=i,status=s))
 return dict(events=rows,pending=[pending[k] for k in sorted(pending)])
def assignment(d):
 a=d["owners"];t=d["targets"]
 # Enumerate feasible assignments for tiny oracle vectors. Tie convention retains
 # earliest currently assigned partition for each owner, then fills holes lexically.
 possible=[x for x in itertools.product(range(len(t)),repeat=len(a)) if all(x.count(i)==v for i,v in enumerate(t))]
 def key(x):
  moved=sum(v>=0 and v!=w for v,w in zip(a,x));keep=tuple(0 if v>=0 and v==w else 1 for v,w in zip(a,x));return moved,keep,x
 x=min(possible,key=key)
 return dict(owners=list(x),moved=key(x)[0],newly_assigned=a.count(-1))
def visibility(d):
 msg={x["id"]:dict(ready=x["ready"],lease=None,done=False) for x in d["messages"]};used=set();rows=[];ttl=d["visibility"]
 for i,x in enumerate(d["events"]):
  t=x["at"];v=msg.get(x["id"]);r=x["receipt"];k=x["kind"]
  if v is None:s="unknown_message"
  elif v["done"]:s="already_acked"
  else:
   if v["lease"] is not None and t>=v["lease"][1]:v["lease"]=None
   if k=="claim":
    if r in used:s="receipt_reused"
    elif t<v["ready"] or v["lease"] is not None:s="not_visible"
    else:s="claimed";v["lease"]=(r,t+ttl);used.add(r)
   elif v["lease"] is None or v["lease"][0]!=r:s="stale_receipt"
   elif k=="ack":s="acked";v["done"]=True;v["lease"]=None
   else:s="released";v["lease"]=None;v["ready"]=t
  rows.append(dict(ordinal=i,status=s))
 t=d["events"][-1]["at"];out=[]
 for k,v in sorted(msg.items()):
  s="visible";r=z=None
  if v["done"]:s="acked"
  elif t<v["ready"]:s="not_ready"
  elif v["lease"] and t<v["lease"][1]:s="leased";r,z=v["lease"]
  out.append(dict(id=k,status=s,receipt=r,deadline=z))
 return dict(events=rows,messages=out,as_of=t)
def outbox(d):
 tx={x["tx"]:x for x in d["transactions"]};msgs={x["id"]:x for x in d["messages"]};pub=set();ack=set();rows=[]
 for i,x in enumerate(d["observations"]):
  k=x["id"];v=msgs.get(k);s="unknown_message"
  if v:
   z=tx.get(v["tx"])
   if v["digest"]!=x["digest"]:s="digest_conflict"
   elif z is None:s="unknown_transaction"
   elif z["decision"]!="commit" or x["at"]<z["at"]:s="no_commit_evidence"
   elif x["kind"]=="publish":s="repeat_publish" if k in pub else "published";pub.add(k)
   elif k not in pub:s="ack_without_publish"
   else:s="repeat_ack" if k in ack else "acked";ack.add(k)
  rows.append(dict(ordinal=i,status=s))
 final=[]
 for k,v in msgs.items():
  z=tx.get(v["tx"]);s="unknown_transaction" if z is None else "aborted" if z["decision"]=="abort" else "ack_evidence" if k in ack else "published_unacked" if k in pub else "pending";final.append(dict(id=k,status=s))
 return dict(observations=rows,messages=final)
def ack(d):
 parts={x["partition"]:x for x in d["partitions"]};seen={k:set() for k in parts};rows=[]
 def frontier(k):
  p=parts[k];return next((i for i in range(p["start"],p["end"]) if i not in seen[k]),p["end"])
 for i,x in enumerate(d["acks"]):
  k=x["partition"];o=x["offset"];p=parts.get(k);s="unknown_partition";n=None
  if p:
   if not p["start"]<=o<p["end"]:s="out_of_range"
   elif o in seen[k]:s="duplicate"
   else:s="accepted";seen[k].add(o)
   n=frontier(k)
  rows.append(dict(ordinal=i,status=s,next=n))
 return dict(acks=rows,partitions=[dict(partition=k,next=frontier(k),pending=sorted(x for x in seen[k] if x>=frontier(k)),complete=frontier(k)==p["end"]) for k,p in sorted(parts.items())])
def dedup(d):
 admitted=[];rows=[];ttl=d["ttl"]
 for i,x in enumerate(d["events"]):
  live=next((v for v in admitted[::-1] if v["key"]==x["key"] and v["at"]<=x["at"]<v["at"]+ttl),None)
  if live is None:s="accepted";admitted.append(x);live=x
  else:s="duplicate" if live["digest"]==x["digest"] else "conflict"
  rows.append(dict(ordinal=i,status=s,expiry=live["at"]+ttl))
 return dict(events=rows)
def fanout(d):
 subs=d["subscriptions"];last={};rows=[]
 for i,t in enumerate(d["topics"]):
  groups=sorted({s["group"] for s in subs if matches(s["filter"],t)});ordinary=[];shared=[]
  for g in groups:
   members=sorted({s["member"] for s in subs if s["group"]==g and matches(s["filter"],t)})
   if not g:ordinary=members
   else:
    z=next((u for u in members if u>last.get(g,"")),members[0]);last[g]=z;shared.append(dict(group=g,member=z))
  rows.append(dict(ordinal=i,ordinary=ordinary,shared=shared))
 return dict(deliveries=rows)
def fence(d):
 state={};rows=[]
 for i,x in enumerate(d["events"]):
  k=x["partition"];u=x["consumer"];g=x["generation"];kind=x["kind"];o=x["offset"]
  p=state.setdefault(k,dict(partition=k,owner=None,generation=0,offset=None));same=(p["owner"],p["generation"])==(u,g);s="fenced"
  if kind=="grant" and p["owner"] is None and g>p["generation"]:p.update(owner=u,generation=g);s="granted"
  elif kind=="grant" and same:s="repeat_grant"
  elif kind=="revoke" and same:p["owner"]=None;s="revoked"
  elif kind=="commit" and same:
   if p["offset"] is not None and o<p["offset"]:s="offset_regression"
   elif p["offset"]==o:s="repeat_commit"
   else:p["offset"]=o;s="committed"
  rows.append(dict(ordinal=i,status=s))
 return dict(events=rows,partitions=[state[k] for k in sorted(state)])
REF=[match,inclusion,retained,qos,assignment,visibility,outbox,ack,dedup,fanout,fence]
def fixture():
 return [
 dict(topic="site//temp",filters=["site/+/temp","site/#","#","site/+","$SYS/#"]),
 dict(subset="site/#",superset="site/+/temp"),
 dict(events=[dict(topic="a",kind="put",payload="x"),dict(topic="b",kind="put",payload="y"),dict(topic="a",kind="drop",payload=""),dict(topic="b",kind="put",payload="z")]),
 dict(events=[dict(id=1,qos=2,kind=k,digest="d") for k in ["publish","publish","pubrec","pubrel","pubrec","pubcomp","pubcomp"]]+[dict(id=1,qos=1,kind="publish",digest="e")]),
 dict(owners=[0,0,0,1,-1],targets=[2,2,1]),
 dict(messages=[dict(id="a",ready=0),dict(id="b",ready=9)],visibility=3,events=[dict(at=t,id="a",kind=k,receipt=r) for t,k,r in [(0,"claim","r1"),(3,"ack","r1"),(3,"claim","r2"),(4,"release","r2"),(4,"claim","r2"),(5,"claim","r3"),(6,"ack","r3")]]),
 dict(transactions=[dict(tx="t",decision="commit",at=2),dict(tx="u",decision="abort",at=1)],messages=[dict(id="a",tx="t",digest="d"),dict(id="b",tx="u",digest="e"),dict(id="c",tx="v",digest="f")],observations=[dict(id=i,kind=k,digest=d,at=t) for i,k,d,t in [("a","publish","d",1),("a","ack","d",2),("b","publish","e",2),("a","publish","d",2),("a","ack","d",3),("a","ack","d",4),("c","publish","f",4)]]),
 dict(partitions=[dict(partition="p",start=2,end=6)],acks=[dict(partition="p",offset=o) for o in [4,2,4,3,1,5]]),
 dict(ttl=3,events=[dict(key="k",digest=d,at=t) for d,t in [("a",0),("a",1),("b",2),("b",3),("a",4)]]),
 dict(subscriptions=[dict(member="a",group="",filter="site/#"),dict(member="a",group="g",filter="site/+"),dict(member="b",group="g",filter="site/#"),dict(member="c",group="g",filter="site/x")],topics=["site/x","site/y","site/x","site/x","$SYS/a"]),
 dict(events=[dict(partition="p",consumer=u,generation=g,at=i,kind=k,offset=o) for i,(u,g,k,o) in enumerate([("a",1,"grant",-1),("a",1,"commit",3),("b",2,"grant",-1),("a",1,"revoke",-1),("b",2,"grant",-1),("a",1,"commit",4),("b",2,"commit",2),("b",2,"commit",4)])])]
def examples():
 inputs={};ports={};steps=[];out={};source="loom 1;\nformula messaging_wave123;\n"
 for (name,op,ps,_),d,f in zip(OPS,fixture(),REF):
  for k,t in ps.items():key=name+"_"+k;inputs[key]=d[k];ports[key]=t;source+=f"input {key}: {t};\n"
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+name+"_"+k) for k in ps}}));out[name]=f(d)
 for name,op,ps,_ in OPS:source+=f"let {name} = {op}@1.0.0("+", ".join(k+"=$inputs."+name+"_"+k for k in ps)+");\n"
 for name,*_ in OPS:source+=f"output {name} = $steps.{name};\n"
 return inputs,dict(schema=1,name="messaging_wave123",inputs=ports,steps=steps,outputs={name:dict(ref="steps."+name) for name,*_ in OPS}),source,out
def cases():
 for i,d in enumerate(fixture()):yield i,d
 fs=["#","+","a","a/#","a/+","+/a","$SYS/#","$SYS/+","/","+/+","/#","a/b/#","a/b/c/d/e/f/g/h"]
 for a,b in itertools.product(fs,repeat=2):yield 1,dict(subset=a,superset=b)
 r=random.Random(123)
 for _ in range(8):
  yield 0,dict(topic=r.choice(["a","a/b","/","a//b","$SYS/a"]),filters=fs)
  yield 2,dict(events=[dict(topic=r.choice(["a","b","a/b"]),kind=k,payload="x" if k=="put" else "") for k in [r.choice(["put","drop"]) for j in range(8)]])
  yield 3,dict(events=[dict(id=r.randrange(1,3),qos=r.randrange(1,3),kind=r.choice(["publish","puback","pubrec","pubrel","pubcomp"]),digest=r.choice(["a","b"])) for j in range(10)])
  yield 4,dict(owners=[r.randrange(-1,3) for j in range(5)],targets=[2,1,2])
  yield 5,dict(messages=[dict(id="a",ready=0)],visibility=r.randrange(1,4),events=[dict(at=j,id="a",kind=r.choice(["claim","ack","release"]),receipt=r.choice(["a","b","c"])) for j in range(10)])
  z=fixture()[6];z["observations"]=[dict(id=r.choice(["a","b","c","d"]),kind=r.choice(["publish","ack"]),digest=r.choice(["d","e","f"]),at=j) for j in range(10)];yield 6,z
  yield 7,dict(partitions=[dict(partition="p",start=0,end=8)],acks=[dict(partition=r.choice(["p","q"]),offset=r.randrange(10)) for j in range(12)])
  yield 8,dict(ttl=r.randrange(1,5),events=[dict(key=r.choice(["a","b"]),digest=r.choice(["x","y"]),at=j//2) for j in range(12)])
  z=fixture()[9];z["topics"]=[r.choice(["site/x","site/y","a","site","$SYS/a"]) for j in range(12)];yield 9,z
  yield 10,dict(events=[dict(partition="p",consumer=r.choice(["a","b"]),generation=r.randrange(1,4),at=j,kind=k,offset=r.randrange(4) if k=="commit" else -1) for j,k in enumerate(r.choice(["grant","revoke","commit"]) for j in range(12))])
def refusals():
 for i,d in enumerate(fixture()):
  q=json.loads(json.dumps(d));q[next(iter(q))]=False;yield i,q
 yield 0,dict(topic="a",filters=["#/x"])
 yield 1,dict(subset="a/b/c/d/e/f/g/h/i",superset="#")
 yield 4,dict(owners=[0,0],targets=[1])
 yield 5,dict(messages=[],events=[],visibility=1)
 yield 8,dict(ttl=1,events=[dict(key="k",digest="d",at=2),dict(key="k",digest="d",at=1)])
def main():
 inputs,formula,source,out=examples()
 if sys.argv[1:]==["--write-fixtures"]:
  for k,v in (("input.json",inputs),("formula.json",formula),("expected.json",out)):(P/k).write_text(json.dumps(v,indent=2)+"\n")
  (P/"formula.loom").write_text(source);return
 exact(inputs,json.loads((P/"input.json").read_text()));exact(formula,json.loads((P/"formula.json").read_text()));exact(out,json.loads((P/"expected.json").read_text()));assert source==(P/"formula.loom").read_text()
 tests=[(i,d,REF[i](d)) for i,d in cases()];assert len(tests)==260
 # independently exhaust tiny concrete alphabet through 3 levels for every filter pair;
 # any reported inclusion cannot contradict a concrete counterexample.
 for a,b in itertools.product(["#","+","a","a/#","a/+","+/a","$SYS/#","/"],repeat=2):
  w=inclusion(dict(subset=a,superset=b));concrete=[ "/".join(t) for n in range(1,4) for t in itertools.product(["","a","b","$SYS"],repeat=n) if n>1 or any(t)]
  if w["included"]:assert all(not matches(a,t) or matches(b,t) for t in concrete)
 # Compare the constructive retain-first algorithm against exhaustive exact assignments.
 for owners in itertools.product((-1,0,1),repeat=3):
  for count in range(4):
   targets=[count,3-count];rem=targets[:];chosen=[None]*3
   for i,v in enumerate(owners):
    if v>=0 and rem[v]>0:chosen[i]=v;rem[v]-=1
   for i,v in enumerate(chosen):
    if v is None:j=next(k for k,n in enumerate(rem) if n);chosen[i]=j;rem[j]-=1
   assert chosen==assignment(dict(owners=list(owners),targets=targets))["owners"]
 print("independent 64 filter pairs x 83 concrete topics and 108 exhaustive assignment models")
 print(f"oracle-only {len(tests)} finite positives + bundle; native {len(tests)}/{len(list(refusals()))} planned")
 if sys.argv[1:]==["--oracle-only"]:return
 if len(sys.argv)!=2:raise SystemExit("provide exact native binary")
 exe=str(Path(sys.argv[1]).resolve(strict=True))
 def call(*args):return subprocess.run([exe,*map(str,args)],capture_output=True,timeout=60)
 a=call("run-text",P/"formula.loom","--input",P/"input.json");b=call("run",P/"formula.json","--input",P/"input.json")
 assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout;exact(json.loads(a.stdout),out)
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);i=p/"input.json";j=p/"formula.json";l=p/"formula.loom"
  for ix,d,w,bad in [(x,y,z,False) for x,y,z in tests]+[(x,y,None,True) for x,y in refusals()]:
   name,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name="messaging123_"+name,inputs=ports,steps=[dict(id="result",use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.result")))))
   l.write_text("loom 1; formula messaging123_"+name+"; "+"".join("input "+k+": "+v+"; " for k,v in ports.items())+"let result = "+op+"@1.0.0("+", ".join(k+"=$inputs."+k for k in ports)+"); output result=$steps.result;\n");i.write_text(json.dumps(d))
   a=call("run-text",l,"--input",i);b=call("run",j,"--input",i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print("native dual DSL PASS")
if __name__=="__main__":main()
