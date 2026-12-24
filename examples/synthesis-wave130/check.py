"""Independent finite typed-table/formula planning references; no real execution."""
import itertools,json,sys,tempfile,subprocess,random,heapq
from pathlib import Path
P=Path(__file__).parent
OPS=[
("synthesize","logic.minimum_cost_finite_semantic_expression_int",dict(model="object",examples="records",target_type="int64",max_nodes="int64"),"s130Synthesize"),
("sketch","logic.complete_shared_literal_hole_sketch_int",dict(model="object",nodes="records",holes="records",examples="records"),"s130Sketch"),
("repair","logic.minimum_declared_dag_operator_repair_int",dict(model="object",nodes="records",examples="records"),"s130Repair"),
("query","optimization.minimum_expected_multiclass_query_tree_int",dict(scenarios="records",costs="array"),"s130Query"),
("precondition","logic.enumerate_finite_partial_dag_precondition_int",dict(model="object",nodes="records",allowed="array"),"s130Precondition"),
("nondet","logic.exact_shared_nondeterministic_dag_outputs_int",dict(model="object",nodes="records",assignments="array"),"s130Nondet"),
("memory","optimization.minimum_peak_live_dag_schedule_int",dict(nodes="records",outputs="array"),"s130Memory"),
("recompute","optimization.minimum_cost_bounded_dag_recomputation_int",dict(nodes="records",outputs="array",memory="int64"),"s130Recompute"),
("macro","optimization.minimum_shared_macro_dictionary_parse_cost_int",dict(sequences="array",macros="records"),"s130Macro"),
("critical","logic.enumerate_first_order_rewrite_critical_overlaps_int",dict(rules="records"),"s130Critical"),
("rewrite","logic.explore_bounded_ground_rewrite_graph_int",dict(rules="records",start="object",state_limit="int64",node_limit="int64"),"s130Rewrite")]
def exact(a,b):
 assert type(a) is type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:exact(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):exact(x,y)
 else:assert a==b,(a,b)
key=lambda x:json.dumps(x,sort_keys=True,separators=(",",":"))
def call(m,op,a):
 o=m["operators"][op]
 if None in a:return None
 k=0
 for t,x in zip(o["args"],a):k=k*m["sizes"][t]+x
 return o["table"][k]
def synthesize(d):
 # Full explicit syntax tree enumeration, no quotient or semantic pruning.
 m=d["model"];n=d["max_nodes"];trees=[[] for _ in range(n+1)]
 def partitions(n,k):
  if k==0:
   if n==0:yield ()
   return
  for i in range(1,n+1):
   for a in partitions(n-i,k-1):yield (i,)+a
 for k in range(1,n+1):
  if k==1:trees[k]+=[(t,0,dict(input=i)) for i,t in enumerate(m["inputs"])]
  for i,o in enumerate(m["operators"]):
   for sizes in partitions(k-1,len(o["args"])):
    for a in itertools.product(*(trees[z] for z in sizes)):
     if [x[0] for x in a]==o["args"]:trees[k].append((o["result"],o["cost"]+sum(x[1] for x in a),dict(op=i,args=[x[2] for x in a])))
 def eval(t,v):
  return v[t["input"]] if "input" in t else call(m,t["op"],[eval(a,v) for a in t["args"]])
 opts=[(co,k,key(t),t) for k in range(1,n+1) for typ,co,t in trees[k] if typ==d["target_type"] and all(eval(t,x["values"])==x["output"] for x in d["examples"])]
 if not opts:return dict(found=False,cost=None,nodes=None,tree=None)
 co,k,_,t=min(opts,key=lambda x:x[:3]);return dict(found=True,cost=co,nodes=k,tree=t)
