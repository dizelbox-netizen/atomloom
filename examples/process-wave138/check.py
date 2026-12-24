"""Independent exact finite workflow behavior references; synthetic traces only."""
import itertools,json,sys,tempfile,subprocess,random,collections
from fractions import Fraction as F
from pathlib import Path
P=Path(__file__).parent
OPS=[
("direct","process.discover_saved_weighted_directly_follows_profile_int",dict(alphabet="int64",traces="records"),"p138Direct"),
("alpha","process.discover_finite_alpha_candidate_place_pairs_int",dict(alphabet="int64",traces="records"),"p138Alpha"),
("replay","process.replay_declared_petri_token_deficits_int",dict(model="object",transitions="array"),"p138Replay"),
("alignment","process.minimum_cost_bounded_petri_trace_alignment_int",dict(model="object",observed="array",log_cost="int64",model_costs="array",state_limit="int64"),"p138Align"),
("sound","process.audit_bounded_workflow_net_soundness_evidence_int",dict(model="object",state_limit="int64"),"p138Sound"),
("escaping","process.audit_saved_petri_escaping_enabled_transition_evidence_int",dict(model="object",traces="records"),"p138Escape"),
("shuffle","process.enumerate_finite_trace_shuffle_factorizations_int",dict(alphabet="int64",traces="array"),"p138Shuffle"),
("hide","process.minimum_cost_global_activity_hide_for_dfa_conformance_int",dict(dfa="object",traces="array",costs="array"),"p138Hide"),
("orders","process.count_dfa_accepted_event_partial_order_linearizations_int",dict(dfa="object",events="records"),"p138Orders"),
("diamonds","process.audit_reachable_petri_transition_independence_diamonds_int",dict(model="object",state_limit="int64"),"p138Diamond"),
("mass","process.finite_weighted_petri_observation_completion_mass_int",dict(model="object",observed="array",state_limit="int64"),"p138Mass")]
def exact(a,b):
 assert type(a) is type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:exact(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):exact(x,y)
 else:assert a==b,(a,b)
def unknown(reason,witness):return dict(status="unknown",reason=reason,witness=witness)
def direct(d):
 n=d["alphabet"];ts=[tuple(t["activities"]) for t in d["traces"] for _ in range(t["count"])]
 return dict(total_traces=len(ts),empty_traces=ts.count(()),starts=[sum(bool(t) and t[0]==i for t in ts) for i in range(n)],ends=[sum(bool(t) and t[-1]==i for t in ts) for i in range(n)],activity_counts=[sum(t.count(i) for t in ts) for i in range(n)],directly_follows=[[sum(tuple(pair)==(i,j) for t in ts for pair in zip(t,t[1:])) for j in range(n)] for i in range(n)])
def ids(mask,n):return [i for i in range(n) if mask&(1<<i)]
def alpha(d):
 v=direct(d);e=v["directly_follows"];n=d["alphabet"];opts=[]
 for membership in itertools.product(range(3),repeat=n):
  a={i for i,x in enumerate(membership) if x==1};b={i for i,x in enumerate(membership) if x==2}
  if a and b and all(e[i][j] and not e[j][i] for i in a for j in b) and not any(e[i][j] or e[j][i] for q in (a,b) for i,j in itertools.combinations(q,2)):opts.append((a,b))
 keep=[(a,b) for a,b in opts if not any(a<=x and b<=y and (a,b)!=(x,y) for x,y in opts)]
 keep.sort(key=lambda x:tuple(sum(1<<i for i in q) for q in x))
 return dict(starts=[i for i,x in enumerate(v["starts"]) if x],ends=[i for i,x in enumerate(v["ends"]) if x],candidate_places=[dict(input=sorted(a),output=sorted(b)) for a,b in keep],empty_traces=v["empty_traces"])
