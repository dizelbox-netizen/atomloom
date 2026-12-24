"""Independent exact small finite lot and screening references. No real inspection."""
from pathlib import Path
from fractions import Fraction as F
from itertools import combinations,product
from collections import defaultdict
from math import comb
import argparse,json,random,subprocess,tempfile
HERE=Path(__file__).resolve().parent
OPS=[
("single","inspection.single_lot_rectification_int",dict(population="int64",defects="int64",sample="int64",accept_max="int64")),
("sequential","inspection.grouped_sequential_lot_plan_int",dict(population="int64",defects="int64",stages="records")),
("invert","inspection.invert_lot_count_equal_tails_int",dict(population="int64",sample="int64",observed="int64",tail="object")),
("minimum","inspection.minimum_two_risk_sampling_plan_int",dict(population="int64",good_defects="int64",bad_defects="int64",max_good_reject="object",max_bad_accept="object")),
("aoq","inspection.maximum_rectified_outgoing_defects_int",dict(population="int64",sample="int64",accept_max="int64")),
("strat","inspection.stratified_detection_probability_int",dict(strata="records")),
("allocate","inspection.minimum_cost_stratified_detection_int",dict(strata="records",maximum_cost="int64",minimum_detection="object")),
("screen","inspection.repeat_screen_binary_decision_int",dict(trials="int64",reject_min="int64",defective_prior="object",true_positive="object",false_positive="object")),
("alarm","inspection.binary_window_first_alarm_int",dict(window="int64",minimum_ones="int64",horizon="int64",p="object")),
("ewma","inspection.ewma_limit_trace_int",dict(samples="array",initial="int64",alpha="object",lower="int64",upper="int64")),
("policy","inspection.optimal_finite_lot_stop_policy_int",dict(population="int64",prior="records",good_max="int64",max_draws="int64",draw_cost="int64",bad_accept_cost="int64",good_reject_cost="int64"))]
R=lambda n,d:dict(numerator=n,denominator=d)
frac=lambda x:F(x["numerator"],x["denominator"])
def strings(d):return {k:str(v) if isinstance(v,F) else v for k,v in d.items()}
def seqs(N,D):
 for idx in combinations(range(N),D):
  s=set(idx);yield tuple(int(i in s) for i in range(N))
def pmf(N,D,n):
 c=defaultdict(int)
 for seq in seqs(N,D):c[sum(seq[:n])]+=1
 return {k:F(v,comb(N,D)) for k,v in c.items()}
def accept(N,D,n,c):
 p=pmf(N,D,n);return sum((m for k,m in p.items() if k<=c),F(0)),sum((m*(D-k) for k,m in p.items() if k<=c),F(0))
