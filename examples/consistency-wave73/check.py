"""Independent finite database/replication consistency references."""
import itertools as it,json,random,subprocess,sys,tempfile
from pathlib import Path
OPS=["records.audit_view_serializability_int","records.audit_transaction_recovery_properties_int","records.audit_committed_snapshot_isolation_int","records.check_finite_history_linearizability_int","records.merge_observed_remove_set_states_int","records.merge_pn_counter_states_int","records.plan_consistent_ring_reassignment_int","records.audit_cross_configuration_quorum_intersections_int","records.audit_message_consistent_cut_int","records.audit_saved_raft_log_invariants_int","records.audit_session_read_guarantees_int"]
PORTS=[dict(transaction_count="int64",observations="records"),dict(transaction_count="int64",events="records"),dict(transactions="records"),dict(model="string",initial="array",operations="records"),dict(states="records"),dict(states="records"),dict(modulus="int64",old="records",new="records",replicas="int64"),dict(node_count="int64",old="object",new="object"),dict(process_lengths="array",cut="array",links="records"),dict(servers="records"),dict(events="records")]
def O(tx,k,kind):return dict(transaction=tx,key=k,kind=kind)
def W(tx,k):return O(tx,k,"write")
def R(tx,k,source):return dict(O(tx,k,"read"),source=source)
def End(tx,kind):return dict(transaction=tx,kind=kind)
def view(transaction_count,observations):
 def signature(order):
  reads={};writes={}
  for i in order:
   o=observations[i];k=o["key"]
   if o["kind"]=="read":reads[i]=writes.get(k,-1)
   else:writes[k]=i
  return reads,writes
 original=signature(range(len(observations)));serial=None
 for perm in it.permutations(range(transaction_count)):
  order=[i for tx in perm for i,o in enumerate(observations) if o["transaction"]==tx]
  if signature(order)==original:serial=list(perm);break
 rr,ww=original;return dict(view_serializable=serial is not None,serial_order=serial or [],read_sources=[dict(read=i,write=j) for i,j in sorted(rr.items())],final_writes=[dict(key=k,write=v) for k,v in sorted(ww.items())])
def recover(transaction_count,events):
 end={o["transaction"]:(i,o["kind"]) for i,o in enumerate(events) if o["kind"] in ("commit","abort")};rv=[];cv=[];sv=[]
 for i,o in enumerate(events):
  if o["kind"]=="read" and o["source"]>=0:
   j=o["source"];w=events[j];a,b=end[o["transaction"]],end[w["transaction"]]
   if w["transaction"]!=o["transaction"]:
    if b[1]!="commit" or b[0]>=i:cv.append(dict(read=i,write=j))
    if a[1]=="commit" and (b[1]!="commit" or b[0]>=a[0]):rv.append(dict(read=i,write=j))
  if o["kind"] in ("read","write"):
   hits=[j for j,w in enumerate(events[:i]) if w["kind"]=="write" and w["key"]==o["key"] and w["transaction"]!=o["transaction"] and end[w["transaction"]][0]>i]
   if hits:sv.append(dict(access=i,write=min(hits)))
 return dict(recoverable=not rv,cascadeless=not cv,strict=not sv,recovery_violations=rv,cascadeless_violations=cv,strict_violations=sv)
def si(transactions):
 rv=[];wv=[]
 for i,t in enumerate(transactions):
  for j,r in enumerate(t["reads"]):
   visible=[(x["commit"],k) for k,x in enumerate(transactions) if x["commit"]<=t["start"] and r["key"] in x["writes"]]
   expected=max(visible)[1] if visible else -1
   if r["writer"]!=expected:rv.append(dict(transaction=i,read=j,expected_writer=expected,observed_writer=r["writer"]))
  for j,u in enumerate(transactions[i+1:],i+1):
   if t["start"]<u["commit"] and u["start"]<t["commit"]:
    wv.extend(dict(left=i,right=j,key=k) for k in sorted(set(t["writes"])&set(u["writes"])))
 return dict(consistent_with_snapshot_isolation=not rv and not wv,read_violations=rv,concurrent_write_conflicts=wv)
def linear(model,initial,operations):
 for perm in it.permutations(range(len(operations))):
  where={v:i for i,v in enumerate(perm)}
  if any(a["end"]<b["start"] and where[i]>where[j] for i,a in enumerate(operations) for j,b in enumerate(operations)):continue
  state=list(initial);ok=True
  for i in perm:
   o=operations[i];k=o["kind"]
   if k=="read":ok=o["result"]==state[0]
   elif k=="put":state=[o["value"]]
   elif k=="cas":
    match=state[0]==o["expected"];ok=match==o["result"]
    if match:state=[o["value"]]
   elif k=="enqueue":state.append(o["value"])
   else:ok=o["result"]==(state.pop(0) if state else None)
   if not ok:break
  if ok:return dict(linearizable=True,order=list(perm))
 return dict(linearizable=False,order=[])