def enabled(x,t):return all(a>=b for a,b in zip(x,t["consume"]))
def fire(x,t):return tuple(a-b+c for a,b,c in zip(x,t["consume"],t["produce"]))
def inside(x,m):return all(0<=a<=b for a,b in zip(x,m["capacity"]))
def explore(m,limit):
 # Breadth layers with first occurrence order; independently calculate each
 # marking successor from the explicit consume and produce vectors.
 nodes=[tuple(m["initial"])];edges={}
 for x in nodes:
  row=[]
  for j,t in enumerate(m["transitions"]):
   if not enabled(x,t):row.append(None);continue
   y=fire(x,t);w=dict(marking=list(x),transition=j,next_marking=list(y))
   if not inside(y,m):return unknown("marking_capacity_escape",w)
   if y not in nodes:
    if len(nodes)==limit:return unknown("state_limit",w)
    nodes.append(y)
   row.append(y)
  edges[x]=row
 return nodes,edges
def replay(d):
 m=d["model"];x=tuple(m["initial"]);missing=[0]*len(x);consumed=missing[:];produced=missing[:];rows=[]
 for i,j in enumerate(d["transitions"]):
  t=m["transitions"][j];need=[max(0,a-b) for a,b in zip(t["consume"],x)]
  x=tuple(max(a,b) for a,b in zip(x,t["consume"]))
  if not inside(x,m):return unknown("injected_marking_capacity_escape",dict(step=i,marking=list(x)))
  missing=[a+b for a,b in zip(missing,need)];consumed=[a+b for a,b in zip(consumed,t["consume"])];produced=[a+b for a,b in zip(produced,t["produce"])]
  x=fire(x,t)
  if not inside(x,m):return unknown("marking_capacity_escape",dict(step=i,marking=list(x)))
  rows.append(dict(transition=j,injected=need,after=list(x)))
 return dict(status="complete",steps=rows,injected=missing,consumed=consumed,produced=produced,ending=list(x),final_extra=[max(0,a-b) for a,b in zip(x,m["final"])],final_deficit=[max(0,b-a) for a,b in zip(x,m["final"])],exact_replay=not any(missing) and list(x)==m["final"])
def alignment(d):
 m=d["model"];g=explore(m,d["state_limit"])
 if isinstance(g,dict):return g
 nodes,edges=g;obs=d["observed"];N=len(nodes)*(len(obs)+1);T=len(m["transitions"]);start=(0,tuple(m["initial"]));goal=(len(obs),tuple(m["final"]))
 # Independent layered Bellman-Ford, no heap, retaining complete move tuple.
 dist={start:(0,0,())}
 for _ in range(N):
  nxt=dist.copy()
  for (p,x),(co,n,path) in dist.items():
   options=[]
   if p<len(obs):options.append(((p+1,x),d["log_cost"],0))
   for j,y in enumerate(edges[x]):
    if y is None:continue
    if p<len(obs) and m["transitions"][j]["label"]==obs[p]:options.append(((p+1,y),0,j+1))
    options.append(((p,y),d["model_costs"][j],T+j+1))
   for dest,cost,move in options:
    v=(co+cost,n+1,path+(move,))
    if dest not in nxt or v<nxt[dest]:nxt[dest]=v
  if nxt==dist:break
  dist=nxt
 if goal not in dist:return dict(status="complete",found=False,cost=None,moves=[])
 co,_,path=dist[goal];rows=[];p=0
 for b in path:
  if b==0:rows.append(dict(kind="log",label=obs[p],transition=None));p+=1
  elif b<=T:rows.append(dict(kind="sync",label=obs[p],transition=b-1));p+=1
  else:j=b-T-1;rows.append(dict(kind="model",label=m["transitions"][j]["label"],transition=j))
 return dict(status="complete",found=True,cost=co,moves=rows)
