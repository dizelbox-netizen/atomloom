"""Independent exact synthetic sequence, recurrence, algebra and partition checks."""
from fractions import Fraction as F
from itertools import combinations
from functools import lru_cache
from pathlib import Path
import tempfile,subprocess,json,random,sys
cli=Path(sys.argv[1]).resolve();rng=random.Random(728);lo,hi=-(1<<63),(1<<63)-1
def conv(a,b):return [sum(a[i]*b[k-i] for i in range(len(a)) if 0<=k-i<len(b)) for k in range(len(a)+len(b)-1)]
def frac(q):return F(int(q["numerator"]),int(q["denominator"]))
with tempfile.TemporaryDirectory(prefix="exact-computation-v3-") as tmp:
 p=Path(tmp);count=0
 def run(name,ports,inputs):
  global count
  op=name+"@1.0.0";j=p/"flow.json";t=p/"flow.loom";q=p/"input.json"
  j.write_text(json.dumps({"schema":1,"name":"probe","inputs":ports,"steps":[{"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in ports}}],"outputs":{"report":{"ref":"steps.r"}}}))
  t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ports)+");\noutput report=$steps.r;\n");q.write_text(json.dumps(inputs))
  rs=[subprocess.run([cli,cmd,path,"--input",q],capture_output=True,timeout=20) for cmd,path in [("run",j),("run-text",t)]]
  assert all(r.returncode==0 for r in rs),[r.stderr for r in rs]
  assert rs[0].stdout==rs[1].stdout;count+=1;return json.loads(rs[0].stdout)["report"]
 for case in range(16):
  vals=[lo,hi,-2,-1,0,1,2];k=rng.randrange(1,6);initial=[rng.choice(vals) for _ in range(k)];co=[rng.choice(vals) for _ in range(k)];m=rng.choice([1,7,hi]);n=rng.randrange(80)
  expected=[v%m for v in initial]
  while len(expected)<=n:expected.append(sum(c*expected[-j-1] for j,c in enumerate(co))%m)
  assert run("math.linear_recurrence_mod_int",{"initial":"array","coefficients":"array","index":"int64","modulus":"int64"},{"initial":initial,"coefficients":co,"index":n,"modulus":m})==expected[n]
  common=[rng.randrange(-4,5) for _ in range(k-1)]+[1];a,b=rng.sample(range(-4,5),2)
  assert [frac(v) for v in run("math.polynomial_gcd_int",{"left":"array","right":"array"},{"left":conv(common,[-a,1]),"right":conv(common,[-b,1])})]==common
  x=[rng.choice(vals) for _ in range(rng.randrange(0,9))]
  longest=max(k for k in range(len(x)+1) if any(all(x[a]<x[b] for a,b in zip(ids,ids[1:])) for ids in combinations(range(len(x)),k)))
  r=run("sequence.longest_increasing_subsequence_int",{"samples":"array"},{"samples":x});ids=r["ordinals"]
  assert len(ids)==r["length"]==longest and all(a<b and x[a]<x[b] for a,b in zip(ids,ids[1:]))
  y=[rng.choice(vals) for _ in range(rng.randrange(0,9))];ic,dc,sc=[rng.choice([0,1,2,hi]) for _ in range(3)]
  @lru_cache(None)
  def best(i,j):
   if i==len(x):return (len(y)-j)*ic
   if j==len(y):return (len(x)-i)*dc
   return min((0 if x[i]==y[j] else sc)+best(i+1,j+1),dc+best(i+1,j),ic+best(i,j+1))
  r=run("sequence.global_alignment_int",{"left":"array","right":"array","insert_cost":"int64","delete_cost":"int64","substitute_cost":"int64"},{"left":x,"right":y,"insert_cost":ic,"delete_cost":dc,"substitute_cost":sc})
  a=b=cost=0
  for z in r["alignment"]:
   kind=z["kind"]
   if kind in ("match","substitute"):
    assert z["left_ordinal"]==a and z["right_ordinal"]==b and (kind=="match")==(x[a]==y[b])
    cost+=0 if kind=="match" else sc;a+=1;b+=1
   elif kind=="delete":assert z["left_ordinal"]==a and z["right_ordinal"] is None;cost+=dc;a+=1
   else:assert kind=="insert" and z["left_ordinal"] is None and z["right_ordinal"]==b;cost+=ic;b+=1
  assert a==len(x) and b==len(y) and cost==int(r["total_cost"])==best(0,0)
  x=[rng.choice([0,1,2,hi]) for _ in range(rng.randrange(1,10))];n=len(x)
  diff,mask=min((abs(2*sum(v for i,v in enumerate(x) if mask>>i&1)-sum(x)),mask) for mask in range(1<<n))
  aa=[i for i in range(n) if mask>>i&1];bb=[i for i in range(n) if not mask>>i&1]
  assert run("optimization.balanced_partition_int",{"samples":"array"},{"samples":x})=={"difference":str(diff),"left_sum":str(sum(x[i] for i in aa)),"right_sum":str(sum(x[i] for i in bb)),"left_ordinals":aa,"right_ordinals":bb}
  rotation,index=min((x[j:]+x[:j],j) for j in range(n))
  assert run("sequence.minimum_cyclic_rotation_int",{"samples":"array"},{"samples":x})=={"start_ordinal":index,"rotation":rotation}
 print(f"{count} exact independent synthetic object and witness checks both DSL")