def dot(r,c):return dict(replica=r,counter=c)
def add(r,c,v):return dict(dot(r,c),value=v)
def orset(states):
 a={};t=set()
 for s in states:
  for v in s["adds"]:a[v["replica"],v["counter"]]=v["value"]
  t|={(v["replica"],v["counter"]) for v in s["tombstones"]}
 return dict(adds=[add(r,c,v) for (r,c),v in sorted(a.items())],tombstones=[dot(*k) for k in sorted(t)],visible=sorted({v for k,v in a.items() if k not in t}))
def comp(r,p,n):return dict(replica=r,positive=p,negative=n)
def pn(states):
 keys=sorted({c["replica"] for s in states for c in s["components"]});out=[]
 for k in keys:
  a=[c for s in states for c in s["components"] if c["replica"]==k];out.append(comp(k,max(c["positive"] for c in a),max(c["negative"] for c in a)))
 return dict(components=out,value=str(sum(c["positive"]-c["negative"] for c in out)))
def Tok(t,n):return dict(token=t,node=n)
def owner(tokens,key,mod,r):
 # Cyclic distance enumeration, select distinct nodes by nearest token.
 out=[]
 for t in sorted(tokens,key=lambda t:(t["token"]-key)%mod):
  if t["node"] not in out:out.append(t["node"])
  if len(out)==r:break
 return out
def ring(modulus,old,new,replicas):
 bounds=sorted({0,modulus}|{t["token"]+1 for t in old+new});ranges=[];width=primary=0
 for a,b in zip(bounds,bounds[1:]):
  x=owner(old,a,modulus,replicas);y=owner(new,a,modulus,replicas)
  if x!=y:ranges.append(dict(start=a,end=b,old=x,new=y));width+=b-a;primary+=(b-a)*(x[0]!=y[0])
 if modulus<=32:
  x=[owner(old,k,modulus,replicas) for k in range(modulus)];y=[owner(new,k,modulus,replicas) for k in range(modulus)]
  assert width==sum(a!=b for a,b in zip(x,y)) and primary==sum(a[0]!=b[0] for a,b in zip(x,y))
 return dict(changed_width=width,primary_changed_width=primary,ranges=ranges)
def config(m,r,w):return dict(members=m,read=r,write=w)
def quorum(node_count,old,new):
 out=[]
 for a,b in [("read","write"),("write","read"),("write","write")]:
  disjoint=[(x,y) for x in it.combinations(sorted(old["members"]),old[a]) for y in it.combinations(sorted(new["members"]),new[b]) if not set(x)&set(y)]
  witness=min(disjoint) if disjoint else ((),())
  out.append(dict(pair=f"old_{a}_new_{b}",all_intersect=not disjoint,old_witness=list(witness[0]),new_witness=list(witness[1])))
 return dict(cross_intersection_safe=all(p["all_intersect"] for p in out),pairs=out)
def L(s,si,r,ri):return dict(send_process=s,send_index=si,receive_process=r,receive_index=ri)
def cut(process_lengths,cut,links):
 prefix={(p,i) for p,c in enumerate(cut) for i in range(c)}
 orphan=[];flight=[]
 for j,l in enumerate(links):
  a=(l["send_process"],l["send_index"]) in prefix;b=(l["receive_process"],l["receive_index"]) in prefix
  if b and not a:orphan.append(j)
  if a and not b:flight.append(j)
 return dict(consistent=not orphan,orphan_receive_links=orphan,in_flight_links=flight)
def Log(t,c):return dict(term=t,command=c)
def Server(id,c,e):return dict(id=id,committed=c,entries=e)
def raft(servers):
 m=[];c=[]
 for a,b in it.combinations(sorted(servers,key=lambda x:x["id"]),2):
  x,y=a["entries"],b["entries"]
  candidates=[j for j,(u,v) in enumerate(zip(x,y)) if u["term"]==v["term"] and x[:j+1]!=y[:j+1]]
  if candidates:
   j=min(candidates);d=next(i for i in range(j+1) if x[i]!=y[i]);m.append(dict(left=a["id"],right=b["id"],matching_term_index=j+1,first_difference=d+1))
  bad=[i for i in range(min(a["committed"],b["committed"])) if x[i]!=y[i]]
  if bad:c.append(dict(left=a["id"],right=b["id"],index=min(bad)+1))
 return dict(log_matching=not m,committed_prefix_agreement=not c,log_matching_violations=m,committed_prefix_violations=c)