def sound(d):
 m=d["model"];g=explore(m,d["state_limit"])
 if isinstance(g,dict):return g
 nodes,edges=g;f=tuple(m["final"]);seen={f} if f in edges else set()
 while True:
  q=seen|{x for x in nodes if any(y in seen for y in edges[x] if y is not None)}
  if q==seen:break
  seen=q
 dead=[j for j in range(len(m["transitions"])) if not any(edges[x][j] is not None for x in nodes)];improper=[list(x) for x in nodes if x!=f and all(a>=b for a,b in zip(x,f))];unfinishable=[list(x) for x in nodes if x not in seen];absorbing=f in edges and all(x is None for x in edges[f])
 return dict(status="complete",reachable_markings=len(nodes),final_reachable=f in edges,final_absorbing=absorbing,improper_completion_markings=improper,cannot_finish_markings=unfinishable,dead_transitions=dead,sound_for_declared_model=absorbing and not improper and not unfinishable and not dead)
def escaping(d):
 m=d["model"];ts=[tuple(t["activities"]) for t in d["traces"] for _ in range(t["count"])]
 prefixes=sorted({t[:i] for t in ts for i in range(len(t)+1)});rows=[];offered=escaped=0
 for p in prefixes:
  x=tuple(m["initial"])
  for j in p:x=fire(x,m["transitions"][j])
  visit=[t for t in ts if t[:len(p)]==p];obs=sorted({t[len(p)] for t in visit if len(t)>len(p)});en=[]
  for i,t in enumerate(m["transitions"]):
   if enabled(x,t):
    y=fire(x,t)
    if not inside(y,m):return unknown("marking_capacity_escape",dict(prefix=list(p),transition=i,next_marking=list(y)))
    en.append(i)
  esc=sorted(set(en)-set(obs));offered+=len(en)*len(visit);escaped+=len(esc)*len(visit)
  rows.append(dict(prefix=list(p),visits=len(visit),stops=visit.count(p),marking=list(x),enabled=en,observed_next=obs,escaping_enabled=esc,at_final=list(x)==m["final"]))
 return dict(status="complete",prefixes=rows,weighted_enabled_count=offered,weighted_escaping_count=escaped)
def shuffle(d):
 n=d["alphabet"];seen=set(map(tuple,d["traces"]));rows=[]
 for mask in range(1,(1<<n)-1,2):
  left=set(ids(mask,n));right=set(range(n))-left;A=sorted({tuple(x for x in t if x in left) for t in seen});B=sorted({tuple(x for x in t if x in right) for t in seen});missing=None
  for a,b in itertools.product(A,B):
   # Enumerate positions for left sequence (lex position combination), not recursive shuffle.
   for positions in itertools.combinations(range(len(a)+len(b)),len(a)):
    pos=set(positions);ia,ib=iter(a),iter(b);x=tuple(next(ia) if i in pos else next(ib) for i in range(len(a)+len(b)))
    if x not in seen:missing=list(x);break
   if missing is not None:break
  rows.append(dict(left=sorted(left),right=sorted(right),factorizes=missing is None,missing_shuffle=missing))
 return dict(status="complete",partitions=rows,distinct_trace_count=len(seen))
def apply(dfa,seq):
 s=dfa["start"]
 for x in seq:s=dfa["transitions"][s][x]
 return s
def hide(d):
 dfa=d["dfa"];opts=[];n=len(dfa["transitions"][0])
 for mask in range(1<<n):
  hs=set(ids(mask,n));seq=[[x for x in t if x not in hs] for t in d["traces"]];states=[apply(dfa,t) for t in seq]
  if all(dfa["accepting"][s] for s in states):opts.append((sum(d["costs"][i] for i in hs),mask,[dict(retained=t,final_state=s) for t,s in zip(seq,states)]))
 if not opts:return dict(status="complete",found=False,cost=None,hidden=[],traces=[])
 co,mask,rows=min(opts);return dict(status="complete",found=True,cost=co,hidden=ids(mask,n),traces=rows)