def ev(m,ns,values,holes=None,choices=None):
 out=[]
 for i,n in enumerate(ns):
  if "input" in n:v=values[n["input"]]
  elif "hole" in n:v=holes[n["hole"]]
  else:
   op=n["ops"][choices[i]] if choices is not None else n["op"]
   v=call(m,op,[out[j] for j in n["args"]])
  if v is None:return None
  out.append(v)
 return out[-1]
def sketch(d):
 m=d["model"];hs=d["holes"];x=[]
 for ids in itertools.product(*(range(len(h["values"])) for h in hs)):
  v=[h["values"][i] for i,h in zip(ids,hs)]
  if all(ev(m,d["nodes"],a["values"],v)==a["output"] for a in d["examples"]):x.append((sum(h["costs"][i] for i,h in zip(ids,hs)),ids,v))
 if not x:return dict(solutions=0,cost=None,values=None)
 c,_,v=min(x);return dict(solutions=len(x),cost=c,values=v)
def repair(d):
 ns=d["nodes"];opts=[]
 for ids in itertools.product(*(range(len(n.get("ops",[None]))) for n in ns)):
  if all(ev(d["model"],ns,a["values"],choices=ids)==a["output"] for a in d["examples"]):
   opts.append((sum(i!=0 for i in ids),sum(n.get("costs",[0])[i] for n,i in zip(ns,ids)),ids))
 if not opts:return dict(found=False,changes=None,cost=None,operators=None)
 n,c,ids=min(opts);return dict(found=True,changes=n,cost=c,operators=[a["ops"][i] if "ops" in a else None for a,i in zip(ns,ids)])
def query(d):
 s=d["scenarios"];cost=d["costs"]
 # Enumerate all complete query trees recursively and retain lowest weighted cost.
 def trees(ids):
  labs={s[i]["label"] for i in ids}
  if len(labs)==1:yield 0,dict(label=next(iter(labs)));return
  for q,co in enumerate(cost):
   parts=[[i for i in ids if s[i]["answers"][q]==z] for z in sorted({s[i]["answers"][q] for i in ids})]
   if len(parts)==1:continue
   for x in itertools.product(*(trees(p) for p in parts)):
    yield co*sum(s[i]["weight"] for i in ids)+sum(t[0] for t in x),dict(query=q,branches=[dict(answer=s[p[0]]["answers"][q],child=t[1]) for p,t in zip(parts,x)])
 opts=list(trees(list(range(len(s)))));w=sum(a["weight"] for a in s)
 if not opts:return dict(found=False,weighted_cost=None,total_weight=w,tree=None)
 v,t=min(opts,key=lambda x:x[0]);return dict(found=True,weighted_cost=v,total_weight=w,tree=t)
def precondition(d):
 m=d["model"];r=dict(safe=[],wrong=[],undefined=[])
 for a in itertools.product(*(range(m["sizes"][i]) for i in m["inputs"])):
  x=ev(m,d["nodes"],a);r["undefined" if x is None else "safe" if x in d["allowed"] else "wrong"].append(dict(values=list(a),output=x))
 return r
def nondet(d):
 rows=[]
 for a in d["assignments"]:
  paths=[[]];dead=False
  for n in d["nodes"]:
   nxt=[]
   for v in paths:
    z=[a[n["input"]]] if "input" in n else call(d["model"],n["op"],[v[i] for i in n["args"]])
    if not z:dead=True
    nxt.extend(v+[x] for x in z)
   paths=nxt
  rows.append(dict(values=a,possible_outputs=sorted({v[-1] for v in paths}),undefined_branch=dead))
 return dict(rows=rows)
