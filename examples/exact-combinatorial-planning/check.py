"""Independent exact combinatorics/planning oracles; both DSLs, synthetic values."""
from itertools import permutations,product
from functools import lru_cache
from math import factorial
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1148);lo,hi=-(1<<63),(1<<63)-1
ports={
 "math.integer_partition_count_int":{"n":"int64","max_part":"int64","distinct":"bool"},
 "math.multiset_permutation_rank_int":{"sequence":"array"},
 "math.multiset_permutation_unrank_int":{"multiset":"array","rank":"string"},
 "math.linear_congruence_int":{"a":"int64","b":"int64","modulus":"int64"},
 "optimization.minimum_weight_vertex_cover_tree_int":{"weights":"array","edges":"records"},
 "optimization.multiple_choice_budget_int":{"groups":"records","budget":"int64"},
}
@lru_cache(maxsize=None)
def partition(n,m,distinct):
 if n==0:return 1
 if n<0 or m==0:return 0
 return sum(partition(n-p,p-int(distinct),distinct) for p in range(1,min(n,m)+1))
def pentagonal_count(n):
 # Euler recurrence for unrestricted partitions independent of part-by-part DP.
 p=[1]
 for i in range(1,n+1):
  x=0;k=1
  while k*(3*k-1)//2<=i:
   for g in (k*(3*k-1)//2,k*(3*k+1)//2):
    if g<=i:x+=(-1)**(k-1)*p[i-g]
   k+=1
  p.append(x)
 return p[n]
with tempfile.TemporaryDirectory(prefix="exact-combinatorial-") as tmp:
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
  n,m=rng.randrange(0,25),rng.randrange(1,25);d=bool(rng.randrange(2))
  assert run("math.integer_partition_count_int",dict(n=n,max_part=m,distinct=d))==str(partition(n,m,d))
  a=[rng.choice([lo,hi,-1,0,2]) for j in range(rng.randrange(1,8))];all_perms=sorted(set(permutations(a)));rank=all_perms.index(tuple(a));total=len(all_perms)
  assert run("math.multiset_permutation_rank_int",dict(sequence=a))==dict(rank=str(rank),permutation_count=str(total))
  j=rng.randrange(total);rng.shuffle(a);assert run("math.multiset_permutation_unrank_int",dict(multiset=a,rank=str(j)))==list(all_perms[j])
  m=rng.randrange(1,65);a,b=rng.choice([lo,hi,rng.randrange(-64,65)]),rng.choice([lo,hi,rng.randrange(-64,65)])
  s=[v for v in range(m) if (a*v-b)%m==0];out=run("math.linear_congruence_int",dict(a=a,b=b,modulus=m))
  expected=dict(solvable=False,first=None,step=None,count=0) if not s else dict(solvable=True,first=s[0],step=m//len(s),count=len(s))
  assert out==expected
  if s:assert s==[out["first"]+j*out["step"] for j in range(out["count"])]
  n=rng.randrange(1,11);weights=[rng.choice([0,1,2,hi]) for j in range(n)]
  # Generate a tree via parent attachment, then permute vertex identities.
  order=list(range(n));rng.shuffle(order);edges=[(order[j],rng.choice(order[:j])) for j in range(1,n)];rng.shuffle(edges)
  value,mask=min((sum(w*b for w,b in zip(weights,mask)),mask) for mask in product((0,1),repeat=n) if all(mask[a] or mask[b] for a,b in edges))
  assert run("optimization.minimum_weight_vertex_cover_tree_int",dict(weights=weights,edges=[dict(a=a,b=b) for a,b in edges]))==dict(weight=str(value),ordinals=[i for i,b in enumerate(mask) if b])
  groups=[[dict(cost=rng.randrange(0,6),value=rng.choice([lo,hi,-1,0,2])) for j in range(rng.randrange(1,5))] for i in range(rng.randrange(1,6))];budget=rng.randrange(0,10)
  def cost(idx):return sum(g[j]["cost"] for g,j in zip(groups,idx))
  candidates=[(-sum(g[j]["value"] for g,j in zip(groups,idx)),idx) for idx in product(*(range(len(g)) for g in groups)) if cost(idx)<=budget]
  expected=dict(feasible=False,value=None,cost=None,choices=[])
  if candidates:
   neg,idx=min(candidates);expected=dict(feasible=True,value=str(-neg),cost=cost(idx),choices=list(idx))
  assert run("optimization.multiple_choice_budget_int",dict(groups=[dict(options=g) for g in groups],budget=budget))==expected
 assert run("math.integer_partition_count_int",dict(n=512,max_part=512,distinct=False))==str(pentagonal_count(512))
 a=list(reversed(range(32)));rank=factorial(32)-1
 assert run("math.multiset_permutation_rank_int",dict(sequence=a))==dict(rank=str(rank),permutation_count=str(rank+1))
 assert run("math.multiset_permutation_unrank_int",dict(multiset=list(range(32)),rank=str(rank)))==a
 assert run("math.linear_congruence_int",dict(a=0,b=0,modulus=hi))==dict(solvable=True,first=0,step=1,count=hi)
 # Star: choose center rather than all equal-weight leaves.
 n=256;edges=[dict(a=0,b=j) for j in range(1,n)]
 assert run("optimization.minimum_weight_vertex_cover_tree_int",dict(weights=[hi]*n,edges=edges))==dict(weight=str(hi),ordinals=[0])
 groups=[dict(options=[dict(cost=8,value=hi),dict(cost=9,value=hi)])]*64
 assert run("optimization.multiple_choice_budget_int",dict(groups=groups,budget=512))==dict(feasible=True,value=str(64*hi),cost=512,choices=[0]*64)
 for name,inp in [
  ("math.integer_partition_count_int",dict(n=513,max_part=1,distinct=False)),
  ("math.integer_partition_count_int",dict(n=1,max_part=0,distinct=False)),
  ("math.multiset_permutation_rank_int",dict(sequence=[1]*33)),
  ("math.multiset_permutation_unrank_int",dict(multiset=[1,1],rank="1")),
  ("math.multiset_permutation_unrank_int",dict(multiset=[1,2],rank="01")),
  ("math.linear_congruence_int",dict(a=1,b=1,modulus=0)),
  ("optimization.minimum_weight_vertex_cover_tree_int",dict(weights=[1,2,3],edges=[dict(a=0,b=1),dict(a=1,b=0)])),
  ("optimization.minimum_weight_vertex_cover_tree_int",dict(weights=[1,2,3,4],edges=[dict(a=0,b=1),dict(a=1,b=2),dict(a=2,b=0)])),
  ("optimization.multiple_choice_budget_int",dict(groups=[dict(options=[dict(cost=-1,value=1)])],budget=1)),
  ("optimization.multiple_choice_budget_int",dict(groups=groups,budget=513)),
 ]:run(name,inp,reject=True)
 print(f"PASS {count} independent exact combinatorics and planning cases/{refusals} refusals both DSL")
