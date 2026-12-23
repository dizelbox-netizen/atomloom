"""Independent synthetic exact objectives, constraints and receipt checks."""
from fractions import Fraction as F
from pathlib import Path
from itertools import product,combinations
from functools import lru_cache
import tempfile,random,json,subprocess,sys
cli=Path(sys.argv[1]).resolve();rng=random.Random(819);lo,hi=-(1<<63),(1<<63)-1
def f(q):return F(int(q["numerator"]),int(q["denominator"]))
with tempfile.TemporaryDirectory(prefix="exact-model-optimization-") as tmp:
 p=Path(tmp);count=0
 def run(name,ports,inputs):
  global count
  op=name+"@1.0.0";j=p/"flow.json";t=p/"flow.loom";q=p/"input.json"
  j.write_text(json.dumps({"schema":1,"name":"probe","inputs":ports,"steps":[{"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in ports}}],"outputs":{"report":{"ref":"steps.r"}}}))
  t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ports)+");\noutput report=$steps.r;\n");q.write_text(json.dumps(inputs))
  rs=[subprocess.run([cli,cmd,path,"--input",q],capture_output=True,timeout=20) for cmd,path in [("run",j),("run-text",t)]]
  assert all(r.returncode==0 for r in rs),[r.stderr for r in rs]
  assert rs[0].stdout==rs[1].stdout;count+=1;return json.loads(rs[0].stdout)["report"]
 for _ in range(16):
  vals=[lo,hi,-1,0,1,2];n=rng.randrange(1,7);x=[rng.choice(vals) for _ in range(n)];target=rng.randrange(0,8)
  r=run("optimization.simplex_projection_int",{"samples":"array","target":"int64"},{"samples":x,"target":target})
  a=[f(v) for v in r["values"]];assert len(a)==n and sum(a)==target and min(a)>=0
  if target==0:assert r["threshold"] is None
  else:
   # Exhaustively test every possible active set.
   candidates=[]
   for k in range(1,n+1):
    for ids in combinations(range(n),k):
     tau=F(sum(x[i] for i in ids)-target,k);v=[max(F(z)-tau,0) for z in x]
     if sum(v)==target and tuple(i for i,z in enumerate(v) if z>0)==ids:candidates.append(v)
   assert candidates==[a] and all(v==max(F(z)-f(r["threshold"]),0) for v,z in zip(a,x))
  caps=[rng.randrange(0,5) for _ in x];target=rng.randrange(0,9)
  r=run("optimization.bounded_quadratic_allocation_int",{"rows":"records","target":"int64"},{"rows":[{"desired":v,"capacity":c} for v,c in zip(x,caps)],"target":target})
  best=min((sum((a-b)**2 for a,b in zip(v,x)) for v in product(*(range(c+1) for c in caps)) if sum(v)==target),default=None)
  if best is None:assert r=={"feasible":False,"allocation":None,"squared_error":None}
  else:
   a=r["allocation"];assert r["feasible"] and sum(a)==target and all(0<=v<=c for v,c in zip(a,caps)) and int(r["squared_error"])==sum((v-z)**2 for v,z in zip(a,x))==best
  w=[rng.choice([1,2,hi]) for _ in x]
  def block(a,b):
   m=F(sum(x[i]*w[i] for i in range(a,b)),sum(w[a:b]));return m,sum(w[i]*(x[i]-m)**2 for i in range(a,b))
  best=None
  for k in range(n):
   for cuts in combinations(range(1,n),k):
    bounds=(0,*cuts,n);v=[block(a,b) for a,b in zip(bounds,bounds[1:])]
    if any(a[0]>b[0] for a,b in zip(v,v[1:])):continue
    cost=sum(q[1] for q in v);best=cost if best is None else min(best,cost)
  r=run("optimization.isotonic_regression_int",{"rows":"records"},{"rows":[{"value":v,"weight":q} for v,q in zip(x,w)]})
  end=0;prior=None;cost=F(0)
  for q in r["blocks"]:
   a,b=q["start"],q["end"];assert a==end<b;end=b;m,s=block(a,b);assert f(q["mean"])==m and f(q["sse"])==s and int(q["weight"])==sum(w[a:b]);assert prior is None or prior<=m;prior=m;cost+=s
  assert end==n and f(r["total_sse"])==cost==best
  k=rng.randrange(1,n+1);order=sorted(range(n),key=lambda i:(x[i],i))
  def cluster(a,b):
   ids=order[a:b];center=sorted(x[i] for i in ids)[(len(ids)-1)//2];return center,sum(abs(x[i]-center) for i in ids),ids
  best=min(sum(cluster(a,b)[1] for a,b in zip((0,*cuts),(*cuts,n))) for cuts in combinations(range(1,n),k-1))
  r=run("optimization.cluster_1d_k_median_int",{"samples":"array","cluster_count":"int64"},{"samples":x,"cluster_count":k});end=0;cost=0
  assert len(r["clusters"])==k
  for q in r["clusters"]:
   m,c,ids=cluster(end,end+len(q["ordinals"]));assert q["ordinals"]==ids and q["median"]==m and int(q["cost"])==c;cost+=c;end+=len(ids)
  assert end==n and int(r["total_cost"])==cost==best
  w=[rng.choice([0,1,2,hi]) for _ in x]
  @lru_cache(None)
  def optimum(a,b):return 0 if a==b else sum(w[a:b])+min(optimum(a,k)+optimum(k+1,b) for k in range(a,b))
  r=run("optimization.optimal_search_tree_int",{"frequencies":"array"},{"frequencies":w});nodes=r["nodes"];seen=set()
  def walk(a,b,parent,depth):
   if a==b:return 0
   roots=[v for v in nodes[a:b] if v["parent"]==parent];assert len(roots)==1;q=roots[0];k=q["ordinal"];assert a<=k<b and q["depth"]==depth and k not in seen;seen.add(k)
   return w[k]*depth+walk(a,k,k,depth+1)+walk(k+1,b,k,depth+1)
  assert r["root"]==next(v["ordinal"] for v in nodes if v["parent"] is None)
  assert int(r["weighted_depth"])==walk(0,n,None,1)==optimum(0,n) and len(seen)==n
  n=rng.randrange(1,4);a=[[rng.choice(vals) for _ in range(n)] for _ in range(n)];ex=rng.randrange(0,8);b=[[int(i==j) for j in range(n)] for i in range(n)]
  for _ in range(ex):b=[[sum(b[i][k]*a[k][j] for k in range(n)) for j in range(n)] for i in range(n)]
  assert run("math.matrix_power_int",{"matrix":"array","exponent":"int64"},{"matrix":a,"exponent":ex})==[[str(v) for v in row] for row in b]
 print(f"{count} exact exhaustive synthetic objectives and witnesses both DSL")