def miss(s,n):return pmf(s["population"],s["defects"],n).get(0,F(0))
def reference(k,x):
 N=x.get("population");D=x.get("defects");n=x.get("sample");c=x.get("accept_max")
 if k=="single":
  a,o=accept(N,D,n,c);return strings(dict(accept=a,reject=1-a,expected_outgoing_defects=o,expected_total_inspected=n+(1-a)*(N-n),outgoing_defect_fraction=o/N))
 if k=="sequential":
  stages=x["stages"];counts=[[0,0,0] for _ in stages];es=eo=et=0;den=comb(N,D)
  for seq in seqs(N,D):
   t=0
   for i,s in enumerate(stages):
    t+=s["draw"];v=sum(seq[:t])
    if v<=s["accept_max"]:counts[i][0]+=1;eo+=D-v;es+=t;et+=t;break
    if v>=s["reject_min"]:counts[i][1]+=1;es+=t;et+=N;break
    counts[i][2]+=1
  t=0;out=[]
  for i,(s,(a,b,z)) in enumerate(zip(stages,counts)):
   t+=s["draw"];out.append(strings(dict(ordinal=i,drawn=t,accepted_here=F(a,den),rejected_here=F(b,den),continues=F(z,den))))
  return strings(dict(stages=out,accept=F(sum(a for a,b,z in counts),den),reject=F(sum(b for a,b,z in counts),den),expected_sample_draws=F(es,den),expected_outgoing_defects=F(eo,den),expected_total_inspected=F(et,den)))
 if k=="invert":
  q=frac(x["tail"]);v=x["observed"];out=[]
  for D in range(N+1):
   p=pmf(N,D,n);a=sum((m for j,m in p.items() if j<=v),F(0));b=sum((m for j,m in p.items() if j>=v),F(0))
   if min(a,b)>=q:out.append(strings(dict(defects=D,lower_tail=a,upper_tail=b)))
  return dict(included=out,tail_threshold=str(q))
 if k=="minimum":
  for n in range(1,N+1):
   for c in range(n+1):
    a=1-accept(N,x["good_defects"],n,c)[0];b=accept(N,x["bad_defects"],n,c)[0]
    if a<=frac(x["max_good_reject"]) and b<=frac(x["max_bad_accept"]):return dict(feasible=True,plan=strings(dict(sample=n,accept_max=c,good_reject=a,bad_accept=b)))
  return dict(feasible=False,plan=None)
 if k=="aoq":
  out=[accept(N,D,n,c)[1]/N for D in range(N+1)];v=max(out)
  return dict(curve=[dict(defects=d,outgoing_fraction=str(a)) for d,a in enumerate(out)],maximum_fraction=str(v),first_maximizer_defects=out.index(v))
 if k=="strat":
  p=F(1);out=[]
  for i,s in enumerate(x["strata"]):
   q=miss(s,s["sample"]);p*=q;out.append(dict(ordinal=i,miss=str(q)))
  return strings(dict(strata=out,miss=p,detect=1-p))
 if k=="allocate":
  rows=x["strata"];best=None
  for a in product(*(range(s["population"]+1) for s in rows)):
   cost=sum(v*s["unit_cost"] for v,s in zip(a,rows))
   if cost>x["maximum_cost"]:continue
   p=F(1)
   for s,v in zip(rows,a):p*=miss(s,v)
   if 1-p<frac(x["minimum_detection"]):continue
   key=(cost,p,a)
   if best is None or key<best:best=key
  if best is None:return dict(feasible=False,plan=None)
  cost,p,a=best;return dict(feasible=True,plan=dict(cost=cost,allocation=list(a),detect=str(1-p)))
 if k=="screen":
  def rejection(p):
   n=x["trials"];return sum((p**sum(s)*(1-p)**(n-sum(s)) for s in product((0,1),repeat=n) if sum(s)>=x["reject_min"]),F(0))
  p=frac(x["defective_prior"]);a=1-rejection(frac(x["true_positive"]));b=rejection(frac(x["false_positive"]));j=p*a;all_=j+(1-p)*(1-b)
  return strings(dict(conditional_bad_accept=a,conditional_good_reject=b,accept=all_,joint_bad_accept=j,defective_given_accept=j/all_ if all_ else None))
 if k=="alarm":
  p=frac(x["p"]);h=x["horizon"];w=x["window"];a=[F(0)]*(h+1);never=F(0);et=F(0)
  for seq in product((0,1),repeat=h):
   m=p**sum(seq)*(1-p)**(h-sum(seq));hit=next((t for t in range(w,h+1) if sum(seq[t-w:t])>=x["minimum_ones"]),None)
   if hit is None:never+=m;et+=h*m
   else:a[hit]+=m;et+=hit*m
  return strings(dict(trace=[dict(tick=t,first_alarm=str(a[t]),cumulative=str(sum(a[:t+1]))) for t in range(1,h+1)],never_by_horizon=never,expected_truncated_ticks=et))
 if k=="ewma":
  a=frac(x["alpha"]);q=1-a;out=[]
  for i in range(len(x["samples"])):
   v=q**(i+1)*x["initial"]+sum(a*q**(i-j)*s for j,s in enumerate(x["samples"][:i+1]));side="below" if v<x["lower"] else "above" if v>x["upper"] else "inside";out.append(dict(ordinal=i,value=str(v),side=side))
  return dict(trace=out,first_signal_ordinal=next((r["ordinal"] for r in out if r["side"]!="inside"),None))
 if k=="policy":
  total=sum(r["weight"] for r in x["prior"]);worlds=[(seq,F(r["weight"],total*comb(N,r["defects"])),r["defects"]<=x["good_max"]) for r in x["prior"] for seq in seqs(N,r["defects"])]
  reached={}
  def solve(ws,n,j):
   mass=sum(m for _,m,_ in ws);good=sum(m for _,m,g in ws if g);bad=mass-good
   choices=[(bad*x["bad_accept_cost"],"accept",[]),(good*x["good_reject_cost"],"reject",[])]
   if n<x["max_draws"]:
    children=[]
    for b in (0,1):
     sub=[r for r in ws if r[0][n]==b]
     if sub:children.append(solve(sub,n+1,j+b))
    choices.append((mass*x["draw_cost"]+sum(z[0] for z in children),"inspect",sum((z[1] for z in children),[])))
   v,act,rows=min(choices,key=lambda z:z[0]);return v, [dict(drawn=n,observed=j,action=act,conditional_expected_loss=str(v/mass)),*rows]
  v,rows=solve(worlds,0,0)
  for row in rows:
   key=(row["drawn"],row["observed"]);assert key not in reached or reached[key]==row;reached[key]=row
  return dict(initial_action=reached[(0,0)]["action"],expected_loss=str(v),reachable_policy=[reached[k] for k in sorted(reached)])
 raise ValueError(k)