def memory(d):
 ns=d["nodes"];pins=set(d["outputs"]);n=len(ns)
 # Exhaustive schedules objective then suffix-optimal tie (equivalent local DP).
 def ways(done):
  if len(done)==n:yield (0,[]);return
  resident={i for i in done if i in pins or any(i in x["deps"] for j,x in enumerate(ns) if j not in done)}
  for i,x in enumerate(ns):
   if i not in done and set(x["deps"])<=done:
    live=sum(ns[j]["size"] for j in resident)+x["size"]
    for v,tail in ways(done|{i}):yield max(live,v),[i]+tail
 # To model local suffix tie, choose smallest local next among min peak, recurse.
 def choose(done):
  if len(done)==n:return []
  _,p=min(ways(done),key=lambda a:(a[0],a[1][0]));return [p[0]]+choose(done|{p[0]})
 p=min(v for v,_ in ways(set()));return dict(peak=p,order=choose(set()))
def recompute(d):
 ns=d["nodes"];pin=sum(1<<i for i in d["outputs"]);cap=d["memory"]
 # Independent heap Dijkstra, strict improvement and smallest state ties.
 dist={0:0};q=[(0,0)];prev={};done=set()
 while q:
  co,u=heapq.heappop(q)
  if u in done:continue
  done.add(u)
  if u&pin==pin:
   out=[]
   while u:
    u,a=prev[u];out.append(a)
   return dict(found=True,cost=co,actions=out[::-1])
  used=sum(x["size"] for i,x in enumerate(ns) if u>>i&1)
  for i,x in enumerate(ns):
   if u>>i&1:v=u^(1<<i);a=dict(drop=i);c=0
   elif all(u>>j&1 for j in x["deps"]) and used+x["size"]<=cap:v=u|(1<<i);a=dict(compute=i);c=x["cost"]
   else:continue
   if v not in done and co+c<dist.get(v,10**99):dist[v]=co+c;prev[v]=(u,a);heapq.heappush(q,(co+c,v))
 return dict(found=False,cost=None,actions=[])
def macro(d):
 ms=d["macros"];best=None
 for mask in range(1<<len(ms)):
  ids=[i for i in range(len(ms)) if mask>>i&1];cost=sum(ms[i]["dictionary_cost"] for i in ids);paths=[]
  for s in d["sequences"]:
   def parses(k):
    if k==len(s):yield 0,[];return
    for c,p in parses(k+1):yield c+1,[dict(literal=s[k])]+p
    for i in ids:
     a=ms[i]["tokens"]
     if s[k:k+len(a)]==a:
      for c,p in parses(k+len(a)):yield c+ms[i]["use_cost"],[dict(macro=i)]+p
   c,p=min(parses(0),key=lambda x:x[0]);cost+=c;paths.append(p)
  if best is None or cost<best[0]:best=(cost,ids,paths)
 return dict(cost=best[0],macros=best[1],parses=best[2])
def term(f,*args):return dict(f=f,args=list(args))
def var(v):return dict(v=v)
def rename(t,n):return var(t["v"]+n) if "v" in t else term(t["f"],*(rename(x,n) for x in t["args"]))
def subst(t,b):return subst(b[t["v"]],b) if "v" in t and t["v"] in b else t if "v" in t else term(t["f"],*(subst(x,b) for x in t["args"]))
def vs(t):return {t["v"]} if "v" in t else set().union(*(vs(x) for x in t["args"]))
def unify(a,b):
 equations=[(a,b)];out={}
 while equations:
  x,y=equations.pop(0);x,y=subst(x,out),subst(y,out)
  if x==y:continue
  if "v" in y and "v" not in x:x,y=y,x
  if "v" in x:
   if x["v"] in vs(y):return None
   out[x["v"]]=y
  elif x["f"]==y["f"] and len(x["args"])==len(y["args"]):equations=list(zip(x["args"],y["args"]))+equations
  else:return None
 return out
def positions(t,p=()):
 yield p,t
 for i,a in enumerate(t.get("args",[])):yield from positions(a,p+(i,))
def replace(t,p,v):
 if not p:return v
 a=t["args"][:];a[p[0]]=replace(a[p[0]],p[1:],v);return term(t["f"],*a)
