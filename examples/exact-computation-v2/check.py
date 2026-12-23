"""Synthetic exact witness checks, existing native CLI only."""
from fractions import Fraction as F
from pathlib import Path
from itertools import combinations,permutations
from math import gcd,prod
import tempfile,subprocess,json,random,sys
cli=Path(sys.argv[1]).resolve();rng=random.Random(698);lo,hi=-(1<<63),(1<<63)-1
def f(q):return F(int(q["numerator"]),int(q["denominator"]))
def conv(a,b):return [sum(a[i]*b[k-i] for i in range(len(a)) if 0<=k-i<len(b)) for k in range(len(a)+len(b)-1)]
def trim(a):
 while len(a)>1 and not a[-1]:a.pop()
 return a
def determinant(a):
 n=len(a);return sum((-1)**sum(p[i]>p[j] for i in range(n) for j in range(i+1,n))*prod(a[i][p[i]] for i in range(n)) for p in permutations(range(n)))
with tempfile.TemporaryDirectory(prefix="exact-computation-v2-") as tmp:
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
  v=[lo,hi,-1,0,1,2];a=[rng.choice(v) for _ in range(rng.randrange(1,7))];b=[rng.choice(v) for _ in range(rng.randrange(1,7))]
  assert [int(x) for x in run("math.convolve_int",{"left":"array","right":"array"},{"left":a,"right":b})]==conv(a,b)
  if not any(b):b[0]=1
  answer=run("math.polynomial_divmod_int",{"dividend":"array","divisor":"array"},{"dividend":a,"divisor":b})
  q,r=[f(x) for x in answer["quotient"]],[f(x) for x in answer["remainder"]];c=conv(q,b)
  reconstructed=trim([(c[i] if i<len(c) else 0)+(r[i] if i<len(r) else 0) for i in range(max(len(c),len(r)))])
  assert reconstructed==trim(a[:]) and (r==[0] or len(r)<len(trim(b[:])))
  n=rng.randrange(1,5);a=[[rng.choice(v) for _ in range(n)] for _ in range(n)];inverse=run("math.matrix_inverse_int",{"matrix":"array"},{"matrix":a})
  invertible=determinant(a)!=0;assert inverse["invertible"]==invertible
  if invertible:
   inv=[[f(v) for v in row] for row in inverse["inverse"]]
   assert [[sum(a[i][k]*inv[k][j] for k in range(n)) for j in range(n)] for i in range(n)]==[[int(i==j) for j in range(n)] for i in range(n)]
  else:assert inverse["inverse"] is None
  a,b=rng.choice(v),rng.choice(v);r=run("math.extended_gcd_int",{"left":"int64","right":"int64"},{"left":a,"right":b})
  assert int(r["gcd"])==gcd(a,b)==a*int(r["left_coefficient"])+b*int(r["right_coefficient"])
  denominations=rng.sample(range(1,10),rng.randrange(1,5));target=rng.randrange(0,25)
  # Independent breadth-first reachable-sums search by coin count.
  seen={0};front={0};steps=0
  while target not in seen and front:
   front={s+d for s in front for d in denominations if s+d<=target}-seen;seen|=front;steps+=1
  r=run("optimization.minimum_coin_change_int",{"denominations":"array","target":"int64"},{"denominations":denominations,"target":target})
  if target not in seen:assert r=={"feasible":False,"minimum_count":None,"selection":[]}
  else:
   assert r["feasible"] and r["minimum_count"]==steps==sum(q["count"] for q in r["selection"])
   assert sum(denominations[q["ordinal"]]*q["count"] for q in r["selection"])==target
  a=[rng.choice([0,1,2,hi]) for _ in range(rng.randrange(1,9))];k=rng.randrange(1,len(a)+1)
  def score(cuts):return max(sum(a[i:j]) for i,j in zip(cuts,cuts[1:]))
  best=min(score((0,*cuts,len(a))) for cuts in combinations(range(1,len(a)),k-1))
  r=run("optimization.minimax_contiguous_partition_int",{"samples":"array","partition_count":"int64"},{"samples":a,"partition_count":k})
  assert int(r["minimum_max_sum"])==best and len(r["partitions"])==k
  end=0;sums=[]
  for q in r["partitions"]:
   assert q["start"]==end<q["end"];end=q["end"];sums.append(sum(a[q["start"]:end]));assert int(q["sum"])==sums[-1]
  assert end==len(a) and max(sums)==best
 print(f"{count} exact synthetic objective and certificate checks both DSL")
