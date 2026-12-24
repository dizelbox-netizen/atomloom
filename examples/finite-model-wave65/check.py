"""Independent finite-model and CFG references with dual-DSL native runner."""
import itertools as it
import json
import random
import subprocess
import sys
import tempfile
from collections import deque
from pathlib import Path

OPS=["logic.evaluate_finite_ctl_model","logic.evaluate_finite_trace_ltl","logic.find_generalized_buchi_accepting_lasso","logic.audit_periodic_action_fairness",
 "logic.synthesize_turn_based_reachability_strategy","logic.refine_labelled_strong_bisimulation","logic.explore_bounded_petri_markings",
 "logic.analyze_cfg_live_variables","logic.analyze_cfg_reaching_definitions","logic.audit_cfg_definite_assignment"]
PORTS=[dict(labels="array",arcs="records",initial="array",formula="object"),dict(labels="array",formula="object"),
 dict(node_count="int64",arcs="records",initial="array",acceptance_sets="array"),dict(loop="records",rules="records"),dict(owners="array",arcs="records",targets="array"),
 dict(labels="array",transitions="records"),dict(initial="array",capacity="array",transitions="records"),dict(blocks="records",arcs="records",entry="int64"),
 dict(blocks="records",arcs="records",entry="int64"),dict(blocks="records",arcs="records",entry="int64",entry_defined="array")]
def arc(a,b):return {"from":a,"to":b}
def graph(n,arcs):
 g=[set() for _ in range(n)]
 for a in arcs:g[a["from"]].add(a["to"])
 return g
def closure(g,starts):
 seen=set(starts);todo=list(starts)
 while todo:
  i=todo.pop()
  for j in g[i]-seen:seen.add(j);todo.append(j)
 return seen
def atom(label):return dict(op="atom",label=label)
def unary(op,arg):return dict(op=op,arg=arg)
def binary(op,left,right):return dict(op=op,left=left,right=right)
def ctl(labels,arcs,initial,formula):
 n=len(labels);all_=set(range(n));g=graph(n,arcs);dead=[i for i in all_ if not g[i]]
 for i in dead:g[i].add(i)
 def eval_(x):
  op=x["op"]
  if op=="true":return all_
  if op=="false":return set()
  if op=="atom":return {i for i,l in enumerate(labels) if x["label"] in l}
  if op=="not":return all_-eval_(x["arg"])
  if op=="and":return eval_(x["left"])&eval_(x["right"])
  if op=="or":return eval_(x["left"])|eval_(x["right"])
  a=eval_(x["left"] if op in ("EU","AU") else x["arg"]);b=eval_(x["right"]) if op in ("EU","AU") else None
  pre=lambda s:{i for i in all_ if (g[i]<=s if op.startswith("A") else bool(g[i]&s))}
  if op.endswith("X"):return pre(a)
  if op.endswith("G"):current=set(all_);step=lambda s:a&pre(s)
  elif op.endswith("U"):current=set();step=lambda s:b|(a&pre(s))
  else:current=set();step=lambda s:a|pre(s)
  while True:
   new=step(current)
   if new==current:return new
   current=new
 sat=eval_(formula);ini=set(initial)
 return dict(satisfying=sorted(sat),initial_satisfying=sorted(sat&ini),all_initial_satisfy=ini<=sat,stutter_deadlocks=dead)
def ltl(labels,formula):
 # Direct quantified finite suffix semantics; no backward recurrence.
 n=len(labels)
 def f(x,i):
  op=x["op"]
  if op=="true":return True
  if op=="false":return False
  if op=="atom":return x["label"] in labels[i]
  if op=="not":return not f(x["arg"],i)
  if op=="and":return f(x["left"],i) and f(x["right"],i)
  if op=="or":return f(x["left"],i) or f(x["right"],i)
  if op=="X":return i+1<n and f(x["arg"],i+1)
  if op=="F":return any(f(x["arg"],j) for j in range(i,n))
  if op=="G":return all(f(x["arg"],j) for j in range(i,n))
  return any(f(x["right"],j) and all(f(x["left"],k) for k in range(i,j)) for j in range(i,n))
 return dict(at_start=f(formula,0),satisfying_positions=[i for i in range(n) if f(formula,i)])