def critical(d):
 rows=[]
 for i,r in enumerate(d["rules"]):
  for j,s in enumerate(d["rules"]):
   l,b=rename(s["lhs"],1000),rename(s["rhs"],1000)
   for p,t in positions(r["lhs"]):
    if "v" in t:continue
    u=unify(t,l)
    if u is not None:rows.append(dict(outer=i,inner=j,position=list(p),overlap=subst(r["lhs"],u),outer_result=subst(r["rhs"],u),inner_result=subst(replace(r["lhs"],p,b),u),bindings=[dict(variable=k,term=subst(u[k],u)) for k in sorted(u)]))
 return dict(overlaps=rows)
def match(p,t):
 if "v" in p:return {p["v"]:t}
 if "v" in t or p["f"]!=t["f"] or len(p["args"])!=len(t["args"]):return None
 out={}
 for a,b in zip(p["args"],t["args"]):
  m=match(a,b)
  if m is None or any(k in out and out[k]!=v for k,v in m.items()):return None
  out.update(m)
 return out
def rewrite(d):
 states=[d["start"]];edges=[];normal=[];trunc=False;adj=[]
 for i,t in enumerate(states):
  adj.append([]);applied=False
  for j,r in enumerate(d["rules"]):
   for p,x in positions(t):
    m=match(r["lhs"],x)
    if m is None:continue
    applied=True;y=replace(t,p,subst(r["rhs"],m))
    if len(list(positions(y)))>d["node_limit"]:trunc=True;continue
    if y not in states:
     if len(states)==d["state_limit"]:trunc=True;continue
     states.append(y)
    z=states.index(y);adj[i].append(z);edges.append({"from":i,"to":z,"rule":j,"position":list(p)})
  if not applied:normal.append(i)
 done=set()
 def dfs(i,path):
  if i in path:return path[path.index(i):]+[i]
  if i in done:return []
  for j in adj[i]:
   a=dfs(j,path+[i])
   if a:return a
  done.add(i);return []
 return dict(states=states,edges=edges,normal_forms=normal,cycle=dfs(0,[]),truncated=trunc)
REF=[synthesize,sketch,repair,query,precondition,nondet,memory,recompute,macro,critical,rewrite]
def model():
 return dict(sizes=[3],inputs=[0,0],operators=[dict(args=[0,0],result=0,cost=2,table=[(i+j)%3 for i in range(3) for j in range(3)]),dict(args=[0,0],result=0,cost=1,table=[(i*j)%3 for i in range(3) for j in range(3)]),dict(args=[0],result=0,cost=1,table=[1,2,0]),dict(args=[0],result=0,cost=1,table=[None,0,1])])
def fixture():
 m=model();ex=[dict(values=[0,1],output=1),dict(values=[1,2],output=0),dict(values=[2,0],output=2)]
 mem=[dict(deps=[],size=2,cost=3),dict(deps=[],size=3,cost=1),dict(deps=[0,1],size=2,cost=2),dict(deps=[0],size=1,cost=1),dict(deps=[2,3],size=2,cost=1)]
 rules=[dict(lhs=term(1,var(0)),rhs=var(0)),dict(lhs=term(1,term(0)),rhs=term(2))]
 nd=dict(sizes=[2],inputs=[],operators=[dict(args=[],result=0,cost=1,table=[[0,1]]),dict(args=[0,0],result=0,cost=1,table=[[0],[1],[1],[0]])])
 return [
 dict(model=m,examples=ex,target_type=0,max_nodes=4),
 dict(model=m,nodes=[dict(input=0),dict(hole=0),dict(op=0,args=[0,1]),dict(op=0,args=[2,1])],holes=[dict(type=0,values=[0,1,2],costs=[0,4,2])],examples=[dict(values=[0,1],output=1),dict(values=[1,0],output=2)]),
 dict(model=m,nodes=[dict(input=0),dict(input=1),dict(ops=[1,0],costs=[0,3],args=[0,1])],examples=ex),
 dict(scenarios=[dict(label=0,weight=3,answers=[0,1]),dict(label=1,weight=1,answers=[1,1]),dict(label=2,weight=2,answers=[1,2])],costs=[1,2]),
 dict(model=m,nodes=[dict(input=0),dict(op=3,args=[0])],allowed=[0]),
 dict(model=nd,nodes=[dict(op=0,args=[]),dict(op=1,args=[0,0])],assignments=[[]]),
 dict(nodes=mem,outputs=[4]),dict(nodes=mem,outputs=[4],memory=7),
 dict(sequences=[[1,2,1,2,3],[1,2,1,2]],macros=[dict(tokens=[1,2],dictionary_cost=1,use_cost=1),dict(tokens=[1,2,3],dictionary_cost=2,use_cost=1)]),
 dict(rules=rules),dict(rules=rules,start=term(1,term(1,term(0))),state_limit=16,node_limit=16)]