def E(s,k,kind,v):return dict(session=s,key=k,kind=kind,version=v)
def session(events):
 mr=[];ryw=[]
 for i,o in enumerate(events):
  if o["kind"]!="read":continue
  for kind,arr,field in [("read",mr,"prior_read"),("write",ryw,"prior_write")]:
   prev=[(x["version"],-j) for j,x in enumerate(events[:i]) if x["session"]==o["session"] and x["key"]==o["key"] and x["kind"]==kind]
   if prev and max(prev)[0]>o["version"]:arr.append(dict(read=i,**{field:-max(prev)[1]}))
 return dict(monotonic_reads=not mr,read_your_writes=not ryw,monotonic_read_violations=mr,read_your_write_violations=ryw)
REF=[view,recover,si,linear,orset,pn,ring,quorum,cut,raft,session]
S=[dict(transaction_count=2,observations=[W(0,"x"),W(1,"x"),W(0,"y")]),dict(transaction_count=2,events=[W(0,"x"),R(1,"x",0),End(1,"commit"),End(0,"abort")]),dict(transactions=[dict(start=0,commit=2,writes=["x"],reads=[]),dict(start=1,commit=3,writes=["x"],reads=[dict(key="x",writer=-1)])]),dict(model="register",initial=[0],operations=[dict(start=0,end=2,kind="read",result=1),dict(start=1,end=3,kind="put",value=1)]),dict(states=[dict(adds=[add("a",1,"x"),add("a",2,"y")],tombstones=[]),dict(adds=[add("b",1,"x")],tombstones=[dot("a",1)])]),dict(states=[dict(components=[comp("a",5,1),comp("b",0,3)]),dict(components=[comp("a",4,2)])]),dict(modulus=10,old=[Tok(2,"a"),Tok(7,"b")],new=[Tok(3,"a"),Tok(7,"b")],replicas=1),dict(node_count=3,old=config([0,1],1,2),new=config([1,2],1,2)),dict(process_lengths=[2,2],cut=[0,1],links=[L(0,0,1,0)]),dict(servers=[Server("a",1,[Log(1,"x"),Log(2,"z")]),Server("b",1,[Log(1,"y"),Log(2,"z")])]),dict(events=[E("s","k","write",5),E("s","k","read",4),E("s","k","read",3)])]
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
  if i==6:
   steps.extend([dict(id="ranges",use="object.get_records@1.0.0",**{"with":dict(object=dict(ref="steps.r6"),field=dict(value="ranges"))}),dict(id="range_count",use="records.count@1.0.0",**{"with":dict(rows=dict(ref="steps.ranges"))})])
   lines.extend(['let ranges=object.get_records@1.0.0(object=$steps.r6,field="ranges");','let range_count=records.count@1.0.0(rows=$steps.ranges);']);outputs["range_count"]=dict(ref="steps.range_count");want["range_count"]=len(want[name]["ranges"])
 return dict(schema=1,name="consistency73",inputs=ports,steps=steps,outputs=outputs),"loom 1;\nformula consistency73;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+"\n".join(lines)+"\n"+"".join(f"output {k}=$steps.{k};\n" for k in outputs),data,want