def path(g,starts,target,allowed):
 # Breadth enumeration of simple paths in ascending tuple order, exact shortest
 # lexical tuple. Small independent fixtures only.
 todo=[(i,) for i in sorted(set(starts)&allowed)];seen=set()
 while todo:
  new=[]
  for p in sorted(todo):
   if p[-1] in seen:continue
   seen.add(p[-1])
   if p[-1]==target:return list(p)
   for j in sorted(g[p[-1]]&allowed-seen):new.append(p+(j,))
  todo=new
 raise AssertionError("unreachable witness")
def buchi(node_count,arcs,initial,acceptance_sets):
 g=graph(node_count,arcs);all_=set(range(node_count))
 # Floyd closure independent of forward/reverse reach intersection.
 reach=[[i==j or j in g[i] for j in range(node_count)] for i in range(node_count)]
 for k in range(node_count):
  for i in range(node_count):
   for j in range(node_count):reach[i][j]|=reach[i][k] and reach[k][j]
 for anchor in range(node_count):
  if not any(reach[i][anchor] for i in initial):continue
  component={j for j in all_ if reach[anchor][j] and reach[j][anchor]}
  if len(component)==1 and anchor not in g[anchor]:continue
  if any(not component.intersection(s) for s in acceptance_sets):continue
  prefix=path(g,initial,anchor,all_);loop=[anchor]
  for s in acceptance_sets:loop+=path(g,[loop[-1]],min(component.intersection(s)),component)[1:]
  loop+=path(g,[loop[-1]],anchor,component)[1:]
  if len(loop)==1:
   nxt=min(g[anchor]&component);loop+=[nxt]+path(g,[nxt],anchor,component)[1:]
  assert all(b in g[a] for a,b in zip(prefix,prefix[1:])) and all(b in g[a] for a,b in zip(loop,loop[1:]))
  assert loop[0]==loop[-1]==prefix[-1] and len(loop)>1 and all(set(loop)&set(s) for s in acceptance_sets)
  return dict(accepted=True,prefix=prefix,loop=loop,component=sorted(component))
 return dict(accepted=False,prefix=[],loop=[],component=[])
def fairness(loop,rules):
 out=[]
 for r in rules:
  action,k=r["action"],r["kind"];en=sum(action in x["enabled"] for x in loop);taken=sum(action==x["taken"] for x in loop)
  required=en==len(loop) if k=="weak" else en>0
  out.append(dict(action=action,kind=k,enabled_positions=en,taken_positions=taken,required=required,satisfied=not required or taken>0))
 return dict(fair=all(r["satisfied"] for r in out),rules=out)
def game(owners,arcs,targets):
 g=graph(len(owners),arcs);won=set(targets);ranks={x:0 for x in won};depth=0
 while True:
  nxt={i for i,s in enumerate(g) if i not in won and (bool(s&won) if owners[i]==0 else bool(s) and s<=won)}
  if not nxt:break
  depth+=1;ranks.update({i:depth for i in nxt});won|=nxt
 lose=set(range(len(owners)))-won;rows=[]
 for i,s in enumerate(g):
  if i in won:
   rank=ranks[i];move=min((j for j in s if j in won and ranks[j]<rank),default=None) if owners[i]==0 and rank else None
  else:rank=None;move=min(s&lose,default=None) if owners[i]==1 else None
  rows.append(dict(state=i,winning=i in won,rank=rank,strategy_successor=move))
 return dict(winning=sorted(won),losing=sorted(lose),states=rows)
def bisim(labels,transitions):
 n=len(labels);g=[{} for _ in labels]
 for e in transitions:g[e["from"]].setdefault(e["action"],set()).add(e["to"])
 # Pair relation elimination (not partition signature refinement).
 rel={(i,j) for i in range(n) for j in range(n) if set(labels[i])==set(labels[j])};rounds=0
 def match(i,j,r):
  return all(any((x,y) in r for y in g[j].get(a,())) for a,s in g[i].items() for x in s)
 while True:
  nxt={(i,j) for i,j in rel if match(i,j,rel) and match(j,i,rel)}
  if nxt==rel:break
  rel=nxt;rounds+=1
 classes=[];class_of=[-1]*n
 for i in range(n):
  if class_of[i]>=0:continue
  group=[j for j in range(n) if (i,j) in rel]
  for j in group:class_of[j]=len(classes)
  classes.append(group)
 return dict(class_of=class_of,classes=classes,refinement_rounds=rounds)