def cases():
 for i,d in enumerate(fixture()):yield i,d
 r=random.Random(130)
 for _ in range(9):
  d=fixture()[0];d["examples"]=[dict(values=[r.randrange(3),r.randrange(3)],output=r.randrange(3)) for i in range(3)];yield 0,d
  d=fixture()[1];d["holes"][0]["costs"]=[r.randrange(5) for i in range(3)];d["examples"][0]["output"]=r.randrange(3);yield 1,d
  d=fixture()[2];d["examples"][0]["output"]=r.randrange(3);yield 2,d
  d=fixture()[3];d["costs"]=[r.randrange(1,5),r.randrange(1,5)];d["scenarios"][1]["weight"]=r.randrange(1,5);yield 3,d
  d=fixture()[4];d["allowed"]=[r.randrange(3)];yield 4,d
  d=fixture()[5];d["model"]["operators"][1]["table"]=[r.choice([[],[0],[1],[0,1]]) for i in range(4)];yield 5,d
  d=fixture()[6];[n.update(size=r.randrange(1,5)) for n in d["nodes"]];yield 6,d
  d=fixture()[7];d["memory"]=r.randrange(3,11);yield 7,d
  d=fixture()[8];[m.update(dictionary_cost=r.randrange(4)) for m in d["macros"]];yield 8,d
  d=fixture()[9];d["rules"].append(dict(lhs=term(3,term(1,var(1))),rhs=term(3,var(1))));yield 9,d
  d=fixture()[10];d["state_limit"]=r.randrange(1,8);yield 10,d
 yield 10,dict(rules=[dict(lhs=term(0),rhs=term(1)),dict(lhs=term(1),rhs=term(0))],start=term(0),state_limit=5,node_limit=5)
 yield 10,dict(rules=[dict(lhs=term(0),rhs=term(1,term(0)))],start=term(0),state_limit=5,node_limit=2)
 yield 3,dict(scenarios=[dict(label=0,weight=1,answers=[0]),dict(label=1,weight=1,answers=[0])],costs=[1])
 # Exhaustive target vectors on 3 fixed input assignments, full syntax search.
 for want in itertools.product(range(3),repeat=3):
  yield 0,dict(model=model(),examples=[dict(values=v,output=y) for v,y in zip(([0,1],[1,2],[2,0]),want)],target_type=0,max_nodes=4)
 # Repeated-variable matching and explicit occurs-check unification witnesses.
 yield 9,dict(rules=[dict(lhs=term(2,var(0),var(0)),rhs=term(0)),dict(lhs=term(2,var(1),term(1,var(1))),rhs=term(0))])
 yield 10,dict(rules=[dict(lhs=term(2,var(0),var(0)),rhs=term(0))],start=term(2,term(0),term(1)),state_limit=4,node_limit=4)
 yield 10,dict(rules=[dict(lhs=term(2,var(0),var(0)),rhs=term(0))],start=term(2,term(1),term(1)),state_limit=4,node_limit=4)