def main():
 only=sys.argv[1]=="--oracle-only";cli=sys.argv[1];rng=random.Random(73);good=bad=0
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
  # 100 complete small ring pair enumerations; native subset plus both replica counts.
  pairs=list(it.combinations(range(5),2))
  for j,(a,b) in enumerate(it.product(pairs,pairs)):
   d=dict(modulus=5,old=[Tok(a[0],"a"),Tok(a[1],"b")],new=[Tok(b[0],"a"),Tok(b[1],"b")],replicas=1);ring(**d)
   if j%4==0:
    run(6,d);run(6,dict(d,replicas=2))
  # Every cut for a two-link causal DAG.
  for a,b,c in it.product(range(3),repeat=3):run(8,dict(process_lengths=[2,2,2],cut=[a,b,c],links=[L(0,0,1,0),L(1,1,2,0)]))
  # Every shuffled blind-write/read schedule under a single write per txn/key.
  actions=[W(0,"x"),W(1,"x"),O(0,"x","read"),O(1,"x","read")]
  for p in it.permutations(actions):run(0,dict(transaction_count=2,observations=list(p)))
  # Quorums for all nonempty membership masks on 3 nodes, selected thresholds.
  memberships=[[i for i in range(3) if m>>i&1] for m in range(1,8)]
  for a,b in it.product(memberships,memberships):run(7,dict(node_count=3,old=config(a,1,len(a)),new=config(b,len(b),len(b))))
  for _ in range(20):
   kinds=[("register","put","read"),("fifo","enqueue","dequeue")]
   for model,w,r in kinds:
    ops=[]
    for j in range(4):
     s=rng.randrange(4);k=rng.choice([w,r]);o=dict(start=s,end=s+rng.randrange(3),kind=k)
     if k==w:o["value"]=rng.randrange(3)
     else:o["result"]=rng.choice([0,1,2,None] if model=="fifo" else [0,1,2])
     ops.append(o)
    run(3,dict(model=model,initial=[0] if model=="register" else [],operations=ops))
   ev=[W(0,"x"),R(1,"x",0),End(0,rng.choice(["commit","abort"])),End(1,rng.choice(["commit","abort"]))]
   if rng.randrange(2):ev[2],ev[3]=ev[3],ev[2]
   run(1,dict(transaction_count=2,events=ev))
   tx=[dict(start=i,commit=i+2,writes=["x"] if rng.randrange(2) else ["y"],reads=[]) for i in range(3)]
   for i,t in enumerate(tx):
    k=rng.choice(["x","y"]);ws=[j for j,x in enumerate(tx) if k in x["writes"]];t["reads"]=[dict(key=k,writer=rng.choice([-1]+ws))]
   run(2,dict(transactions=tx))
   states=[dict(adds=[add("a",1,"x"),add("b",1,"x")] if rng.randrange(2) else [],tombstones=[dot("a",1)] if rng.randrange(2) else []) for _ in range(3)]
   result=orset(states);assert result==orset(states[::-1])==orset(states+states);run(4,dict(states=states))
   ps=[dict(components=[comp("a",rng.randrange(9),rng.randrange(9)),comp("b",rng.randrange(9),rng.randrange(9))]) for _ in range(3)];assert pn(ps)==pn(ps[::-1])==pn(ps+ps);run(5,dict(states=ps))
   run(9,dict(servers=[Server("b",rng.randrange(3),[Log(1,"x"),Log(2,rng.choice(["x","y"]))]),Server("a",rng.randrange(3),[Log(1,rng.choice(["x","y"])),Log(2,"x")])]))
   run(10,dict(events=[E(rng.choice(["s","t"]),rng.choice(["x","y"]),rng.choice(["read","write"]),rng.randrange(5)) for _ in range(12)]))
  run(3,dict(model="register",initial=[0],operations=[dict(start=0,end=1,kind="cas",expected=0,value=2,result=True),dict(start=1,end=2,kind="cas",expected=0,value=3,result=False)]))
  run(5,dict(states=[dict(components=[comp("a",0,2**63-1),comp("b",0,2**63-1)])]))
  run(6,dict(modulus=2**63-1,old=[Tok(2**63-2,"a")],new=[Tok(0,"b")],replicas=1))
  run(6,dict(modulus=7,old=[Tok(0,"a"),Tok(2,"a"),Tok(4,"b")],new=[Tok(1,"b"),Tok(3,"a"),Tok(5,"a")],replicas=2))
  for i,d in [(0,dict(transaction_count=1,observations=[W(0,"x"),W(0,"x")])),(1,dict(transaction_count=1,events=[W(0,"x")])),(2,dict(transactions=[dict(start=0,commit=0,writes=[],reads=[])])),(3,dict(model="fifo",initial=[],operations=[dict(start=0,end=1,kind="put",value=2)])),(4,dict(states=[dict(adds=[add("a",1,"x")],tombstones=[]),dict(adds=[add("a",1,"y")],tombstones=[])])),(5,dict(states=[dict(components=[comp("a",-1,0)])])),(6,dict(modulus=2,old=[Tok(0,"a")],new=[Tok(1,"b")],replicas=2)),(7,dict(node_count=2,old=config([0],2,1),new=config([1],1,1))),(8,dict(process_lengths=[1,1],cut=[1,1],links=[L(0,0,1,0),L(1,0,0,0)])),(9,dict(servers=[Server("a",0,[Log(2,"x"),Log(1,"y")])])),(10,dict(events=[E("s","k","read",-1)]))]:run(i,d,True)
  here=Path(__file__).parent;j,t,d,e=bundle();strict(json.loads((here/"formula.json").read_text()),j);assert (here/"formula.loom").read_text()==t;strict(json.loads((here/"input.json").read_text()),d);strict(json.loads((here/"expected.json").read_text()),e)
  if only:print(f"{good} planned positive references;100 exhaustive small ring pairs,27 cuts,24 view schedules,49 quorum pairs; exact 13-step fixture; no native");return
  rs=[subprocess.run([cli,cmd,here/f,"--input",here/"input.json"],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,f in [("run","formula.json"),("run-text","formula.loom")]]
  assert all(x.returncode==0 and not x.stderr for x in rs) and rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout),e)
 print(f"{good} positive, {bad} whole refusals both DSL; 13-step consistency lab")
if __name__=="__main__":main()