def orders(d):
 ev=d["events"];yes=[];no=[]
 for p in itertools.permutations(range(len(ev))):
  at={k:i for i,k in enumerate(p)}
  if any(at[j]>=at[i] for i,x in enumerate(ev) for j in x["predecessors"]):continue
  accepted=d["dfa"]["accepting"][apply(d["dfa"],[ev[i]["label"] for i in p])]
  (yes if accepted else no).append(p)
 return dict(status="complete",accepted_count=str(len(yes)),rejected_count=str(len(no)),accepted_order=list(min(yes)) if yes else None,rejected_order=list(min(no)) if no else None)
def diamonds(d):
 m=d["model"];g=explore(m,d["state_limit"])
 if isinstance(g,dict):return g
 nodes,edges=g;rows=[];ts=m["transitions"]
 for x in nodes:
  for j,k in itertools.combinations([i for i,t in enumerate(ts) if enabled(x,t)],2):
   a,b=fire(x,ts[j]),fire(x,ts[k]);ab=fire(a,ts[k]) if enabled(a,ts[k]) else None;ba=fire(b,ts[j]) if enabled(b,ts[j]) else None
   joint=all(v>=a+b for v,a,b in zip(x,ts[j]["consume"],ts[k]["consume"]))
   rows.append(dict(marking=list(x),transitions=[j,k],joint_consumption_enabled=joint,both_orders_enabled=ab is not None and ba is not None,same_successor=ab is not None and ab==ba,first_then_second=list(ab) if ab is not None else None,second_then_first=list(ba) if ba is not None else None))
 return dict(status="complete",reachable_markings=len(nodes),pairs=rows)
def mass(d):
 m=d["model"];g=explore(m,d["state_limit"])
 if isinstance(g,dict):return g
 _,edges=g;obs=d["observed"];hist=[F(0)]*(len(obs)+1);end=F(0)
 # Complete path expansion on tiny oracle fixtures, no state-mass merging.
 def walk(x,k,w):
  nonlocal end
  hist[k]+=w
  if k==len(obs):
   if list(x)==m["final"]:end+=w
   return
  en=[j for j,y in enumerate(edges[x]) if y is not None];den=sum(m["transitions"][j]["weight"] for j in en)
  for j in en:
   t=m["transitions"][j]
   if t["label"]==obs[k]:walk(edges[x][j],k+1,w*F(t["weight"],den))
 walk(tuple(m["initial"]),0,F(1))
 return dict(status="complete",prefix_mass=list(map(str,hist)),observation_mass=str(hist[-1]),final_and_observation_mass=str(end),conditional_final_given_observation=str(end/hist[-1]) if hist[-1] else None)
REF=[direct,alpha,replay,alignment,sound,escaping,shuffle,hide,orders,diamonds,mass]
def net():
 def vec(ids):return [int(i in ids) for i in range(6)]
 def t(l,a,b,w):return dict(label=l,consume=vec(a),produce=vec(b),weight=w)
 return dict(capacity=[1]*6,initial=vec([0]),final=vec([5]),transitions=[t(0,[0],[1,2],1),t(1,[1],[3],2),t(2,[2],[4],1),t(3,[3,4],[5],1)])
def simple():
 return dict(capacity=[1,1],initial=[1,0],final=[0,1],transitions=[dict(label=0,consume=[1,0],produce=[0,1],weight=1),dict(label=0,consume=[1,0],produce=[0,1],weight=2)])
def dfa():return dict(transitions=[[1,3,3],[3,2,3],[3,3,3],[3,3,3]],start=0,accepting=[False,False,True,False])
def orderdfa():return dict(transitions=[[1,0],[1,2],[2,2]],start=0,accepting=[False,False,True])
def tr(a,n=1):return dict(activities=a,count=n)
def fixture():
 ts=[tr([0,1,2,3],2),tr([0,2,1,3],1)]
 return [dict(alphabet=4,traces=ts+[tr([],3)]),dict(alphabet=4,traces=ts),dict(model=net(),transitions=[0,2,1,3]),dict(model=net(),observed=[0,1,3],log_cost=3,model_costs=[1]*4,state_limit=32),dict(model=net(),state_limit=32),dict(model=net(),traces=ts),dict(alphabet=3,traces=[[0,1],[1,0],[0,2,1],[1,0,2],[0,1,2]]),dict(dfa=dfa(),traces=[[0,2,1],[2,0,1],[0,1,2]],costs=[4,4,1]),dict(dfa=orderdfa(),events=[dict(label=0,predecessors=[]),dict(label=1,predecessors=[]),dict(label=0,predecessors=[0])]),dict(model=net(),state_limit=32),dict(model=net(),observed=[0,1,2,3],state_limit=32)]