def refusals():
 for i,d in enumerate(fixture()):
  d[next(iter(d))]=False;yield i,d
 d=fixture()[0];d["model"]["operators"][0]["table"]=[];yield 0,d
 d=fixture()[1];d["nodes"][1]["hole"]=-1;yield 1,d
 d=fixture()[2];d["nodes"][2]["ops"]=[1,2];yield 2,d
 d=fixture()[3];d["scenarios"][0]["weight"]=0;yield 3,d
 d=fixture()[6];d["nodes"][1]["deps"]=[0,0];yield 6,d
 d=fixture()[8];d["macros"][0]["tokens"]=[1];yield 8,d
 d=fixture()[9];d["rules"][0]["rhs"]=var(63);yield 9,d
 d=fixture()[10];d["start"]=var(0);yield 10,d
 d=fixture()[0];d["max_nodes"]=9;yield 0,d
 d=fixture()[7];d["memory"]=16000001;yield 7,d
def examples():
 inputs={};ports={};steps=[];out={};source="loom 1;\nformula synthesis_wave130;\n"
 for (name,op,ps,_),d,f in zip(OPS,fixture(),REF):
  for k,t in ps.items():key=name+"_"+k;inputs[key]=d[k];ports[key]=t;source+=f"input {key}: {t};\n"
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+name+"_"+k) for k in ps}}));out[name]=f(d)
 for name,op,ps,_ in OPS:source+=f"let {name} = {op}@1.0.0("+", ".join(k+"=$inputs."+name+"_"+k for k in ps)+");\n"
 for name,*_ in OPS:source+=f"output {name} = $steps.{name};\n"
 return inputs,dict(schema=1,name="synthesis_wave130",inputs=ports,steps=steps,outputs={name:dict(ref="steps."+name) for name,*_ in OPS}),source,out
def main():
 inputs,formula,source,out=examples()
 if sys.argv[1:]==["--write-fixtures"]:
  for k,v in (("input.json",inputs),("formula.json",formula),("expected.json",out)):(P/k).write_text(json.dumps(v,indent=2)+"\n")
  (P/"formula.loom").write_text(source);return
 exact(inputs,json.loads((P/"input.json").read_text()));exact(formula,json.loads((P/"formula.json").read_text()));exact(out,json.loads((P/"expected.json").read_text()));assert source==(P/"formula.loom").read_text()
 tests=[(i,d,REF[i](d)) for i,d in cases()];assert len(tests)==143
 print(f"oracle-only {len(tests)} finite positives (including exhaustive 27 target vectors) + bundle; native {len(tests)}/{len(list(refusals()))} planned")
 if sys.argv[1:]==["--oracle-only"]:return
 if len(sys.argv)!=2:raise SystemExit("provide exact native binary")
 exe=str(Path(sys.argv[1]).resolve(strict=True))
 def call(*args):return subprocess.run([exe,*map(str,args)],capture_output=True,timeout=60)
 a=call("run-text",P/"formula.loom","--input",P/"input.json");b=call("run",P/"formula.json","--input",P/"input.json")
 assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout;exact(json.loads(a.stdout),out)
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);i=p/"input.json";j=p/"formula.json";l=p/"formula.loom"
  for ix,d,w,bad in [(x,y,z,False) for x,y,z in tests]+[(x,y,None,True) for x,y in refusals()]:
   name,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name="synthesis130_"+name,inputs=ports,steps=[dict(id="result",use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.result")))))
   l.write_text("loom 1; formula synthesis130_"+name+"; "+"".join("input "+k+": "+v+"; " for k,v in ports.items())+"let result = "+op+"@1.0.0("+", ".join(k+"=$inputs."+k for k in ports)+"); output result=$steps.result;\n");i.write_text(json.dumps(d))
   a=call("run-text",l,"--input",i);b=call("run",j,"--input",i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print("native dual DSL PASS")
if __name__=="__main__":main()
