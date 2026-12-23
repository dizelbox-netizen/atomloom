"""Small independent exhaustive optimization/witness oracle; existing CLI only."""
from itertools import combinations
from fractions import Fraction as F
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(636);lo,hi=-(1<<63),(1<<63)-1
def subsets(n):
 for k in range(n+1):yield from combinations(range(n),k)
def frac(q):return F(int(q["numerator"]),int(q["denominator"]))
def forest(n,edges,indices):
 groups=[{v} for v in range(n)]
 for i in indices:
  a,b=edges[i]["from"],edges[i]["to"]
  x=next(s for s in groups if a in s);y=next(s for s in groups if b in s)
  if x is y:return None
  groups.remove(x);groups.remove(y);groups.append(x|y)
 return len(groups)
with tempfile.TemporaryDirectory(prefix="exact-computation-oracle-") as tmp:
 p=Path(tmp);count=0
 def run(op,ports,inputs):
  global count
  op+="@1.0.0";j=p/"flow.json";t=p/"flow.loom";f=p/"input.json"
  j.write_text(json.dumps({"schema":1,"name":"probe","inputs":ports,"steps":[{"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in ports}}],"outputs":{"report":{"ref":"steps.r"}}}))
  t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ports)+");\noutput report=$steps.r;\n");f.write_text(json.dumps(inputs))
  rs=[subprocess.run([cli,cmd,path,"--input",f],capture_output=True,timeout=20) for cmd,path in [("run",j),("run-text",t)]]
  assert all(r.returncode==0 for r in rs),[r.stderr for r in rs]
  assert rs[0].stdout==rs[1].stdout;count+=1;return json.loads(rs[0].stdout)["report"]
 for _ in range(12):
  n=rng.randrange(1,8);rows=[]
  for _ in range(n):
   a=rng.randrange(-4,5);rows.append(dict(start=a,end=a+rng.randrange(1,5),value=rng.choice([lo,hi,-1,0,1,2,5])))
  def compatible(ids):
   return all(rows[i]["end"]<=rows[j]["start"] or rows[j]["end"]<=rows[i]["start"] for i,j in combinations(ids,2))
  best=max(sum(rows[i]["value"] for i in ids) for ids in subsets(n) if compatible(ids))
  r=run("optimization.weighted_interval_schedule_int",{"rows":"records"},{"rows":rows});ids=r["selected_ordinals"]
  assert len(ids)==len(set(ids)) and compatible(ids) and int(r["total_value"])==best==sum(rows[i]["value"] for i in ids)
  u=rng.randrange(1,6);rows=[dict(cost=rng.choice([0,1,hi]),members=rng.sample(range(u),rng.randrange(1,u+1))) for _ in range(n)]
  candidates=[(sum(rows[i]["cost"] for i in ids),len(ids),ids) for ids in subsets(n) if set().union(*(set(rows[i]["members"]) for i in ids))==set(range(u))]
  r=run("optimization.minimum_set_cover_int",{"rows":"records","universe_count":"int64"},{"rows":rows,"universe_count":u})
  if candidates:
   best=min(candidates);assert r=={"feasible":True,"total_cost":str(best[0]),"selected_ordinals":list(best[2])}
  else:assert r=={"feasible":False,"total_cost":None,"selected_ordinals":[]}
  n=rng.randrange(2,6);raw=[]
  for _ in range(rng.randrange(0,9)):
   a,b=rng.sample(range(n),2);raw.append(dict(from_=a,to=b))
  def edges(field,weights):return [{"from":e["from_"],"to":e["to"],field:w} for e,w in zip(raw,weights)]
  es=edges("cost",[rng.choice([0,1,hi]) for _ in raw]);source,target=0,n-1
  def paths(v,seen):
   if v==target:yield 0;return
   for e in es:
    if e["from"]==v and e["to"] not in seen:
     for cost in paths(e["to"],seen|{e["to"]}):yield cost+e["cost"]
  best=min(paths(source,{source}),default=None)
  ports={"node_count":"int64","source":"int64","target":"int64","edges":"records"}
  r=run("graph.shortest_weighted_path_int",ports,{"node_count":n,"source":source,"target":target,"edges":es})
  if best is None:assert r=={"reachable":False,"distance":None,"nodes":[],"edge_ordinals":[]}
  else:
   assert r["reachable"] and int(r["distance"])==best
   nodes=r["nodes"];assert nodes[0]==source and nodes[-1]==target and len(nodes)==len(set(nodes))
   chosen=[es[i] for i in r["edge_ordinals"]];assert [(e["from"],e["to"]) for e in chosen]==list(zip(nodes,nodes[1:])) and sum(e["cost"] for e in chosen)==best
  es=edges("capacity",[rng.choice([0,1,2,hi]) for _ in raw])
  def cut(side):return sum(e["capacity"] for e in es if e["from"] in side and e["to"] not in side)
  best=min(cut({source,*side}) for side in subsets(0)) if n==2 else min(cut({source,*[i+1 for i in side]}) for side in subsets(n-2))
  r=run("graph.maximum_flow_int",ports,{"node_count":n,"source":source,"target":target,"edges":es})
  side=set(r["source_side"]);assert source in side and target not in side and int(r["maximum_flow"])==int(r["cut_capacity"])==cut(side)==best
  balances=[0]*n
  assert [x["edge_ordinal"] for x in r["edge_flows"]]==list(range(len(es)))
  for f,e in zip(r["edge_flows"],es):
   v=f["flow"];assert 0<=v<=e["capacity"];balances[e["from"]]-=v;balances[e["to"]]+=v
  assert balances==[-best]+[0]*(n-2)+[best]
  es=edges("weight",[rng.choice([lo,-1,0,1,hi]) for _ in raw])
  candidates=[(c,sum(es[i]["weight"] for i in ids)) for ids in subsets(len(es)) if (c:=forest(n,es,ids)) is not None];best=min(candidates)
  r=run("graph.minimum_spanning_forest_int",{"node_count":"int64","edges":"records"},{"node_count":n,"edges":es});ids=r["edge_ordinals"]
  assert (r["components"],int(r["total_weight"]))==best==(forest(n,es,ids),sum(es[i]["weight"] for i in ids))
  x=[rng.randrange(3) for _ in range(rng.randrange(0,9))];y=[rng.randrange(3) for _ in range(rng.randrange(0,9))]
  ys={tuple(y[i] for i in ids) for ids in subsets(len(y))}
  best=max(len(ids) for ids in subsets(len(x)) if tuple(x[i] for i in ids) in ys)
  r=run("sequence.longest_common_subsequence_int",{"left":"array","right":"array"},{"left":x,"right":y})
  pairs=[(z["left_ordinal"],z["right_ordinal"]) for z in r["matches"]]
  assert r["length"]==len(pairs)==best and all(x[i]==y[j] for i,j in pairs) and all(a<c and b<d for (a,b),(c,d) in zip(pairs,pairs[1:]))
  x=[rng.choice([lo,hi,0,1,2]) for _ in range(rng.randrange(1,9))];k=rng.randrange(1,len(x)+1)
  def seg(a,b):
   mean=F(sum(x[a:b]),b-a);return mean,sum((v-mean)**2 for v in x[a:b])
  def score(cuts):return sum(seg(a,b)[1] for a,b in zip(cuts,cuts[1:]))
  best=min(score((0,*cuts,len(x))) for cuts in combinations(range(1,len(x)),k-1))
  r=run("optimization.segment_least_squares_int",{"samples":"array","segment_count":"int64"},{"samples":x,"segment_count":k})
  assert len(r["segments"])==k
  end=0;total=F(0)
  for q in r["segments"]:
   assert q["start"]==end<q["end"];a,b=q["start"],q["end"];mv,ss=seg(a,b);assert frac(q["mean"])==mv and frac(q["sse"])==ss;total+=ss;end=b
  assert end==len(x) and total==frac(r["total_sse"])==best
 print(f"{count} exact exhaustive objectives and witness validations, both DSL forms")