def cases():
 for i,d in enumerate(fixture()):yield i,d
 r=random.Random(138)
 for _ in range(9):
  yield 0,dict(alphabet=3,traces=[tr([r.randrange(3) for _ in range(r.randrange(5))],r.randrange(1,4)) for j in range(4)])
  d=fixture()[1];d["traces"]=[tr(list(p),r.randrange(1,4)) for p in [(0,1,2,3),(0,2,1,3)] if r.randrange(2)] or [tr([0,1,2,3])];yield 1,d
  yield 2,dict(model=net(),transitions=[r.randrange(4) for j in range(r.randrange(5))])
  d=fixture()[3];d["observed"]=[r.randrange(4) for j in range(r.randrange(6))];d["model_costs"]=[r.randrange(3) for i in range(4)];d["log_cost"]=r.randrange(3);yield 3,d
  d=fixture()[4];d["model"]["final"]=r.choice([[1,0,0,0,0,0],[0,1,1,0,0,0],[0,0,0,0,0,1]]);yield 4,d
  yield 5,dict(model=net(),traces=[tr([0,1,2,3],r.randrange(1,5)),tr([0,2,1,3],r.randrange(1,5)),tr([0],r.randrange(1,4))])
  yield 6,dict(alphabet=3,traces=[list(p) for p in itertools.permutations(range(3)) if r.randrange(2)] or [[0,1,2]])
  d=fixture()[7];d["costs"]=[r.randrange(4) for i in range(3)];yield 7,d
  yield 8,dict(dfa=orderdfa(),events=[dict(label=r.randrange(2),predecessors=[j for j in range(i) if r.randrange(3)==0]) for i in range(5)])
  yield 9,dict(model=r.choice([net(),simple()]),state_limit=32)
  d=fixture()[10];d["observed"]=r.choice([[],[0],[0,1],[0,2],[0,1,2,3],[0,2,1,3],[1]]);d["model"]["transitions"][1]["weight"]=r.randrange(1,5);yield 10,d
 yield 4,dict(model=net(),state_limit=1)
 yield 3,dict(model=net(),observed=[0],log_cost=0,model_costs=[0]*4,state_limit=1)
 yield 8,dict(dfa=orderdfa(),events=[])
 yield 10,dict(model=simple(),observed=[0],state_limit=32)
def refusals():
 for i,d in enumerate(fixture()):d[next(iter(d))]=False;yield i,d,"Invalid"
 d=fixture()[1];d["traces"][0]["activities"]=[0,0,1,2,3];yield 1,d,"Invalid"
 d=fixture()[2];d["model"]["initial"][0]=2;yield 2,d,"Invalid"
 d=fixture()[5];d["traces"][0]["activities"]=[1];yield 5,d,"Invalid"
 d=fixture()[6];d["traces"]=[[0,1]];yield 6,d,"Invalid"
 d=fixture()[8];d["events"][0]["predecessors"]=[2];yield 8,d,"Invalid"
 d=fixture()[10];d["model"]["transitions"][0]["label"]=None;yield 10,d,"Invalid"
 d=fixture()[3];d["state_limit"]=257;yield 3,d,"Limit"
 d=fixture()[0];d["alphabet"]=13;yield 0,d,"Limit"
 d=fixture()[8];d["events"]=[dict(label=0,predecessors=[])]*17;yield 8,d,"Limit"
