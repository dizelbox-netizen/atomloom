"""Offline paired alert-score research lab: independent exact synthetic oracle."""
from pathlib import Path
from fractions import Fraction as F
from itertools import combinations,product
from collections import defaultdict
import json,random,sys,tempfile,subprocess

def rat(x,strings=True):
 f=F(x);return dict(numerator=str(f.numerator) if strings else f.numerator,denominator=str(f.denominator) if strings else f.denominator)
def scores(rows,field):return [(r[field],r["event"]) for r in rows]
def order_agreement(rows):
 c=d=lt=rt=bt=0
 for a,b in combinations(rows,2):
  x=a["baseline_score"]-b["baseline_score"];y=a["candidate_score"]-b["candidate_score"]
  if x==0 and y==0:bt+=1
  elif x==0:lt+=1
  elif y==0:rt+=1
  elif x*y>0:c+=1
  else:d+=1
 return dict(row_count=len(rows),pair_count=c+d+lt+rt+bt,concordant=c,discordant=d,left_tie_only=lt,right_tie_only=rt,both_tied=bt,comparable_agreement=rat(F(c-d,c+d),False) if c+d else None)
def full_auc(rows):
 p=[s for s,e in rows if e];n=[s for s,e in rows if not e];w=sum(a>b for a,b in product(p,n));t=sum(a==b for a,b in product(p,n));d=len(p)*len(n)-w-t
 return dict(positives=len(p),negatives=len(n),concordant_pairs=w,tied_pairs=t,discordant_pairs=d,auc=rat(F(2*w+t,2*len(p)*len(n)),False))
def curve(rows):
 p=sum(e for _,e in rows);n=len(rows)-p
 return [dict(threshold=t,true_positive=sum(e and s>=t for s,e in rows),false_positive=sum(not e and s>=t for s,e in rows),true_negative=sum(not e and s<t for s,e in rows),false_negative=sum(e and s<t for s,e in rows)) for t in sorted({s for s,e in rows},reverse=True)]
def partial_auc(rows,num,den):
 p=[s for s,e in rows if e];n=[s for s,e in rows if not e];cap=F(num,den);area=F()
 for score in set(n):
  x=F(sum(v>score for v in n),len(n));dx=F(n.count(score),len(n));w=max(F(),min(dx,cap-x))
  y=F(sum(v>score for v in p),len(p));dy=F(p.count(score),len(p))
  area+=w*y+F(dy*w*w,2*dx)
 return dict(positive_count=len(p),negative_count=len(n),fpr_limit=rat(cap),partial_auc=rat(area),mean_tpr_over_fpr=rat(area/cap))
def brier(rows,scale):
 n=len(rows);p=sum(e for _,e in rows);base=F(p,n);groups=defaultdict(list)
 for s,e in rows:groups[s].append(int(e))
 reliability=sum(F(len(g),n)*(F(s,scale)-F(sum(g),len(g)))**2 for s,g in groups.items())
 resolution=sum(F(len(g),n)*(F(sum(g),len(g))-base)**2 for g in groups.values())
 uncertainty=base*(1-base);b=F(sum((s-scale*e)**2 for s,e in rows),n*scale*scale)
 assert b==reliability-resolution+uncertainty
 return dict(count=n,groups=len(groups),positive_count=p,brier=rat(b),reliability=rat(reliability),resolution=rat(resolution),uncertainty=rat(uncertainty))
def benefit(rows,threshold,scale):
 n=len(rows);p=sum(e for _,e in rows);tp=sum(e and s>=threshold for s,e in rows);fp=sum(not e and s>=threshold for s,e in rows)
 # Count-based exact weighted utility; independent per-row construction.
 utility=lambda s,e: int(s>=threshold)* (F(1) if e else F(-threshold,scale-threshold))
 nb=sum(utility(s,e) for s,e in rows)/n
 all_nb=sum(utility(scale,e) for s,e in rows)/n
 return dict(count=n,event_count=p,true_positive=tp,false_positive=fp,threshold=rat(F(threshold,scale)),model_net_benefit=rat(nb),treat_all_net_benefit=rat(all_nb),treat_none_net_benefit=rat(0))
def oracle(inp):
 rows=inp["cases"];scale=inp["scale"];out=dict(paired_count=len(rows),rank_agreement=order_agreement(rows))
 for label,field in (("baseline","baseline_score"),("candidate","candidate_score")):
  r=scores(rows,field)
  out[label+"_auc"]=full_auc(r);out[label+"_curve"]=curve(r)
  out[label+"_partial_auc"]=partial_auc(r,inp["fpr_numerator"],inp["fpr_denominator"])
  out[label+"_brier"]=brier(r,scale)
  out[label+"_threshold_a"]=benefit(r,inp["threshold_a"],scale)
  out[label+"_threshold_b"]=benefit(r,inp["threshold_b"],scale)
 return out
