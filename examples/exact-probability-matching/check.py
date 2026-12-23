"""Independent exact combinatorial/probability and matching oracles, both DSL."""
from fractions import Fraction as F
from itertools import product
from collections import Counter
from math import comb,factorial,prod
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1058);hi=(1<<63)-1
def rat(x):return {"numerator":str(x.numerator),"denominator":str(x.denominator)}
def norm(row):return [F(x,sum(row)) for x in row]
ports={
 "probability.multinomial_count_probability_int":{"rows":"records"},
 "probability.beta_binomial_pmf_int":{"alpha":"int64","beta":"int64","trials":"int64"},
 "probability.markov_expected_first_hit_int":{"transition_weights":"array","targets":"array"},
 "probability.markov_stationary_irreducible_int":{"transition_weights":"array"},
 "optimization.maximum_bipartite_matching_int":{"left_count":"int64","right_count":"int64","edges":"records"},
 "optimization.minimum_weight_dominating_path_int":{"weights":"array"},
}
def stationary_tree(weights):
 # Markov-chain tree theorem: enumerate all directed spanning arborescences
 # pointing toward each root (small strictly positive matrices).
 m=list(map(norm,weights));n=len(m);mass=[]
 for root in range(n):
  others=[i for i in range(n) if i!=root];total=F(0)
  for dest in product(*(tuple(j for j in range(n) if j!=i) for i in others)):
   successor=dict(zip(others,dest))
   def reaches(i):
    seen=set()
    while i!=root and i not in seen:seen.add(i);i=successor[i]
    return i==root
   if all(reaches(i) for i in others):total+=prod(m[i][j] for i,j in successor.items())
  mass.append(total)
 return [p/sum(mass) for p in mass]