def petri(initial,capacity,transitions):
 states=[tuple(initial)];index={states[0]:0};parent={};rows=[];dead=[]
 for i,mark in enumerate(states):
  edges=[]
  for j,t in enumerate(transitions):
   if any(a>b for a,b in zip(t["consume"],mark)):continue
   nxt=tuple(x-a+b for x,a,b in zip(mark,t["consume"],t["produce"]))
   assert all(x<=b for x,b in zip(nxt,capacity))
   if nxt not in index:index[nxt]=len(states);parent[nxt]=(i,j);states.append(nxt)
   edges.append(dict(transition=j,to=index[nxt]))
  if not edges:dead.append(i)
  p,v=parent.get(mark,(None,None));rows.append(dict(id=i,marking=list(mark),parent=p,via=v,successors=edges))
 return dict(states=rows,deadlocks=dead,state_count=len(rows))
def live(blocks,arcs,entry):
 g=graph(len(blocks),arcs);reachable=closure(g,[entry]);vars_=sorted({x for b in blocks for x in b["uses"]+b["defines"]})
 # Per-variable path search: a use before any intervening definition is
 # exactly may live. Search finite graph until killed or observed.
 def before(start,v):
  todo=[start];seen=set()
  while todo:
   i=todo.pop()
   if i in seen:continue
   seen.add(i)
   if v in blocks[i]["uses"]:return True
   if v not in blocks[i]["defines"]:todo.extend(g[i])
  return False
 return dict(blocks=[dict(block=i,reachable=i in reachable,live_in=[v for v in vars_ if i in reachable and before(i,v)],live_out=[v for v in vars_ if i in reachable and any(before(j,v) for j in g[i])]) for i in range(len(g))])
def reaching(blocks,arcs,entry):
 g=graph(len(blocks),arcs);n=len(g);seen=set();incoming=[set() for _ in g];outgoing=[set() for _ in g];todo=[(entry,())]
 # Explicit execution-state enumeration of last definition per variable.
 while todo:
  i,defs=todo.pop()
  if (i,defs) in seen:continue
  seen.add((i,defs));incoming[i].update(defs);d=dict(defs)
  for v in blocks[i]["defines"]:d[v]=i
  next_=tuple(sorted(d.items()));outgoing[i].update(next_)
  todo.extend((j,next_) for j in g[i])
 rows=lambda defs:[dict(block=i,variable=v) for v,i in sorted(defs,key=lambda x:(x[1],x[0]))]
 reachable={i for i,_ in seen}
 return dict(blocks=[dict(block=i,reachable=i in reachable,reaching_in=rows(incoming[i]),reaching_out=rows(outgoing[i])) for i in range(n)])
def definite(blocks,arcs,entry,entry_defined):
 g=graph(len(blocks),arcs);n=len(g);seen=set();incoming=[[] for _ in g];outgoing=[[] for _ in g];todo=[(entry,frozenset(entry_defined))]
 while todo:
  i,s=todo.pop()
  if (i,s) in seen:continue
  seen.add((i,s));incoming[i].append(s);out=s|set(blocks[i]["defines"]);outgoing[i].append(out);todo.extend((j,out) for j in g[i])
 intersect=lambda rows:set.intersection(*map(set,rows)) if rows else set()
 rows=[]
 for i in range(n):
  a,b=intersect(incoming[i]),intersect(outgoing[i]);missing=sorted(set(blocks[i]["uses"])-a) if incoming[i] else []
  rows.append(dict(block=i,reachable=bool(incoming[i]),definitely_in=sorted(a),definitely_out=sorted(b),possibly_unassigned_uses=missing))
 return dict(all_reachable_uses_definitely_assigned=not any(x["possibly_unassigned_uses"] for x in rows),blocks=rows)
