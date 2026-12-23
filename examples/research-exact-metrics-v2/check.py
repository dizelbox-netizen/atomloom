"""Exact synthetic Fraction oracle, runs only the supplied stock binary."""
from fractions import Fraction as F
from itertools import combinations
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve()
rng=random.Random(543)
lo,hi=-(1<<63),(1<<63)-1
def ratio(v):v=F(v);return {"numerator":str(v.numerator),"denominator":str(v.denominator)}
def mean(a):return sum(a,F(0))/len(a)
with tempfile.TemporaryDirectory(prefix="research-wave2-") as tmp:
 p=Path(tmp);count=0
 def test(name,ports,inputs,want):
  global count
  op="metrics."+name+"@1.0.0";j=p/"flow.json";t=p/"flow.loom";f=p/"input.json"
  j.write_text(json.dumps({"schema":1,"name":"probe","inputs":ports,"steps":[{"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in ports}}],"outputs":{"report":{"ref":"steps.r"}}}))
  t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ports)+");\noutput report=$steps.r;\n")
  f.write_text(json.dumps(inputs))
  rr=[subprocess.run([cli,cmd,path,"--input",f],capture_output=True,timeout=20) for cmd,path in [("run",j),("run-text",t)]]
  assert all(r.returncode==0 for r in rr),[r.stderr for r in rr]
  assert rr[0].stdout==rr[1].stdout and json.loads(rr[0].stdout)=={"report":want},(name,rr[0].stdout,want)
  count+=1
 for _ in range(12):
  n=rng.randrange(2,15);x=[rng.choice([lo,hi,-2,-1,0,1,2]) for _ in range(n)];w=[rng.choice([1,2,hi]) for _ in range(n)]
  mu=F(sum(a*b for a,b in zip(x,w)),sum(w))
  test("weighted_moments_int",{"rows":"records"},{"rows":[{"value":a,"weight":b} for a,b in zip(x,w)]},
       {"count":n,"total_weight":str(sum(w)),"mean":ratio(mu),"population_variance":ratio(sum(b*(a-mu)**2 for a,b in zip(x,w))/sum(w))})
  t=rng.randrange((n-1)//2+1);ordered=sorted(x);middle=ordered[t:n-t];winsor=[min(max(a,middle[0]),middle[-1]) for a in x]
  test("trimmed_winsorized_mean_int",{"samples":"array","trim":"int64"},{"samples":x,"trim":t},
       {"count":n,"retained":len(middle),"trimmed_mean":ratio(mean(middle)),"winsorized_mean":ratio(mean(winsor))})
  diffs=[abs(a-b) for a,b in combinations(x,2)]
  test("gini_mean_difference_int",{"samples":"array"},{"samples":x},
       {"count":n,"pairs":len(diffs),"mean_absolute_pair_difference":ratio(mean(diffs))})
  nr,nc=rng.randrange(2,5),rng.randrange(2,5);m=[[rng.choice([1,2,hi]) for _ in range(nc)] for _ in range(nr)];total=sum(map(sum,m))
  chi=F(0)
  for r in range(nr):
   for c in range(nc):
    e=F(sum(m[r])*sum(row[c] for row in m),total);chi+=(m[r][c]-e)**2/e
  cells=[{"row":r,"column":c,"count":m[r][c]} for r in range(nr) for c in range(nc)];rng.shuffle(cells)
  test("contingency_association_int",{"cells":"records","row_count":"int64","column_count":"int64"},{"cells":cells,"row_count":nr,"column_count":nc},
       {"total":str(total),"degrees_of_freedom":(nr-1)*(nc-1),"pearson_chi_squared":ratio(chi),"cramers_v_squared":ratio(chi/(total*(min(nr,nc)-1)))})
  k=rng.randrange(2,n+1);ym=mean(list(range(k)));den=sum((i-ym)**2 for i in range(k));out=[]
  for start in range(n-k+1):
   sample=x[start:start+k];xm=mean(sample);slope=sum((i-ym)*(v-xm) for i,v in enumerate(sample))/den
   out.append({"start":start,"end":start+k,"slope":ratio(slope)})
  test("rolling_ordinal_slope_int",{"samples":"array","window":"int64"},{"samples":x,"window":k},out)
  ranks=[rng.choice([None,1,2,3,1024]) for _ in range(n)]
  test("mean_reciprocal_rank",{"ranks":"array"},{"ranks":ranks},
       {"count":n,"hits":sum(a is not None for a in ranks),"mean_reciprocal_rank":ratio(mean([F(1,a) if a is not None else 0 for a in ranks]))})
  obs=[{"id":str(i),"tick":rng.randrange(0,8),"event":bool(rng.randrange(2))} for i in range(n)]
  horizon=rng.randrange(max(v["tick"] for v in obs)+1)
  # Integer durations: independently sum each unit interval's right-continuous survival.
  area=F(0)
  for unit in range(horizon):
   survival=F(1)
   for tick in sorted({v["tick"] for v in obs if v["tick"]<=unit}):
    risk=sum(v["tick"]>=tick for v in obs);events=sum(v["tick"]==tick and v["event"] for v in obs)
    survival*=F(risk-events,risk)
   area+=survival
  test("restricted_mean_survival_int",{"observations":"records","horizon":"int64"},{"observations":obs,"horizon":horizon},
       {"count":n,"horizon":horizon,"restricted_mean":ratio(area)})
 print(f"{count} exact synthetic Fraction cases, both DSL forms, no external data")