with tempfile.TemporaryDirectory(prefix="exact-prob-match-") as tmp:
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
  k=rng.randrange(1,5);n=rng.randrange(0,7);w=[rng.choice([0,1,3,hi]) for i in range(k)]
  if not sum(w):w[0]=1
  obs=Counter(rng.randrange(k) for i in range(n));pvec=norm(w);mass=F(0)
  for path in product(range(k),repeat=n):
   if Counter(path)==obs:mass+=prod(pvec[i] for i in path)
  assert run("probability.multinomial_count_probability_int",dict(rows=[dict(weight=v,count=obs[i]) for i,v in enumerate(w)]))==dict(count=n,probability=rat(mass))
  a,b=rng.choice([1,2,3,hi]),rng.choice([1,2,3,hi]);n=rng.randrange(0,12)
  expected=[dict(successes=k,probability=rat(F(comb(k+a-1,k)*comb(n-k+b-1,n-k),comb(n+a+b-1,n)))) for k in range(n+1)]
  assert run("probability.beta_binomial_pmf_int",dict(alpha=a,beta=b,trials=n))==expected
  n=rng.randrange(1,6);weights=[]
  # Acyclic forward jumps except self-loops; all nonterminal states have
  # positive probability of a higher-index successor, so reverse direct
  # expectation recurrence is independent of matrix-elimination algorithm.
  for i in range(n):
   row=[0]*i+[rng.choice([0,1,2,hi]) for j in range(i,n)]
   if i<n-1:row[-1]=rng.choice([1,2,hi])
   else:row[i]=1
   weights.append(row)
  pmat=list(map(norm,weights));values=[F(0)]*n
  for i in range(n-2,-1,-1):values[i]=(1+sum(pmat[i][j]*values[j] for j in range(i+1,n)))/(1-pmat[i][i])
  assert run("probability.markov_expected_first_hit_int",dict(transition_weights=weights,targets=[n-1]))==[dict(state=i,expected_steps=rat(v)) for i,v in enumerate(values)]
  n=rng.randrange(1,5);weights=[[rng.choice([1,2,hi]) for j in range(n)] for i in range(n)]
  expected=stationary_tree(weights)
  assert run("probability.markov_stationary_irreducible_int",dict(transition_weights=weights))==[dict(state=i,probability=rat(v)) for i,v in enumerate(expected)]
  l,r=rng.randrange(1,6),rng.randrange(1,6);es={(i,j) for i,j in product(range(l),range(r)) if rng.randrange(2)}
  feasible=[a for a in product(range(-1,r),repeat=l) if all(v<0 or (i,v) in es for i,v in enumerate(a)) and len({v for v in a if v>=0})==sum(v>=0 for v in a)]
  optimum=max(sum(v>=0 for v in a) for a in feasible)
  edges=[dict(left=i,right=j) for i,j in sorted(es)];rng.shuffle(edges)
  result=run("optimization.maximum_bipartite_matching_int",dict(left_count=l,right_count=r,edges=edges))
  assert result["cardinality"]==optimum==len(result["pairs"]);ls=[v["left"] for v in result["pairs"]];rs=[v["right"] for v in result["pairs"]]
  assert ls==sorted(set(ls)) and len(set(rs))==len(rs) and all((a,b) in es for a,b in zip(ls,rs))
  weights=[rng.choice([0,1,2,hi]) for j in range(rng.randrange(1,13))]
  feasible=[bits for bits in product((0,1),repeat=len(weights)) if all(any(bits[max(0,i-1):i+2]) for i in range(len(bits)))]
  cost,bits=min((sum(w*b for w,b in zip(weights,bits)),bits) for bits in feasible)
  assert run("optimization.minimum_weight_dominating_path_int",dict(weights=weights))==dict(weight=str(cost),ordinals=[i for i,b in enumerate(bits) if b])
 # Absence of almost-sure hit, target may exit afterward but is already hit.
 mat=[[0,1,1],[0,1,0],[0,0,1]]
 assert run("probability.markov_expected_first_hit_int",dict(transition_weights=mat,targets=[1]))==[dict(state=0,expected_steps=None),dict(state=1,expected_steps=rat(F(0))),dict(state=2,expected_steps=None)]
 mat=[[0,1],[1,0]]
 assert run("probability.markov_stationary_irreducible_int",dict(transition_weights=mat))==[dict(state=i,probability=rat(F(1,2))) for i in range(2)]
 assert run("probability.multinomial_count_probability_int",dict(rows=[dict(weight=hi,count=128)]))==dict(count=128,probability=rat(F(1)))
 assert run("probability.beta_binomial_pmf_int",dict(alpha=1,beta=1,trials=128))==[dict(successes=i,probability=rat(F(1,129))) for i in range(129)]
 es=[dict(left=i,right=i) for i in range(128)]
 assert run("optimization.maximum_bipartite_matching_int",dict(left_count=128,right_count=128,edges=es))==dict(cardinality=128,pairs=es)
 result=run("optimization.minimum_weight_dominating_path_int",dict(weights=[1]*4096));selected=set(result["ordinals"]);assert result["weight"]==str((4096+2)//3) and len(selected)==int(result["weight"]) and all(any(x in selected for x in range(max(0,i-1),min(4096,i+2))) for i in range(4096))
 for name,inp in [
  ("probability.multinomial_count_probability_int",dict(rows=[dict(weight=0,count=0)])),
  ("probability.multinomial_count_probability_int",dict(rows=[dict(weight=1,count=129)])),
  ("probability.beta_binomial_pmf_int",dict(alpha=0,beta=1,trials=1)),
  ("probability.beta_binomial_pmf_int",dict(alpha=1,beta=1,trials=129)),
  ("probability.markov_expected_first_hit_int",dict(transition_weights=mat,targets=[1,1])),
  ("probability.markov_expected_first_hit_int",dict(transition_weights=mat,targets=[2])),
  ("probability.markov_stationary_irreducible_int",dict(transition_weights=[[1,0],[0,1]])),
  ("optimization.maximum_bipartite_matching_int",dict(left_count=1,right_count=1,edges=[dict(left=0,right=0)]*2)),
  ("optimization.maximum_bipartite_matching_int",dict(left_count=129,right_count=1,edges=[])),
  ("optimization.minimum_weight_dominating_path_int",dict(weights=[-1])),
  ("optimization.minimum_weight_dominating_path_int",dict(weights=[1]*4097)),
 ]:run(name,inp,reject=True)
 print(f"PASS {count} independent exact probability and matching cases/{refusals} refusals both DSL")