def dataset(a,b,events=None,scale=10,threshold_a=3,threshold_b=7,fpr_numerator=1,fpr_denominator=4):
 if events is None:events=[True]*4+[False]*4
 return dict(cases=[dict(id=f"case-{i:03}",event=e,baseline_score=x,candidate_score=y) for i,(x,y,e) in enumerate(zip(a,b,events))],scale=scale,threshold_a=threshold_a,threshold_b=threshold_b,fpr_numerator=fpr_numerator,fpr_denominator=fpr_denominator)
base=dataset([7,3,7,7,5,3,8,6],[4,10,2,2,2,2,4,4])
shift=dataset([4,10,2,2,2,2,4,4],[7,3,7,7,5,3,8,6])
ties=dataset([5]*8,[5]*8)
def main():
 cli=Path(sys.argv[1]).resolve(strict=True);here=Path(__file__).parent;rng=random.Random(1928);hi=(1<<63)-1
 count=refusals=0
 with tempfile.TemporaryDirectory() as path:
  inpfile=Path(path)/"input.json"
  def run(inp,refuse=False):
   nonlocal count,refusals
   inpfile.write_text(json.dumps(inp));rs=[subprocess.run([cli,cmd,here/fn,"--input",inpfile],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for cmd,fn in (("run","flow.json"),("run-text","flow.loom"))]
   if refuse:
    assert all(r.returncode==1 and not r.stdout.strip() for r in rs),[(r.returncode,r.stdout,r.stderr) for r in rs];refusals+=1;return None
   assert all(r.returncode==0 and not r.stderr for r in rs),[r.stderr for r in rs];assert rs[0].stdout==rs[1].stdout
   got=json.loads(rs[0].stdout);assert got==oracle(inp),(got,oracle(inp));count+=1;return got
  for name,inp in (("input",base),("input-shift",shift),("input-ties",ties)):
   assert json.loads((here/(name+".json")).read_text())==inp
   expected=json.loads((here/(name.replace("input","expected")+".json")).read_text())
   assert run(inp)==expected
  x=oracle(base);y=oracle(shift)
  f=lambda d:F(int(d["numerator"]),int(d["denominator"]))
  # The selected synthetic example intentionally exhibits a reversal in two different dimensions.
  assert f(x["baseline_auc"]["auc"])>f(x["candidate_auc"]["auc"])
  assert f(x["baseline_partial_auc"]["partial_auc"])<f(x["candidate_partial_auc"]["partial_auc"])
  assert f(x["baseline_threshold_a"]["model_net_benefit"])>f(x["candidate_threshold_a"]["model_net_benefit"])
  assert f(x["baseline_threshold_b"]["model_net_benefit"])<f(x["candidate_threshold_b"]["model_net_benefit"])
  assert y["baseline_brier"]==x["candidate_brier"]
  assert y["candidate_partial_auc"]==x["baseline_partial_auc"]
  assert oracle(ties)["rank_agreement"]["comparable_agreement"] is None
  for _ in range(14):
   n=rng.randrange(4,16);scale=rng.choice([2,10,hi]);events=[True,False]+[rng.choice([True,False]) for _ in range(n-2)];values=[0,1,scale//2,scale-1,scale]
   run(dataset([rng.choice(values) for _ in events],[rng.choice(values) for _ in events],events,scale,1,scale-1,1,rng.choice([1,2,hi])))
  run(dataset([0,hi]*256,[hi,0]*256,[True,False]*256,hi,1,hi-1,hi-1,hi))
  import copy
  bad=[]
  def change(key,value):z=copy.deepcopy(base);z[key]=value;return z
  for key,v in (("scale",0),("threshold_a",0),("threshold_b",10),("fpr_numerator",0),("fpr_denominator",0),("fpr_numerator",5),("cases",[])):bad.append(change(key,v))
  z=copy.deepcopy(base);z["cases"][1]["id"]=z["cases"][0]["id"];bad.append(z)
  z=copy.deepcopy(base);del z["cases"][0]["candidate_score"];bad.append(z)
  z=copy.deepcopy(base);del z["cases"][0]["event"];bad.append(z)
  z=copy.deepcopy(base);z["cases"][0]["baseline_score"]=-1;bad.append(z)
  z=copy.deepcopy(base);z["cases"][0]["candidate_score"]=11;bad.append(z)
  z=copy.deepcopy(base);z["cases"][0]["event"]=1;bad.append(z)
  z=copy.deepcopy(base);z["cases"][0]["id"]={};bad.append(z)
  z=copy.deepcopy(base);z["cases"][0]["baseline_score"]=2.5;bad.append(z)
  z=copy.deepcopy(base)
  for r in z["cases"]:r["event"]=True
  bad.append(z)
  bad.append(dataset([0,10]*256+[1],[10,0]*256+[2],[True,False]*256+[True]))
  for z in bad:run(z,True)
 print(f"{count} exact paired-lab scenarios, {refusals} whole refusals, both DSL and registered assumptions; no live execution")
if __name__=="__main__":main()
