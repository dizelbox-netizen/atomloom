"""Synthetic independent exact algebra oracle against supplied stock CLI."""
from fractions import Fraction as F
from itertools import permutations,combinations
from math import prod,lcm
from pathlib import Path
import tempfile,json,random,subprocess,sys
cli=Path(sys.argv[1]).resolve();rng=random.Random(667);lo,hi=-(1<<63),(1<<63)-1
def det(m):
 n=len(m)
 return sum((-1)**sum(p[i]>p[j] for i in range(n) for j in range(i+1,n))*prod(m[i][p[i]] for i in range(n)) for p in permutations(range(n)))
def rank(m):
 for k in range(min(len(m),len(m[0])),0,-1):
  if any(det([[m[i][j] for j in cs] for i in rs]) for rs in combinations(range(len(m)),k) for cs in combinations(range(len(m[0])),k)):return k
 return 0
def fraction(q):return F(int(q["numerator"]),int(q["denominator"]))
with tempfile.TemporaryDirectory(prefix="exact-algebra-") as tmp:
 p=Path(tmp);count=0
 def run(name,ports,inputs):
  global count
  op="math."+name+"@1.0.0";j=p/"flow.json";t=p/"flow.loom";f=p/"input.json"
  j.write_text(json.dumps({"schema":1,"name":"probe","inputs":ports,"steps":[{"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in ports}}],"outputs":{"report":{"ref":"steps.r"}}}))
  t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ports)+");\noutput report=$steps.r;\n");f.write_text(json.dumps(inputs))
  rs=[subprocess.run([cli,cmd,path,"--input",f],capture_output=True,timeout=20) for cmd,path in [("run",j),("run-text",t)]]
  assert all(r.returncode==0 for r in rs),[r.stderr for r in rs]
  assert rs[0].stdout==rs[1].stdout;count+=1;return json.loads(rs[0].stdout)["report"]
 for case in range(16):
  n=rng.randrange(1,5);values=[lo,hi,-1,0,1,2]
  a=[[rng.choice(values) for _ in range(n)] for _ in range(n)]
  assert int(run("matrix_determinant_int",{"matrix":"array"},{"matrix":a}))==det(a)
  m=rng.randrange(1,5);a=[[rng.choice(values) for _ in range(m)] for _ in range(n)];r=rank(a)
  assert run("matrix_rank_int",{"matrix":"array"},{"matrix":a})==r
  rhs=[rng.choice(values) for _ in range(n)];aug=rank([row+[v] for row,v in zip(a,rhs)])
  status="inconsistent" if aug>r else "unique" if r==m else "underdetermined"
  answer=run("solve_linear_system_int",{"matrix":"array","rhs":"array"},{"matrix":a,"rhs":rhs})
  assert answer["status"]==status and answer["rank"]==r and len(answer["free_columns"])==m-r
  if status=="inconsistent":assert answer["particular"] is None
  else:
   x=[fraction(v) for v in answer["particular"]];assert len(x)==m and all(x[j]==0 for j in answer["free_columns"])
   assert [sum(v*w for v,w in zip(row,x)) for row in a]==rhs
  k=rng.randrange(1,5);b=[[rng.choice(values) for _ in range(k)] for _ in range(m)]
  assert run("matrix_multiply_int",{"left":"array","right":"array"},{"left":a,"right":b})==[[str(sum(a[i][h]*b[h][j] for h in range(m))) for j in range(k)] for i in range(n)]
  rows=[{"remainder":rng.randrange(-10,11),"modulus":rng.randrange(1,9)} for _ in range(rng.randrange(1,5))]
  modulus=lcm(*(q["modulus"] for q in rows));solution=next((x for x in range(modulus) if all((x-q["remainder"])%q["modulus"]==0 for q in rows)),None)
  assert run("chinese_remainder_int",{"rows":"records"},{"rows":rows})=={"consistent":solution is not None,"remainder":str(solution) if solution is not None else None,"modulus":str(modulus) if solution is not None else None}
  coeff=[rng.randrange(-4,5) for _ in range(n)];poly=lambda x:sum(c*x**i for i,c in enumerate(coeff))
  xs=rng.sample(range(-8,9),n);queries=[lo,hi,*xs,0]
  out=run("interpolate_polynomial_int",{"points":"records","queries":"array"},{"points":[{"x":x,"y":poly(x)} for x in xs],"queries":queries})
  assert [(q["ordinal"],fraction(q["value"])) for q in out]==list(enumerate(map(poly,queries)))
 print(f"{count} exact synthetic algebra checks in both DSL forms")
