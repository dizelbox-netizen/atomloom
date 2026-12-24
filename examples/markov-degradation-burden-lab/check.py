"""Independent Fraction enumeration of all nonzero finite state paths."""
from fractions import Fraction as F
from pathlib import Path
import json, hashlib, random, subprocess, sys, tempfile
def rat(x):
 x=F(x);return {"numerator":str(x.numerator),"denominator":str(x.denominator)}
def report(initial,transition,steps,threshold):
 p=tuple(F(v,sum(initial)) for v in initial)
 m=tuple(tuple(F(v,sum(row)) for v in row) for row in transition)
 hist=[F()]*(steps+2);first=[F()]*(steps+1);reward=[F()]*(steps+1)
 def walk(path,weight):
  if len(path)==steps+1:
   visits=path.count(1);hist[visits]+=weight
   if visits:first[path.index(1)]+=weight
   for i,state in enumerate(path):
    if state==1:reward[i]+=weight
   return
  for j,w in enumerate(m[path[-1]]):
   if w:walk(path+(j,),weight*w)
 for i,w in enumerate(p):
  if w:walk((i,),w)
 assert sum(hist)==1
 dist=[{"count":i,"probability":rat(x)} for i,x in enumerate(hist)]
 hit=[];cdf=F()
 for i,w in enumerate(first):
  cdf+=w;hit.append({"step":i,"first_hit":rat(w),"cumulative_hit":rat(cdf)})
 total=sum(i*w for i,w in enumerate(hist));assert total==sum(reward)
 return dict(occupation=dict(state_count=2,target_state=1,transitions=steps,observed_positions=steps+1,distribution=dist,expected_count=rat(total)),
             first_hit=hit,horizon_hit=hit[-1:],high_burden_bins=dist[threshold:],no_degradation=dist[:1],all_degradation=dist[-1:],reward_mean=rat(sum(reward)),mean_check=True)
def oracle(inp):
 r={k:report(inp["initial_weights"],inp[k+"_transitions"],inp["steps"],inp["high_burden_threshold"]) for k in ("baseline","candidate")}
 a,b=r["baseline"],r["candidate"]
 equal_mean=a["occupation"]["expected_count"]==b["occupation"]["expected_count"]
 equal_dist=a["occupation"]["distribution"]==b["occupation"]["distribution"]
 equal_high=a["high_burden_bins"]==b["high_burden_bins"]
 equal_hit=a["horizon_hit"]==b["horizon_hit"]
 out={f"{k}_{f}":v for k,o in r.items() for f,v in o.items()}
 out.update(mean_same=equal_mean,distribution_same=equal_dist,high_burden_bins_same=equal_high,horizon_first_hit_same=equal_hit,mean_hides_distribution_difference=equal_mean and not equal_dist,both_mean_checks=True)
 return out
def main():
 cli=Path(sys.argv[1]).resolve(strict=True)
 if len(sys.argv)==3:assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
 here=Path(__file__).parent
 source=here/"flow.loom";port=here/"flow.loom.json"
 def call(*args):return subprocess.run([cli,*map(str,args)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
 fixtures=["","-shift","-identical","-zero"]
 cases=[]
 for suffix in fixtures:
  inp=json.loads((here/f"input{suffix}.json").read_text());expected=json.loads((here/f"expected{suffix}.json").read_text())
  assert oracle(inp)==expected
  workspace=json.loads((here/f"workspace{suffix}.json").read_text())
  assert workspace==dict(format="atomloom.studio.workspace",version=1,formula=source.read_text(),inputs=(here/f"input{suffix}.json").read_text())
  cases.append(inp)
 base=cases[0];assert oracle(base)["mean_hides_distribution_difference"]
 rng=random.Random(194847)
 for _ in range(12):
  horizon=rng.randrange(9)
  cases.append(dict(initial_weights=[rng.randrange(1,9),rng.randrange(1,9)],baseline_transitions=[[rng.randrange(1,9),rng.randrange(1,9)] for _ in range(2)],candidate_transitions=[[rng.randrange(1,9),rng.randrange(1,9)] for _ in range(2)],steps=horizon,high_burden_threshold=rng.randrange(1,horizon+2)))
 cases.append(dict(initial_weights=[1,0],baseline_transitions=[[0,1],[0,1]],candidate_transitions=[[1,0],[1,0]],steps=16,high_burden_threshold=17))
 cases.append(dict(initial_weights=[1000000,1],baseline_transitions=[[1,0],[0,1000000]],candidate_transitions=[[0,1],[1000000,0]],steps=16,high_burden_threshold=9))
 bad=[dict(base,steps=-1),dict(base,steps=17),dict(base,high_burden_threshold=0),dict(base,high_burden_threshold=9),dict(base,initial_weights=[0,0]),dict(base,initial_weights=[1]),dict(base,initial_weights=[1,2,3],baseline_transitions=[[1,1,1]]*3,candidate_transitions=[[1,1,1]]*3),dict(base,baseline_transitions=[[0,0],[1,1]]),dict(base,candidate_transitions=[[1,2],[2]]),dict(base,candidate_transitions=[[1,-2],[2,1]]),dict(base,initial_weights=[1,1000001]),dict(base,candidate_transitions=[[1,1000001],[1,1]]),dict(base,steps=True)]
 with tempfile.TemporaryDirectory() as td:
  p=Path(td)/"input.json"
  for inp in cases:
   p.write_text(json.dumps(inp));a,b=call("run-text",source,"--input",p),call("run",port,"--input",p)
   assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr,(inp,a.stderr,b.stderr)
   assert a.stdout==b.stdout and json.loads(a.stdout)==oracle(inp),(inp,a.stdout)
  for inp in bad:
   p.write_text(json.dumps(inp));a,b=call("run-text",source,"--input",p),call("run",port,"--input",p)
   assert a.returncode==b.returncode==1 and not a.stdout and not b.stdout,(inp,a.returncode,b.returncode,a.stdout,b.stdout)
 for suffix in fixtures:
  ws=here/f"workspace{suffix}.json";pin=hashlib.sha256(ws.read_bytes()).hexdigest()
  c=call("check-workspace",ws,"--expect-workspace",pin);assert c.returncode==0 and not c.stderr,(c.stderr,c.stdout)
  plan=json.loads(c.stdout)["plan_hash"]
  r=call("run-workspace",ws,"--expect-plan",plan,"--expect-workspace",pin)
  assert r.returncode==0 and not r.stderr and json.loads(r.stdout)==json.loads((here/f"expected{suffix}.json").read_text())
  for rejected in (call("run-workspace",ws,"--expect-plan","0"*64,"--expect-workspace",pin),call("run-workspace",ws,"--expect-plan",plan,"--expect-workspace","0"*64)):
   assert rejected.returncode!=0 and not rejected.stdout
 print(f"PASS {len(cases)} exact, {len(bad)} whole refusals both DSL, four byte-pinned workspace cases and eight stale pin refusals")
if __name__=="__main__":main()