ORACLES=[ctl,ltl,buchi,fairness,game,bisim,petri,live,reaching,definite]
cfg=dict(blocks=[dict(uses=[],defines=["x"]),dict(uses=["x"],defines=["y"]),dict(uses=[],defines=[]),dict(uses=["y"],defines=[])],arcs=[arc(0,1),arc(0,2),arc(1,3),arc(2,3)],entry=0)
SAMPLES=[
 dict(labels=[["start"],["good"],["bad"]],arcs=[arc(0,1),arc(0,2)],initial=[0],formula=atom("good")),
 dict(labels=[["start"],["good"]],formula=unary("X",atom("good"))),
 dict(node_count=4,arcs=[arc(0,1),arc(1,2),arc(2,1),arc(2,3)],initial=[0],acceptance_sets=[[1],[2]]),
 dict(loop=[dict(enabled=["a","b"],taken="a"),dict(enabled=["a"],taken="a")],rules=[dict(action="b",kind="weak"),dict(action="b",kind="strong")]),
 dict(owners=[0,1,1],arcs=[arc(0,1),arc(0,2)],targets=[1]),
 dict(labels=[["s"],["s"],["t"]],transitions=[dict(arc(0,2),action="go"),dict(arc(1,2),action="go"),dict(arc(2,2),action="wait")]),
 dict(initial=[1,0],capacity=[1,1],transitions=[dict(consume=[1,0],produce=[0,1])]),cfg,cfg,dict(cfg,entry_defined=[])]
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
 def input_(k,t,v):inp[k]=t;data[k]=v;return "inputs."+k
 def add(id,op,args,want):
  ref=lambda x:isinstance(x,str) and x.startswith(("steps.","inputs."))
  steps.append(dict(id=id,use=op+"@1.0.0",**{"with":{k:dict(ref=v) if ref(v) else dict(value=v) for k,v in args.items()}}));out[id]=dict(ref="steps."+id);expected[id]=want
  lines.append("let "+id+"="+op+"@1.0.0("+",".join(k+"="+("$"+v if ref(v) else json.dumps(v)) for k,v in args.items())+");")
 ids=["ctl","ltl","buchi","fairness","game","bisim","petri","liveness","reaching","definite"]
 for i,id in enumerate(ids):
  if i==4:
   targets=expected["ctl"]["satisfying"];add("targets","object.get_array",dict(object="steps.ctl",field="satisfying"),targets)
   args=dict(owners=input_("owners","array",SAMPLES[i]["owners"]),arcs="inputs.ctl_arcs",targets="steps.targets")
  elif i in (8,9):
   args={k:"inputs.liveness_"+k for k in cfg}
   if i==9:args["entry_defined"]=input_("entry_defined","array",[])
  else:args={k:input_(id+"_"+k,PORTS[i][k],v) for k,v in SAMPLES[i].items()}
  add(id,OPS[i],args,ORACLES[i](**SAMPLES[i]))
 text="loom 1;\nformula finite_model65;\n"+"".join(f"input {k}: {v};\n" for k,v in inp.items())+"\n".join(lines)+"\n"+"".join(f"output {k}=$steps.{k};\n" for k in out)
 return dict(schema=1,name="finite_model65",inputs=inp,steps=steps,outputs=out),text,data,expected
