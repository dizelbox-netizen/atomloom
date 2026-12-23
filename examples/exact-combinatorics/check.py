"""Small exhaustive exact combinatorial and interval optimization oracle."""
from itertools import combinations,product
from pathlib import Path
import tempfile,subprocess,json,random,sys
cli=Path(sys.argv[1]).resolve();rng=random.Random(759);hi=(1<<63)-1
def subsets(n):
 for k in range(n+1):yield from combinations(range(n),k)
with tempfile.TemporaryDirectory(prefix="exact-combinatorics-") as tmp:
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
  x=[rng.choice([0,1,2,3,hi]) for _ in range(rng.randrange(0,9))];t=rng.randrange(0,12)
  assert int(run("math.subset_sum_count_int",{"samples":"array","target":"int64"},{"samples":x,"target":t}))==sum(sum(x[i] for i in ids)==t for ids in subsets(len(x)))
  x=[rng.randrange(0,4) for _ in range(rng.randrange(0,7))]
  assert int(run("math.bounded_composition_count_int",{"capacities":"array","target":"int64"},{"capacities":x,"target":t}))==sum(sum(v)==t for v in product(*(range(v+1) for v in x)))
  n=rng.randrange(0,12);k=rng.randrange(0,n+1);comb=list(combinations(range(n),k));rank=rng.randrange(len(comb));selected=list(comb[rank])
  assert run("math.combination_rank_int",{"population":"int64","selected":"array"},{"population":n,"selected":selected})=={"rank":str(rank),"total":str(len(comb)),"choose":k}
  assert run("math.combination_unrank_int",{"population":"int64","choose":"int64","rank":"string"},{"population":n,"choose":k,"rank":str(rank)})==selected
  rows=[]
  for _ in range(rng.randrange(0,8)):
   a=rng.randrange(-3,4);b=rng.randrange(a+1,6);rows.append({"start":a,"end":b})
  points=range(-3,5)
  opt=min(len(ids) for ids in subsets(len(points)) if all(any(r["start"]<=points[i]<r["end"] for i in ids) for r in rows))
  r=run("optimization.minimum_interval_stabbing_int",{"rows":"records"},{"rows":rows})
  assert r["count"]==len(r["points"])==opt and all(any(x["start"]<=p<x["end"] for p in r["points"]) for x in rows)
  target=set(range(-2,3));rows=[dict(r,cost=rng.choice([0,1,3,hi])) for r in rows]
  def covered(ids):return target<=set().union(*(set(range(rows[i]["start"],rows[i]["end"])) for i in ids))
  opt=min((sum(rows[i]["cost"] for i in ids) for ids in subsets(len(rows)) if covered(ids)),default=None)
  r=run("optimization.minimum_cost_interval_cover_int",{"rows":"records","start":"int64","end":"int64"},{"rows":rows,"start":-2,"end":3})
  if opt is None:assert r=={"feasible":False,"total_cost":None,"selected_ordinals":[]}
  else:
   ids=r["selected_ordinals"];assert r["feasible"] and len(set(ids))==len(ids) and covered(ids) and int(r["total_cost"])==sum(rows[i]["cost"] for i in ids)==opt
 print(f"{count} exact exhaustive synthetic cases in both DSL")
