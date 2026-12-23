"""Independent finite-graph oracles, both DSLs, synthetic weighted graphs."""
from fractions import Fraction as F
from itertools import combinations,product
from pathlib import Path
from math import prod
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1178);hi=(1<<63)-1
def rat(x):return {"numerator":str(x.numerator),"denominator":str(x.denominator)}
def edge(a,b):return dict(a=a,b=b)
def weighted(a,b,w):return dict(a=a,b=b,weight=w)
def directed(a,b):return dict(from_=a,to=b)
def groups(vertices,edges):
 sets=[{v} for v in vertices]
 for a,b,_ in edges:
  x=next(s for s in sets if a in s);y=next(s for s in sets if b in s)
  if x is y:return None
  sets.remove(x);sets.remove(y);sets.append(x|y)
 return sets
def tree_sum(vertices,edges):
 return sum(prod(w for a,b,w in es) for es in combinations(edges,len(vertices)-1) if (g:=groups(vertices,es)) is not None and len(g)==1)
def component(n,edges,s):
 seen={s}
 while True:
  nxt=seen|{b for a,b,w in edges if a in seen}|{a for a,b,w in edges if b in seen}
  if nxt==seen:return seen
  seen=nxt
def resistance(n,edges,s,t):
 if s==t:return F(0)
 vertices=component(n,edges,s)
 if t not in vertices:return None
 es=[(a,b,w) for a,b,w in edges if a in vertices and b in vertices]
 # Two-component weighted spanning forest identity.
 numerator=0
 for forest in combinations(es,len(vertices)-2):
  g=groups(vertices,forest)
  if g is not None and len(g)==2 and not any(s in x and t in x for x in g):numerator+=prod(w for a,b,w in forest)
 return F(numerator,tree_sum(vertices,es))
def acyclic(n,edges,mask):
 adj=[[b for a,b in edges if a==i and not mask[b]] for i in range(n)]
 active=set()
 visited=set()
 def dfs(u):
  if u in active:return False
  if u in visited:return True
  active.add(u)
  for v in adj[u]:
   if not dfs(v):return False
  active.remove(u);visited.add(u);return True
 return all(dfs(i) for i in range(n) if not mask[i])
