"""Independent exact survey estimators: symmetric HT variance and diagonal benchmark."""
from fractions import Fraction as F
from pathlib import Path
import hashlib,json,random,subprocess,sys,tempfile

def rat(x):
 x=F(x);return dict(numerator=str(x.numerator),denominator=str(x.denominator))
def estim(sample,joint,scale):
 p=[F(r["p_numerator"],r["p_denominator"]) for r in sample]
 assert len(sample)==2 and all(r["p_denominator"]==scale for r in sample)
 assert [F(joint[i][i],scale) for i in range(2)]==p
 x=[F(r["value"])/q for r,q in zip(sample,p)]
 total=sum(x);independent=sum((1-q)*v*v for q,v in zip(p,x))
 pair=F(joint[0][1],scale)
 # Sum the diagonal separately, then add the two symmetric off-diagonals.
 var=independent+2*(1-p[0]*p[1]/pair)*x[0]*x[1]
 return dict(sample_count=2,estimated_total=rat(total),estimated_variance=rat(var),variance_nonnegative=var>=0),dict(sample_count=2,total_estimate=rat(total),variance_estimate=rat(independent))
def oracle(inp):
 a,pa=estim(inp["sample"],inp["baseline_joint"],inp["scale"])
 b,pb=estim(inp["sample"],inp["candidate_joint"],inp["scale"])
 assert pa==pb
 equal_total=a["estimated_total"]==b["estimated_total"]
 equal_variance=a["estimated_variance"]==b["estimated_variance"]
 return dict(baseline_design=a,candidate_design=b,independent_benchmark=pa,
             same_total=equal_total,same_variance=equal_variance,
             same_total_different_variance=equal_total and not equal_variance,
             baseline_total_matches_independent=a["estimated_total"]==pa["total_estimate"],
             candidate_total_matches_independent=b["estimated_total"]==pa["total_estimate"],
             baseline_variance_matches_independent=a["estimated_variance"]==pa["variance_estimate"],
             candidate_variance_matches_independent=b["estimated_variance"]==pa["variance_estimate"],
             baseline_nonnegative=a["variance_nonnegative"],candidate_nonnegative=b["variance_nonnegative"],
             any_negative_variance=not(a["variance_nonnegative"] and b["variance_nonnegative"]))
def row(v,p,s):return dict(value=v,p_numerator=p,p_denominator=s)
def case(v1,v2,p1,p2,q1,q2,s):
 return dict(sample=[row(v1,p1,s),row(v2,p2,s)],baseline_joint=[[p1,q1],[q1,p2]],candidate_joint=[[p1,q2],[q2,p2]],scale=s)
def main():
 cli=Path(sys.argv[1]).resolve(strict=True)
 if len(sys.argv)==3:assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
 here=Path(__file__).parent;source=here/"flow.loom";portable=here/"flow.loom.json"
 def call(*args):return subprocess.run([cli,*map(str,args)],capture_output=True,timeout=30,stdin=subprocess.DEVNULL)
 fixtures=["","-independent","-negative","-signed"]
 cases=[]
 for suf in fixtures:
  inp=json.loads((here/f"input{suf}.json").read_text());assert oracle(inp)==json.loads((here/f"expected{suf}.json").read_text())
  w=json.loads((here/f"workspace{suf}.json").read_text());assert w==dict(format="atomloom.studio.workspace",version=1,formula=source.read_text(),inputs=(here/f"input{suf}.json").read_text())
  cases.append(inp)
 base=cases[0];assert oracle(base)["same_total_different_variance"]
 rng=random.Random(1948);lo,hi=-(1<<63),(1<<63)-1
 for _ in range(12):
  s=rng.randrange(2,101);p1,p2=rng.randrange(1,s+1),rng.randrange(1,s+1)
  low=max(1,p1+p2-s);high=min(p1,p2)
  cases.append(case(rng.choice([lo,hi,-10,0,25]),rng.choice([lo,hi,-10,0,25]),p1,p2,rng.randrange(low,high+1),rng.randrange(low,high+1),s))
 cases.extend([case(lo,hi,1,1,1,1,1000000),case(0,0,2,4,1,2,8),case(hi,lo,8,8,8,8,8)])
 bad=[dict(base,scale=0),dict(base,scale=1000001),dict(base,sample=[]),dict(base,sample=base["sample"][:1]),dict(base,sample=base["sample"]+[row(0,1,8)]),
      dict(base,sample=[row(4,4,16),row(3,6,8)]),dict(base,sample=[row(4,3,8),row(3,6,8)]),dict(base,sample=[dict(value=4,p_numerator=4,p_denominator=8,x=0),row(3,6,8)]),
      dict(base,baseline_joint=[[4,2],[3,6]]),dict(base,candidate_joint=[[4,1],[1,6]]),dict(base,candidate_joint=[[4,5],[5,6]]),dict(base,baseline_joint=[[4,2],[2,5]]),dict(base,candidate_joint=[[4,2],[2,0]]),dict(base,baseline_joint=[[4],[2,6]]),dict(base,sample=[row(True,4,8),row(3,6,8)])]
 with tempfile.TemporaryDirectory() as td:
  p=Path(td)/"input.json"
  for inp in cases:
   p.write_text(json.dumps(inp));a,b=call("run-text",source,"--input",p),call("run",portable,"--input",p)
   assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr,(inp,a.stderr,b.stderr)
   assert a.stdout==b.stdout and json.loads(a.stdout)==oracle(inp),(inp,a.stdout,oracle(inp))
  for inp in bad:
   p.write_text(json.dumps(inp));a,b=call("run-text",source,"--input",p),call("run",portable,"--input",p)
   assert a.returncode==b.returncode==1 and not a.stdout and not b.stdout,(inp,a.returncode,b.returncode,a.stdout,b.stdout)
 for suf in fixtures:
  w=here/f"workspace{suf}.json";pin=hashlib.sha256(w.read_bytes()).hexdigest()
  c=call("check-workspace",w,"--expect-workspace",pin);assert c.returncode==0 and not c.stderr,(c.stderr,c.stdout)
  plan=json.loads(c.stdout)["plan_hash"]
  r=call("run-workspace",w,"--expect-plan",plan,"--expect-workspace",pin);assert r.returncode==0 and not r.stderr and json.loads(r.stdout)==json.loads((here/f"expected{suf}.json").read_text())
  for badrun in (call("run-workspace",w,"--expect-plan","0"*64,"--expect-workspace",pin),call("run-workspace",w,"--expect-plan",plan,"--expect-workspace","0"*64)):
   assert badrun.returncode!=0 and not badrun.stdout
 print(f"PASS {len(cases)} exact, {len(bad)} whole refusals both DSL; four exact byte-pinned workspaces and eight stale-pin refusals")
if __name__=="__main__":main()