FIX={
"single":dict(population=6,defects=2,sample=2,accept_max=0),
"sequential":dict(population=6,defects=2,stages=[dict(draw=2,accept_max=0,reject_min=2),dict(draw=2,accept_max=1,reject_min=2)]),
"invert":dict(population=6,sample=3,observed=1,tail=R(1,10)),
"minimum":dict(population=6,good_defects=0,bad_defects=3,max_good_reject=R(1,10),max_bad_accept=R(1,4)),
"aoq":dict(population=6,sample=2,accept_max=0),
"strat":dict(strata=[dict(population=4,defects=1,sample=1),dict(population=3,defects=2,sample=1)]),
"allocate":dict(strata=[dict(population=4,defects=1,unit_cost=1),dict(population=3,defects=2,unit_cost=2)],maximum_cost=5,minimum_detection=R(3,4)),
"screen":dict(trials=3,reject_min=2,defective_prior=R(1,5),true_positive=R(3,4),false_positive=R(1,4)),
"alarm":dict(window=3,minimum_ones=2,horizon=5,p=R(1,3)),
"ewma":dict(samples=[1,7,10,1,-8],initial=0,alpha=R(1,2),lower=-2,upper=4),
"policy":dict(population=5,prior=[dict(defects=0,weight=1),dict(defects=3,weight=1)],good_max=1,max_draws=3,draw_cost=1,bad_accept_cost=10,good_reject_cost=8)}
def bundle():
 ins={};data={};steps=[];outs={}
 for k,op,ports in OPS:
  for p,t in ports.items():ins[k+"_"+p]=t;data[k+"_"+p]=FIX[k][p]
  steps.append(dict(id=k,use=op+"@1.0.0",with_={p:dict(ref="inputs."+k+"_"+p) for p in ports}));steps[-1]["with"]=steps[-1].pop("with_");outs[k]=dict(ref="steps."+k)
 # Reuse explicit pure getter to expose selected plan feasibility.
 steps.append({"id":"feasible","use":"object.get_bool@1.0.0","with":{"object":{"ref":"steps.minimum"},"field":{"value":"feasible"}}});outs["feasible"]=dict(ref="steps.feasible")
 expect={k:reference(k,x) for k,x in FIX.items()};expect["feasible"]=expect["minimum"]["feasible"]
 return dict(schema=1,name="inspection_lab",inputs=ins,steps=steps,outputs=outs),data,expect
def loom(d):
 s="loom 1;\nformula "+d["name"]+";\n"
 for p,t in d["inputs"].items():s+=f"input {p}: {t};\n"
 for st in d["steps"]:
  a=", ".join(p+" = "+("$"+v["ref"] if "ref" in v else json.dumps(v["value"])) for p,v in st["with"].items());s+=f"let {st['id']} = {st['use']}({a});\n"
 return s+"".join(f"output {k} = ${v['ref']};\n" for k,v in d["outputs"].items())
