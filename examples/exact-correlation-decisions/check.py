"""Explicit exact oracles; synthetic data; no model-validity or significance claim."""
from fractions import Fraction as F
from itertools import permutations,product
from collections import Counter
from pathlib import Path
from math import factorial
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1028+19);lo,hi=-(1<<63),(1<<63)-1
def rat(x):return {"numerator":str(x.numerator),"denominator":str(x.denominator)}
def mean(x):return F(sum(x),len(x))
def center(x):m=mean(x);return [v-m for v in x]
def dot(x,y):return sum(a*b for a,b in zip(x,y))
def direction(x):return (x>0)-(x<0)
def residualize(x,z):
 x,z=center(x),center(z);beta=dot(x,z)/dot(z,z);return [a-beta*b for a,b in zip(x,z)]
ports={
 "metrics.pearson_permutation_exact_int":{"rows":"records"},
 "metrics.partial_pearson_squared_int":{"rows":"records"},
 "metrics.leave_one_out_linear_prediction_int":{"rows":"records"},
 "metrics.kendall_concordance_int":{"ratings":"array"},
 "optimization.minimum_cost_sequence_labeling_int":{"emission_costs":"array","transition_costs":"array","initial_costs":"array","terminal_costs":"array"},
 "optimization.minimax_regret_choice_int":{"costs":"array"},
}
with tempfile.TemporaryDirectory(prefix="exact-correlation-") as tmp:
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
  n=rng.randrange(2,7);x=[lo,hi]+[rng.choice([lo,hi,0,1,2]) for i in range(n-2)];y=[hi,lo]+[rng.choice([lo,hi,0,1,2]) for i in range(n-2)];rng.shuffle(x);rng.shuffle(y)
  xc,yc=center(x),center(y);obs=dot(xc,yc);tail=sum(abs(dot(xc,p))>=abs(obs) for p in permutations(yc));total=factorial(n)
  assert run("metrics.pearson_permutation_exact_int",dict(rows=[dict(x=a,y=b) for a,b in zip(x,y)]))==dict(direction=direction(obs),r_squared=rat(obs**2/(dot(xc,xc)*dot(yc,yc))),extreme_permutations=tail,permutations=total,p_value=rat(F(tail,total)))
  # Four baseline observations guarantee x/y vary after linear residualization.
  x=[1,-1,0,0];y=[0,0,1,-1];z=[0,0,1,1]
  for j in range(rng.randrange(0,5)):
   x.append(rng.choice([lo,hi,-1,0,2]));y.append(rng.choice([lo,hi,-1,0,2]));z.append(rng.choice([lo,hi,-1,0,2]))
  a,b=residualize(x,z),residualize(y,z);cov=dot(a,b)
  assert run("metrics.partial_pearson_squared_int",dict(rows=[dict(x=a,y=b,control=c) for a,b,c in zip(x,y,z)]))==dict(direction=direction(cov),partial_r_squared=rat(cov**2/(dot(a,a)*dot(b,b))))
  n=rng.randrange(3,9);rows=[(rng.choice([lo,hi,-1,0,2]),rng.choice([lo,hi,-1,0,2])) for j in range(n)]
  out=[];squares=[]
  for i,(x,y) in enumerate(rows):
   training=rows[:i]+rows[i+1:];a,b=zip(*training);ac,bc=center(a),center(b);xx=dot(ac,ac)
   if xx:
    pred=mean(b)+(x-mean(a))*dot(ac,bc)/xx;res=y-pred;sq=res**2;squares.append(sq)
    rec=dict(omitted_ordinal=i,prediction=rat(pred),residual=rat(res),squared_error=rat(sq))
   else:rec=dict(omitted_ordinal=i,prediction=None,residual=None,squared_error=None)
   out.append(rec)
  assert run("metrics.leave_one_out_linear_prediction_int",dict(rows=[dict(x=a,y=b) for a,b in rows]))==dict(valid_predictions=len(squares),mean_squared_error=rat(mean(squares)) if squares else None,rows=out)
  m,n=rng.randrange(2,6),rng.randrange(2,7);ratings=[[rng.choice([lo,hi,1,1,2]) for j in range(n)] for i in range(m)]
  ranks=[[F(1+sum(x<v for x in row))+F(sum(x==v for x in row)-1,2) for v in row] for row in ratings]
  R=list(map(sum,zip(*ranks)));S=sum((r-F(m*(n+1),2))**2 for r in R)
  denom=m*m*(n**3-n)-m*sum(t**3-t for row in ratings for t in Counter(row).values())
  expected=rat(12*S/denom) if denom else None
  assert run("metrics.kendall_concordance_int",dict(ratings=ratings))==dict(rater_count=m,item_count=n,concordance=expected)
  n,k=rng.randrange(1,6),rng.randrange(1,4)
  def v():return rng.choice([lo,hi,-1,0,1])
  em=[[v() for j in range(k)] for i in range(n)];tr=[[v() for j in range(k)] for i in range(k)];ini=[v() for j in range(k)];term=[v() for j in range(k)]
  def cost(s):return ini[s[0]]+term[s[-1]]+sum(em[i][u] for i,u in enumerate(s))+sum(tr[a][b] for a,b in zip(s,s[1:]))
  c,seq=min((cost(s),s) for s in product(range(k),repeat=n))
  assert run("optimization.minimum_cost_sequence_labeling_int",dict(emission_costs=em,transition_costs=tr,initial_costs=ini,terminal_costs=term))==dict(cost=str(c),states=list(seq))
  n,k=rng.randrange(1,7),rng.randrange(1,7);costs=[[v() for j in range(k)] for i in range(n)];out=[]
  for j in range(k):
   r=[row[j]-min(row) for row in costs];worst=max(r);out.append(dict(action=j,max_regret=str(worst),worst_scenario=r.index(worst)))
  action=min(out,key=lambda x:(int(x["max_regret"]),x["action"]))
  assert run("optimization.minimax_regret_choice_int",dict(costs=costs))==dict(action=action["action"],max_regret=action["max_regret"],actions=out)
 # Deterministic cap cases.
 assert run("metrics.pearson_permutation_exact_int",dict(rows=[dict(x=i,y=i) for i in range(8)]))==dict(direction=1,r_squared=rat(F(1)),extreme_permutations=2,permutations=40320,p_value=rat(F(2,40320)))
 assert run("metrics.kendall_concordance_int",dict(ratings=[list(range(64))]*64))==dict(rater_count=64,item_count=64,concordance=rat(F(1)))
 assert run("optimization.minimum_cost_sequence_labeling_int",dict(emission_costs=[[hi]]*64,transition_costs=[[hi]],initial_costs=[hi],terminal_costs=[hi]))==dict(cost=str(129*hi),states=[0]*64)
 for name,inp in [
  ("metrics.pearson_permutation_exact_int",dict(rows=[dict(x=0,y=1),dict(x=0,y=2)])),
  ("metrics.pearson_permutation_exact_int",dict(rows=[dict(x=0,y=1)]*9)),
  ("metrics.partial_pearson_squared_int",dict(rows=[dict(x=i,y=i,control=i) for i in range(3)])),
  ("metrics.partial_pearson_squared_int",dict(rows=[dict(x=1,y=2,control=3)]*1025)),
  ("metrics.leave_one_out_linear_prediction_int",dict(rows=[dict(x=1,y=2)]*2)),
  ("metrics.kendall_concordance_int",dict(ratings=[[1,2]])),
  ("metrics.kendall_concordance_int",dict(ratings=[[1,2]]*65)),
  ("optimization.minimum_cost_sequence_labeling_int",dict(emission_costs=[[1,2]],transition_costs=[[0]],initial_costs=[0,0],terminal_costs=[0,0])),
  ("optimization.minimax_regret_choice_int",dict(costs=[[1],[1,2]])),
 ]:run(name,inp,reject=True)
 print(f"PASS {count} independent exact correlation and decisions cases/{refusals} refusals both DSL")