def examples():
 inputs={};ports={};steps=[];out={};source="loom 1;\nformula process_wave138;\n"
 for (name,op,ps,_),d,f in zip(OPS,fixture(),REF):
  for k,t in ps.items():key=name+"_"+k;inputs[key]=d[k];ports[key]=t;source+=f"input {key}: {t};\n"
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+name+"_"+k) for k in ps}}));out[name]=f(d)
 for name,op,ps,_ in OPS:source+=f"let {name} = {op}@1.0.0("+", ".join(k+"=$inputs."+name+"_"+k for k in ps)+");\n"
 for name,*_ in OPS:source+=f"output {name} = $steps.{name};\n"
 return inputs,dict(schema=1,name="process_wave138",inputs=ports,steps=steps,outputs={name:dict(ref="steps."+name) for name,*_ in OPS}),source,out
def main():
 inputs,formula,source,out=examples()
 if sys.argv[1:]==["--write-fixtures"]:
  for k,v in (("input.json",inputs),("formula.json",formula),("expected.json",out)):(P/k).write_text(json.dumps(v,indent=2)+"\n")
  (P/"formula.loom").write_text(source);return
 exact(inputs,json.loads((P/"input.json").read_text()));exact(formula,json.loads((P/"formula.json").read_text()));exact(out,json.loads((P/"expected.json").read_text()));assert source==(P/"formula.loom").read_text()
 tests=[(i,d,REF[i](d)) for i,d in cases()];assert len(tests)==114
 # All 64 forward-edge subsets of four distinct event IDs; brute permutations
 # verify that no duplicate labels collapse accepted+rejected counts.
 pairs=list(itertools.combinations(range(4),2))
 for mask in range(64):
  ev=[dict(label=i%2,predecessors=[a for k,(a,b) in enumerate(pairs) if b==i and mask&(1<<k)]) for i in range(4)]
  d=dict(dfa=orderdfa(),events=ev);out0=orders(d)
  total=sum(all(p.index(a)<p.index(b) for k,(a,b) in enumerate(pairs) if mask&(1<<k)) for p in itertools.permutations(range(4)))
  assert int(out0["accepted_count"])+int(out0["rejected_count"])==total
 # Compare conditional label masses on full tiny permutation support.
 for w1,w2 in itertools.product(range(1,5),repeat=2):
  m=net();m["transitions"][1]["weight"]=w1;m["transitions"][2]["weight"]=w2
  x=mass(dict(model=m,observed=[0,1,2,3],state_limit=32));y=mass(dict(model=m,observed=[0,2,1,3],state_limit=32))
  assert F(x["observation_mass"])+F(y["observation_mass"])==1
 print(f"oracle-only {len(tests)} finite positives + bundle +64 distinct event DAGs +16 weighted mass conservation pairs; native {len(tests)}/{len(list(refusals()))} planned")
 if sys.argv[1:]==["--oracle-only"]:return
 if len(sys.argv)!=2:raise SystemExit("provide exact native binary")
 exe=str(Path(sys.argv[1]).resolve(strict=True))
 def call(*args):return subprocess.run([exe,*map(str,args)],capture_output=True,timeout=60)
 a=call("run-text",P/"formula.loom","--input",P/"input.json");b=call("run",P/"formula.json","--input",P/"input.json")
 assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout;exact(json.loads(a.stdout),out)
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);i=p/"input.json";j=p/"formula.json";l=p/"formula.loom"
  for ix,d,w,bad in [(x,y,z,False) for x,y,z in tests]+[(x,y,None,True) for x,y,_ in refusals()]:
   name,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name="process138_"+name,inputs=ports,steps=[dict(id="result",use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.result")))))
   l.write_text("loom 1; formula process138_"+name+"; "+"".join("input "+k+": "+v+"; " for k,v in ports.items())+"let result = "+op+"@1.0.0("+", ".join(k+"=$inputs."+k for k in ports)+"); output result=$steps.result;\n");i.write_text(json.dumps(d))
   a=call("run-text",l,"--input",i);b=call("run",j,"--input",i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print("native dual DSL PASS")
if __name__=="__main__":main()