ports={
 "math.weighted_spanning_tree_sum_int":{"node_count":"int64","edges":"records"},
 "math.network_effective_resistance_int":{"node_count":"int64","edges":"records","source":"int64","target":"int64"},
 "optimization.minimum_graph_coloring_int":{"node_count":"int64","edges":"records"},
 "optimization.maximum_weight_clique_int":{"weights":"array","edges":"records"},
 "optimization.maximum_weight_cut_int":{"node_count":"int64","edges":"records"},
 "optimization.minimum_feedback_vertex_set_int":{"weights":"array","edges":"records"},
}
with tempfile.TemporaryDirectory(prefix="exact-graph-opt-") as tmp:
 p=Path(tmp);count=refusals=0
 def run(name,inp,reject=False):
  global count,refusals
  op=name+"@1.0.0";ps=ports[name];j=p/"f.json";t=p/"f.loom";q=p/"input.json"
  j.write_text(json.dumps({"schema":1,"name":"probe","inputs":ps,"steps":[{"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in ps}}],"outputs":{"report":{"ref":"steps.r"}}}))
  t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ps.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ps)+");\noutput report=$steps.r;\n")
  q.write_text(json.dumps(inp))
  rs=[subprocess.run([cli,c,path,"--input",q],capture_output=True,timeout=20) for c,path in [("run",j),("run-text",t)]]
  if reject:
   assert all(r.returncode!=0 and not r.stdout.strip() for r in rs),(name,inp,[(r.returncode,r.stdout,r.stderr) for r in rs]);refusals+=1;return
  assert all(r.returncode==0 for r in rs),(name,inp,[r.stderr for r in rs]);assert rs[0].stdout==rs[1].stdout;count+=1;return json.loads(rs[0].stdout)["report"]
 for _ in range(16):
  n=rng.randrange(1,6);edges=[(a,b,rng.choice([1,2,hi])) for a,b in combinations(range(n),2) if rng.randrange(2)]
  inp=dict(node_count=n,edges=[weighted(a,b,w) for a,b,w in edges])
  assert run("math.weighted_spanning_tree_sum_int",inp)==str(tree_sum(set(range(n)),edges))
  s,t=rng.randrange(n),rng.randrange(n);r=resistance(n,edges,s,t)
  assert run("math.network_effective_resistance_int",dict(inp,source=s,target=t))==dict(connected=r is not None,resistance=rat(r) if r is not None else None)
  n=rng.randrange(1,7);es={(a,b) for a,b in combinations(range(n),2) if rng.randrange(2)}
  edges=[edge(a,b) for a,b in sorted(es)]
  for k in range(1,n+1):
   winners=(c for c in product(range(k),repeat=n) if all(c[a]!=c[b] for a,b in es));winner=next(winners,None)
   if winner is not None:break
  assert run("optimization.minimum_graph_coloring_int",dict(node_count=n,edges=edges))==dict(color_count=k,colors=list(winner))
  weights=[rng.choice([0,1,2,hi]) for j in range(n)]
  neg,mask=min((-sum(w*b for w,b in zip(weights,mask)),mask) for mask in product((0,1),repeat=n) if all((a,b) in es for a,b in combinations([j for j,b in enumerate(mask) if b],2)))
  assert run("optimization.maximum_weight_clique_int",dict(weights=weights,edges=edges))==dict(weight=str(-neg),ordinals=[j for j,b in enumerate(mask) if b])
  esw=[(a,b,rng.choice([1,2,hi])) for a,b in sorted(es)]
  neg,mask=min((-sum(w for a,b,w in esw if mask[a]!=mask[b]),mask) for mask in product((0,1),repeat=n))
  assert run("optimization.maximum_weight_cut_int",dict(node_count=n,edges=[weighted(a,b,w) for a,b,w in esw]))==dict(weight=str(-neg),side_one=[j for j,b in enumerate(mask) if b])
  arcs={(a,b) for a,b in product(range(n),repeat=2) if rng.randrange(4)==0}
  cost,mask=min((sum(w*b for w,b in zip(weights,mask)),mask) for mask in product((0,1),repeat=n) if acyclic(n,arcs,mask))
  assert run("optimization.minimum_feedback_vertex_set_int",dict(weights=weights,edges=[{"from":a,"to":b} for a,b in sorted(arcs)]))==dict(weight=str(cost),ordinals=[j for j,b in enumerate(mask) if b])
 # Actual cap/analytic cases.
 edges=[weighted(i,i+1,hi) for i in range(15)]
 assert run("math.weighted_spanning_tree_sum_int",dict(node_count=16,edges=edges))==str(hi**15)
 assert run("math.network_effective_resistance_int",dict(node_count=16,edges=edges,source=0,target=15))==dict(connected=True,resistance=rat(F(15,hi)))
 n=10;assert run("optimization.minimum_graph_coloring_int",dict(node_count=n,edges=[edge(a,b) for a,b in combinations(range(n),2)]))==dict(color_count=n,colors=list(range(n)))
 n=18;assert run("optimization.maximum_weight_clique_int",dict(weights=[hi]*n,edges=[edge(a,b) for a,b in combinations(range(n),2)]))==dict(weight=str(n*hi),ordinals=list(range(n)))
 n=16;assert run("optimization.maximum_weight_cut_int",dict(node_count=n,edges=[weighted(0,j,hi) for j in range(1,n)]))==dict(weight=str(15*hi),side_one=list(range(1,n)))
 n=14;assert run("optimization.minimum_feedback_vertex_set_int",dict(weights=[hi]*n,edges=[{"from":j,"to":(j+1)%n} for j in range(n)]))==dict(weight=str(hi),ordinals=[n-1])
 for name,inp in [
  ("math.weighted_spanning_tree_sum_int",dict(node_count=17,edges=[])),
  ("math.weighted_spanning_tree_sum_int",dict(node_count=2,edges=[weighted(0,1,0)])),
  ("math.network_effective_resistance_int",dict(node_count=2,edges=[weighted(0,1,1)],source=0,target=2)),
  ("optimization.minimum_graph_coloring_int",dict(node_count=2,edges=[edge(0,1),edge(1,0)])),
  ("optimization.minimum_graph_coloring_int",dict(node_count=11,edges=[])),
  ("optimization.maximum_weight_clique_int",dict(weights=[-1],edges=[])),
  ("optimization.maximum_weight_cut_int",dict(node_count=2,edges=[weighted(0,0,1)])),
  ("optimization.minimum_feedback_vertex_set_int",dict(weights=[1],edges=[{"from":0,"to":1}])),
  ("optimization.minimum_feedback_vertex_set_int",dict(weights=[1],edges=[{"from":0,"to":0}]*2)),
 ]:run(name,inp,reject=True)
 print(f"PASS {count} independent exact graph optimization cases/{refusals} refusals both DSL")