def cases():
 yield from FIX.items();rng=random.Random(93)
 for _ in range(8):
  N=rng.randint(2,7);D=rng.randrange(N+1);n=rng.randint(1,N);c=rng.randrange(n+1);yield "single",dict(population=N,defects=D,sample=n,accept_max=c);yield "aoq",dict(population=N,sample=n,accept_max=c)
  yield "invert",dict(population=N,sample=n,observed=rng.randrange(n+1),tail=R(1,5))
  yield "minimum",dict(population=N,good_defects=0,bad_defects=max(1,D),max_good_reject=R(1,5),max_bad_accept=R(1,4))
  yield "sequential",dict(population=N,defects=D,stages=[dict(draw=1,accept_max=-1,reject_min=2),dict(draw=N-1,accept_max=c if c<=N else N,reject_min=c+1)])
  s=[dict(population=rng.randint(1,4),defects=1,unit_cost=rng.randint(1,3)) for _ in range(3)]
  yield "allocate",dict(strata=s,maximum_cost=rng.randrange(9),minimum_detection=R(rng.randrange(4),3));yield "strat",dict(strata=[dict(population=r["population"],defects=1,sample=rng.randrange(r["population"]+1)) for r in s])
  yield "screen",dict(trials=4,reject_min=rng.randint(1,4),defective_prior=R(rng.randrange(5),4),true_positive=R(rng.randrange(5),4),false_positive=R(rng.randrange(5),4))
  yield "alarm",dict(window=rng.randint(1,3),minimum_ones=1,horizon=rng.randint(0,7),p=R(rng.randrange(4),3))
  yield "ewma",dict(samples=[rng.randint(-5,5) for _ in range(4)],initial=0,alpha=R(rng.randint(1,3),3),lower=-1,upper=1)
  yield "policy",dict(population=N,prior=[dict(defects=0,weight=1),dict(defects=max(1,D),weight=2)],good_max=0,max_draws=min(3,N),draw_cost=rng.randrange(3),bad_accept_cost=5,good_reject_cost=4)
 yield "allocate",dict(strata=[dict(population=3,defects=1,unit_cost=1),dict(population=2,defects=2,unit_cost=1)],maximum_cost=4,minimum_detection=R(1,1))
 yield "ewma",dict(samples=[-(2**63),2**63-1],initial=2**63-1,alpha=R(1,2),lower=-(2**63),upper=2**63-1)
def strict(a,b):
 assert type(a)is type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:strict(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):strict(x,y)
 else:assert a==b,(a,b)
def main():
 ap=argparse.ArgumentParser();ap.add_argument("--oracle-only",action="store_true");ap.add_argument("--binary",type=Path);ap.add_argument("--write-fixture",action="store_true");a=ap.parse_args();d,x,y=bundle()
 if a.write_fixture:
  for name,v in (("formula.json",d),("input.json",x),("expected.json",y)):(HERE/name).write_text(json.dumps(v,indent=2)+"\n")
  (HERE/"formula.loom").write_text(loom(d));return
 for name,v in (("formula.json",d),("input.json",x),("expected.json",y)):strict(json.loads((HERE/name).read_text()),v)
 assert (HERE/"formula.loom").read_text()==loom(d)
 checks=list(cases())
 for k,x in checks:
  z=reference(k,x)
  if k in ("single","sequential"):assert F(z["accept"])+F(z["reject"])==1
  if k=="alarm":assert sum((F(r["first_alarm"]) for r in z["trace"]),F(0))+F(z["never_by_horizon"])==1
 if a.oracle_only:print("PASS independent fixture and",len(checks),"positive references; native not run");return
 assert a.binary
 binary=str(a.binary.resolve(strict=True));ops={k:(op,p) for k,op,p in OPS}
 bad=[("single","sample",0),("sequential","stages",[dict(draw=2,accept_max=0,reject_min=2)]),("invert","tail",R(1,2)),("minimum","bad_defects",0),("aoq","accept_max",9),("strat","strata",[]),("allocate","maximum_cost",-1),("screen","reject_min",0),("alarm","window",9),("ewma","alpha",R(0,1)),("policy","prior",[dict(defects=1,weight=1),dict(defects=1,weight=2)])]
 with tempfile.TemporaryDirectory() as td:
  root=Path(td)
  def run(d,x,y,refuse=False):
   p=root/"formula.json";l=root/"formula.loom";i=root/"input.json";p.write_text(json.dumps(d));l.write_text(loom(d));i.write_text(json.dumps(x))
   rs=[subprocess.run([binary,cmd,str(f),"--input",str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30) for cmd,f in (("run",p),("run-text",l))]
   if refuse:assert all(r.returncode==1 and not r.stdout.strip() for r in rs);return
   assert all(r.returncode==0 and not r.stderr for r in rs),[(r.returncode,r.stderr) for r in rs];assert rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout),y)
  def one(k):
   op,p=ops[k];return dict(schema=1,name="inspection_case",inputs=p,steps=[{"id":"r","use":op+"@1.0.0","with":{f:dict(ref="inputs."+f) for f in p}}],outputs=dict(result=dict(ref="steps.r")))
  d,x,y=bundle();run(d,x,y)
  for k,x in checks:run(one(k),x,dict(result=reference(k,x)))
  for k,p,v in bad:run(one(k),dict(FIX[k],**{p:v}),None,True)
 print("PASS",len(checks),"dual positives",len(bad),"whole refusals and 12-step fixture")
if __name__=="__main__":main()