def main():
 only=sys.argv[1]=="--oracle-only";cli=None if only else Path(sys.argv[1]).resolve(strict=True);rng=random.Random(652113);good=bad=0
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
  # Exhaustively check direct EF reachability on every directed 3-node graph
  # against graph-independent closure. Native select 64 masks; Go all512.
  for mask in range(512):
   arcs=[arc(i,j) for i in range(3) for j in range(3) if mask&(1<<(i*3+j))]
   d=dict(labels=[[],[],["p"]],arcs=arcs,initial=[0],formula=unary("EF",atom("p")))
   g=graph(3,arcs);want=[i for i in range(3) if 2 in closure(g,[i])]
   assert ctl(**d)["satisfying"]==want
   if mask%8==0:run(0,d)
  for _ in range(10):
   n=rng.randrange(1,5);arcs=[arc(i,j) for i in range(n) for j in range(n) if rng.randrange(3)==0];labels=[rng.choice([[],["p"],["q"],["p","q"]]) for _ in range(n)]
   for op in ["EX","AX","EF","AF","EG","AG"]:run(0,dict(labels=labels,arcs=arcs,initial=[0],formula=unary(op,atom("p"))))
   for op in ["EU","AU"]:run(0,dict(labels=labels,arcs=arcs,initial=[0],formula=binary(op,atom("p"),atom("q"))))
   for op in ["X","F","G"]:run(1,dict(labels=labels,formula=unary(op,atom("p"))))
   run(1,dict(labels=labels,formula=binary("U",atom("p"),atom("q"))))
   run(2,dict(node_count=n,arcs=arcs,initial=[0],acceptance_sets=[[i for i in range(n) if rng.choice([True,False])]]))
   loop=[dict(enabled=["a","b"] if rng.choice([True,False]) else ["a"],taken="a") for _ in range(n)]
   run(3,dict(loop=loop,rules=[dict(action="b",kind="weak"),dict(action="b",kind="strong")]))
   run(4,dict(owners=[rng.randrange(2) for _ in range(n)],arcs=arcs,targets=[n-1]))
   trans=[dict(x,action=rng.choice(["a","b"])) for x in arcs]
   run(5,dict(labels=labels,transitions=trans))
   transitions=[dict(consume=[1,0],produce=[0,1]),dict(consume=[0,1],produce=[1,0])]
   run(6,dict(initial=[rng.randrange(0,3),0],capacity=[2,2],transitions=transitions))
   blocks=[dict(uses=[v for v in ["a","b"] if rng.choice([True,False])],defines=[v for v in ["a","b"] if rng.choice([True,False])]) for _ in range(n)]
   for i in [7,8,9]:
    d=dict(blocks=blocks,arcs=arcs,entry=0)
    if i==9:d["entry_defined"]=["a"] if rng.choice([True,False]) else []
    run(i,d)
  # Empty acceptance-set list vs an empty acceptance set; explicit no-cycle.
  for sets,arcs in [([], [arc(0,0)]),([[]],[arc(0,0)]),([],[])]:
   run(2,dict(node_count=1,arcs=arcs,initial=[0],acceptance_sets=sets))
  run(0,dict(labels=[[]]*64,arcs=[],initial=[63],formula=dict(op="true")))
  run(1,dict(labels=[["p"]],formula=unary("X",atom("p"))))
  run(4,dict(owners=[1],arcs=[],targets=[]))
  run(6,dict(initial=[0],capacity=[0],transitions=[]))
  for i,x in [
   (0,dict(SAMPLES[0],formula=unary("X",atom("p")))),(0,dict(SAMPLES[0],arcs=[arc(0,1),arc(0,1)])),
   (1,dict(SAMPLES[1],formula=unary("AX",atom("p")))),(1,dict(labels=[],formula=atom("p"))),
   (2,dict(SAMPLES[2],acceptance_sets=[[4]])),(2,dict(SAMPLES[2],initial=[])),
   (3,dict(loop=[dict(enabled=["a"],taken="b")],rules=[])),(3,dict(SAMPLES[3],rules=[dict(action="b",kind="strong")]*2)),
   (4,dict(SAMPLES[4],owners=[2])),(5,dict(SAMPLES[5],transitions=[dict(arc(0,3),action="a")])),
   (6,dict(initial=[0],capacity=[1],transitions=[dict(consume=[0],produce=[1])])),
   (6,dict(initial=[2],capacity=[1],transitions=[])),
   (7,dict(cfg,blocks=[dict(uses=["a","a"],defines=[])])),
   (8,dict(cfg,entry=4)),(9,dict(cfg,entry_defined=["a","a"]))
  ]:run(i,x,True)
  here=Path(__file__).parent;j,t,d,e=bundle()
  strict(json.loads((here/"formula.json").read_text()),j);assert (here/"formula.loom").read_text()==t
  strict(json.loads((here/"input.json").read_text()),d);strict(json.loads((here/"expected.json").read_text()),e)
  if only:print(f"{good} planned positive references; 512 independent EF graphs; fixture exact; no native execution");return
  rs=[subprocess.run([cli,cmd,here/f,"--input",here/"input.json"],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,f in [("run","formula.json"),("run-text","formula.loom")]]
  assert all(x.returncode==0 and not x.stderr for x in rs) and rs[0].stdout==rs[1].stdout
  strict(json.loads(rs[0].stdout),e)
 print(f"{good} positive, {bad} whole refusals, both DSL; 11-step model-checking dataflow")
if __name__=="__main__":main()
