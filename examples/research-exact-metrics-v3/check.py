"""Independent synthetic exact oracle for the third wave of research metrics."""
from fractions import Fraction as F
from pathlib import Path
from itertools import product
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(574);lo,hi=-(1<<63),(1<<63)-1
def ratio(v):
 if v is None:return None
 v=F(v);return {"numerator":str(v.numerator),"denominator":str(v.denominator)}
def mean(xs):return sum(xs,F(0))/len(xs)
with tempfile.TemporaryDirectory(prefix="research-comparison-") as tmp:
 p=Path(tmp);count=0
 def test(name,ports,inputs,want):
  global count
  op="metrics."+name+"@1.0.0";j=p/"flow.json";t=p/"flow.loom";f=p/"input.json"
  j.write_text(json.dumps({"schema":1,"name":"probe","inputs":ports,"steps":[{"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in ports}}],"outputs":{"report":{"ref":"steps.r"}}}))
  t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ports)+");\noutput report=$steps.r;\n");f.write_text(json.dumps(inputs))
  rr=[subprocess.run([cli,cmd,path,"--input",f],capture_output=True,timeout=20) for cmd,path in [("run",j),("run-text",t)]]
  assert all(r.returncode==0 for r in rr),[r.stderr for r in rr]
  assert rr[0].stdout==rr[1].stdout and json.loads(rr[0].stdout)=={"report":want},(name,rr[0].stdout,want)
  count+=1
 for r in range(12):
  n=rng.randrange(2,12);m=rng.randrange(1,12)
  x=[rng.choice([lo,hi,-2,-1,0,1,2]) for _ in range(n)];y=[rng.choice([lo,hi,-2,-1,0,1,2]) for _ in range(m)]
  truth=[bool(rng.randrange(2)) for _ in x] if r else [False]*n
  positives=sum(truth);ap=F(0)
  if positives:
   for threshold in set(x):
    tp=sum(a and s>=threshold for s,a in zip(x,truth));selected=sum(s>=threshold for s in x)
    new=sum(a and s==threshold for s,a in zip(x,truth));ap+=F(new,positives)*F(tp,selected)
  else:ap=None
  test("binary_average_precision_int",{"rows":"records"},{"rows":[{"score":s,"actual":a} for s,a in zip(x,truth)]},
       {"positives":positives,"negatives":n-positives,"average_precision":ratio(ap)})
  rows=[{"actual":a,"ensemble":[rng.choice(y) for _ in range(rng.randrange(1,8))]} for a in x]
  scores=[mean([abs(v-row["actual"]) for v in row["ensemble"]])-mean([abs(a-b) for a,b in product(row["ensemble"],repeat=2)])/2 for row in rows]
  test("ensemble_crps_int",{"rows":"records"},{"rows":rows},{"count":n,"ensemble_members":sum(len(row["ensemble"]) for row in rows),"mean_crps":ratio(mean(scores))})
  energy=2*mean([abs(a-b) for a,b in product(x,y)])-mean([abs(a-b) for a,b in product(x,x)])-mean([abs(a-b) for a,b in product(y,y)])
  test("energy_distance_squared_int",{"left":"array","right":"array"},{"left":x,"right":y},{"left_count":n,"right_count":m,"energy_distance_squared":ratio(energy)})
  diffs=sorted(b-a for a,b in product(x,y));k=len(diffs);median=F(diffs[k//2]) if k%2 else F(diffs[k//2-1]+diffs[k//2],2)
  test("hodges_lehmann_shift_int",{"left":"array","right":"array"},{"left":x,"right":y},{"left_count":n,"right_count":m,"pairs":k,"median_shift":ratio(median)})
  z=[rng.choice(y) for _ in x];mx,mz=mean(x),mean(z);den=mean([(a-mx)**2 for a in x])+mean([(b-mz)**2 for b in z])+(mx-mz)**2
  ccc=2*mean([(a-mx)*(b-mz) for a,b in zip(x,z)])/den if den else None
  test("concordance_correlation_int",{"rows":"records"},{"rows":[{"x":a,"y":b} for a,b in zip(x,z)]},{"count":n,"concordance_correlation":ratio(ccc)})
  base=[rng.choice(y) for _ in x] if r else x;model_mse=mean([(a-b)**2 for a,b in zip(x,z)]);baseline_mse=mean([(a-b)**2 for a,b in zip(x,base)])
  test("squared_error_skill_int",{"rows":"records"},{"rows":[{"actual":a,"prediction":b,"baseline":c} for a,b,c in zip(x,z,base)]},
       {"count":n,"model_mse":ratio(model_mse),"baseline_mse":ratio(baseline_mse),"skill":ratio(1-model_mse/baseline_mse if baseline_mse else None)})
  k=rng.randrange(2,5);a=[rng.randrange(k) for _ in x];b=[rng.randrange(k) for _ in x]
  agreements=sum(c==d for c,d in zip(a,b));observed=F(agreements,n);expected=mean([int(c==d) for c,d in product(a,b)])
  test("cohen_kappa_int",{"rows":"records","class_count":"int64"},{"rows":[{"left":c,"right":d} for c,d in zip(a,b)],"class_count":k},
       {"count":n,"agreements":agreements,"observed_agreement":ratio(observed),"expected_agreement":ratio(expected),"kappa":ratio((observed-expected)/(1-expected) if expected!=1 else None)})
 print(f"{count} exact hand-oracle synthetic cases both DSL forms")
