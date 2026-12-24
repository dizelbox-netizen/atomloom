"""Independent finite synthetic experimental-design references (no empirical inference)."""
import itertools,json,sys,tempfile,subprocess,random
from collections import defaultdict
from fractions import Fraction as F
from pathlib import Path
P=Path(__file__).parent
OPS=[
("crossover","design.audit_crossover_period_carryover_balance_int",dict(treatments="int64",sequences="records"),"x134Crossover"),
("allocation","design.minimum_cost_crossover_sequence_allocation_int",dict(treatments="int64",candidates="records",subjects="int64",period_target="array",carryover_target="array"),"x134Allocate"),
("split","metrics.balanced_split_plot_error_strata_int",dict(observations="array"),"x134Split"),
("blocks","design.incomplete_block_treatment_information_int",dict(treatments="int64",blocks="array",contrasts="array"),"x134Block"),
("rerandom","design.finite_mahalanobis_rerandomization_distribution_int",dict(covariates="array",assignments="array",threshold="object"),"x134Rerandom"),
("maxt","metrics.declared_joint_max_t_tail_masses_int",dict(statistics="array",observed="int64"),"x134MaxT"),
("closed","metrics.closed_testing_complete_intersection_masses_int",dict(hypotheses="int64",intersections="records"),"x134Closed"),
("recycle","metrics.declared_graphical_alpha_recycling_trace_int",dict(masses="array",alpha="array",transitions="array"),"x134Recycle"),
("urn","probability.finite_binary_play_winner_urn_distribution_int",dict(initial="array",success_probabilities="array",steps="int64"),"x134Urn"),
("multi","probability.finite_multiarm_staged_selection_mass_int",dict(probabilities="array",stages="records"),"x134Multi"),
("augment","design.minimum_cost_contrast_estimability_augmentation_int",dict(existing="array",candidates="records",contrasts="array"),"x134Augment")]
def exact(a,b):
 assert type(a) is type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:exact(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):exact(x,y)
 else:assert a==b,(a,b)
def q(a,b=1):return dict(numerator=a,denominator=b)
def frac(x):return F(x["numerator"],x["denominator"])
def wire(a):return list(map(str,a))
def matrix(a):return [wire(x) for x in a]
def mean(a):return F(sum(a),len(a))
def det(m):
 if not m:return F(1)
 return sum((-1)**i*m[0][i]*det([[r[j] for j in range(len(r)) if j!=i] for r in m[1:]]) for i in range(len(m)))
def solve(m,b):
 D=det(m);assert D
 return [det([[b[i] if j==k else x for j,x in enumerate(r)] for i,r in enumerate(m)])/D for k in range(len(b))]
def rank(m,d):
 for k in range(min(len(m),d),0,-1):
  if any(det([[m[i][j] for j in cs] for i in rs]) for rs in itertools.combinations(range(len(m)),k) for cs in itertools.combinations(range(d),k)):return k
 return 0
def crossover(d):
 n=d["treatments"];s=[z["sequence"] for z in d["sequences"] for _ in range(z["count"])]
 p=[[sum(x[k]==j for x in s) for j in range(n)] for k in range(len(s[0]))]
 c=[[sum(sum((x,y)==(i,j) for x,y in zip(v,v[1:])) for v in s) for j in range(n)] for i in range(n)]
 return dict(subjects=len(s),period_counts=p,carryover_counts=c,period_uniform=all(len(set(v))==1 for v in p),ordered_carryover_uniform=len(set(sum(c,[])))==1)
def allocation(d):
 opts=[]
 for w in itertools.product(*(range(x["maximum"]+1) for x in d["candidates"])):
  if sum(w)!=d["subjects"]:continue
  if not sum(w):p=[[0]*d["treatments"] for _ in d["period_target"]];c=[[0]*d["treatments"] for _ in range(d["treatments"])]
  else:
   a=crossover(dict(treatments=d["treatments"],sequences=[dict(sequence=x["sequence"],count=k) for x,k in zip(d["candidates"],w) if k]));p=a["period_counts"];c=a["carryover_counts"]
  if p==d["period_target"] and c==d["carryover_target"]:opts.append((sum(x["cost"]*k for x,k in zip(d["candidates"],w)),w))
 if not opts:return dict(found=False,cost=None,counts=None)
 c,w=min(opts);return dict(found=True,cost=c,counts=list(w))
def split(d):
 x=d["observations"];a,r,b=len(x),len(x[0]),len(x[0][0])
 g=mean(sum((sum(v,[]) for v in x),[]));A=[mean(sum(v,[])) for v in x];B=[mean([x[i][j][k] for i in range(a) for j in range(r)]) for k in range(b)]
 AB=[[mean([x[i][j][k] for j in range(r)]) for k in range(b)] for i in range(a)];P=[[mean(v) for v in q] for q in x]
 ss=[r*b*sum((u-g)**2 for u in A),b*sum((P[i][j]-A[i])**2 for i in range(a) for j in range(r)),a*r*sum((u-g)**2 for u in B),r*sum((AB[i][k]-A[i]-B[k]+g)**2 for i in range(a) for k in range(b)),sum((x[i][j][k]-P[i][j]-AB[i][k]+A[i])**2 for i in range(a) for j in range(r) for k in range(b))]
 df=[a-1,a*(r-1),b-1,(a-1)*(b-1),a*(r-1)*(b-1)];ms=[v/k for v,k in zip(ss,df)];f=[str(ms[i]/ms[j]) if ms[j] else None for i,j in [(0,1),(2,4),(3,4)]]
 return dict(sum_squares=wire(ss),degrees_of_freedom=df,mean_squares=wire(ms),f_ratios=f)
def blocks(d):
 n=d["treatments"];bs=d["blocks"];C=[[sum((F(b.count(i)) if i==j else 0)-F(b.count(i)*b.count(j),len(b)) for b in bs) for j in range(n)] for i in range(n)];remaining=set(range(n));groups=[]
 while remaining:
  g={min(remaining)}
  while True:
   h=g|{j for b in bs if g.intersection(b) for j in b}
   if h==g:break
   g=h
  groups.append(sorted(g));remaining-=g
 out=[]
 for v in d["contrasts"]:
  ok=all(sum(v[i] for i in g)==0 for g in groups);value=None
  if ok:
   variance=F(0)
   for g in groups:
    ids=g[1:];m=[[C[i][j] for j in ids] for i in ids];b=[F(v[i]) for i in ids]
    if ids:variance+=sum(x*y for x,y in zip(b,solve(m,b)))
   value=str(variance)
  out.append(dict(estimable=ok,variance_multiplier=value))
 return dict(information=matrix(C),components=groups,contrasts=out)
def rerandom(d):
 x=d["covariates"];As=d["assignments"];k=len(x[0]);diff=[[mean([x[i][j] for i,b in enumerate(a) if b])-mean([x[i][j] for i,b in enumerate(a) if not b]) for j in range(k)] for a in As]
 m=[mean(col) for col in zip(*diff)];z=[[v-u for v,u in zip(row,m)] for row in diff]
 C=[[mean([v[i]*v[j] for v in z]) for j in range(k)] for i in range(k)];ds=[sum(a*b for a,b in zip(v,solve(C,v))) for v in z];keep=[i for i,x in enumerate(ds) if x<=frac(d["threshold"])]
 return dict(mean_difference=wire(m),covariance=matrix(C),distances_squared=wire(ds),accepted=keep,accepted_mass=str(F(len(keep),len(ds))),minimum=str(min(ds)),maximum=str(max(ds)))
def maxt(d):
 x=d["statistics"];v=x[d["observed"]];n=len(x)
 return dict(assignments=n,rows=[dict(observed_absolute=abs(a),raw_mass=str(F(sum(abs(r[j])>=abs(a) for r in x),n)),max_t_mass=str(F(sum(max(map(abs,r))>=abs(a) for r in x),n))) for j,a in enumerate(v)])
def closed(d):
 rows=[]
 for i in range(d["hypotheses"]):
  xs=[(frac(x["mass"]),x["mask"]) for x in d["intersections"] if x["mask"]&(1<<i)];m=max(a for a,b in xs);rows.append(dict(hypothesis=i,adjusted_mass=str(m),maximizing_masks=sorted(b for a,b in xs if a==m)))
 return dict(rows=rows)
def recycle(d):
 p=list(map(frac,d["masses"]));a=list(map(frac,d["alpha"]));g=[list(map(frac,r)) for r in d["transitions"]];n=len(a);active=set(range(n));total=sum(a);disc=F(0);rejected=[];trace=[]
 while True:
  eligible=[i for i in sorted(active) if p[i]<=a[i]]
  if not eligible:break
  i=eligible[0];active.remove(i);rejected.append(i);mass=a[i]
  moved=[mass*g[i][j] if j in active else F(0) for j in range(n)];lost=mass-sum(moved);disc+=lost
  a=[v+w if j!=i else F(0) for j,(v,w) in enumerate(zip(a,moved))]
  g=[[((g[j][k]+g[j][i]*g[i][k])/(1-g[j][i]*g[i][j]) if g[j][i]*g[i][j]!=1 else F(0)) if j in active and k in active and j!=k else F(0) for k in range(n)] for j in range(n)]
  trace.append(dict(rejected=i,alpha_before=str(mass),transferred=wire(moved),discarded=str(lost),alpha_after=wire(a),transition_after=matrix(g)))
 assert total==sum(a)+disc
 return dict(rejected=rejected,trace=trace,final_alpha=wire(a),initial_total=str(total),remaining_total=str(sum(a)),discarded_total=str(disc))
def urn(d):
 start=d["initial"];p=list(map(frac,d["success_probabilities"]));m=defaultdict(F)
 # Enumerate actual ordered assignment/outcome paths, not sufficient-state DP.
 for sequence in itertools.product(itertools.product(range(2),range(2)),repeat=d["steps"]):
  balls=start[:];assigned=successa=successb=0;mass=F(1)
  for arm,result in sequence:
   mass*=F(balls[arm],sum(balls))*(p[arm] if result else 1-p[arm]);balls[arm if result else 1-arm]+=1;assigned+=arm==0;successa+=arm==0 and result;successb+=arm==1 and result
  if mass:m[assigned,successa,successb]+=mass
 assert sum(m.values())==1
 return dict(rows=[dict(assigned_a=a,success_a=b,success_b=c,mass=str(v)) for (a,b,c),v in sorted(m.items())],total_mass="1")
def multi(d):
 p=list(map(frac,d["probabilities"]));n=len(p);m=defaultdict(F);expected=F(0)
 def rec(t,active,success,draws,mass):
  nonlocal expected
  if t==len(d["stages"]):
   winners=[] if not active else [i for i in active if F(success[i],draws[i])==max(F(success[j],draws[j]) for j in active)]
   m[sum(1<<i for i in active),sum(1<<i for i in winners)]+=mass;return
  st=d["stages"][t];events=[i for i in active for _ in range(st["draws"][i])];expected+=mass*len(events)
  for outcome in itertools.product(range(2),repeat=len(events)):
   s=success[:];a=draws[:];q=mass
   for i,b in zip(events,outcome):q*=p[i] if b else 1-p[i];s[i]+=b;a[i]+=1
   if q:rec(t+1,[i for i in active if s[i]>=st["thresholds"][i]],s,a,q)
 rec(0,list(range(n)),[0]*n,[0]*n,F(1));assert sum(m.values())==1
 def ids(k):return [i for i in range(n) if k&(1<<i)]
 return dict(outcomes=[dict(survivors=ids(a),winners=ids(b),mass=str(v)) for (a,b),v in sorted(m.items())],total_mass="1",expected_draws=str(expected))
def augment(d):
 cs=d["candidates"];base=d["existing"];d0=len(d["contrasts"][0]);r0=rank(base,d0);opts=[]
 for w in itertools.product([0,1],repeat=len(cs)):
  m=base+[v["row"] for v,k in zip(cs,w) if k];r=rank(m,d0)
  if r==rank(m+d["contrasts"],d0):opts.append((sum(v["cost"]*k for v,k in zip(cs,w)),sum(w),sum(k<<i for i,k in enumerate(w)),r))
 if not opts:return dict(found=False,cost=None,selected=[],rank_before=r0,rank_after=None)
 c,_,mask,r=min(opts);return dict(found=True,cost=c,selected=[i for i in range(len(cs)) if mask&(1<<i)],rank_before=r0,rank_after=r)
REF=[crossover,allocation,split,blocks,rerandom,maxt,closed,recycle,urn,multi,augment]
def fixture():
 return [dict(treatments=2,sequences=[dict(sequence=[0,1],count=2),dict(sequence=[1,0],count=2)]),
 dict(treatments=2,candidates=[dict(sequence=[0,1],maximum=4,cost=2),dict(sequence=[1,0],maximum=4,cost=1),dict(sequence=[0,1],maximum=4,cost=2)],subjects=4,period_target=[[2,2],[2,2]],carryover_target=[[0,2],[2,0]]),
 dict(observations=[[[1,4],[3,3]],[[2,7],[4,8]]]),
 dict(treatments=4,blocks=[[0,1],[1,2],[0,2]],contrasts=[[1,-1,0,0],[1,0,0,-1],[0,0,0,0]]),
 dict(covariates=[[0],[1],[4],[5]],assignments=[list(v) for v in itertools.product(range(2),repeat=4) if sum(v)==2],threshold=q(1)),
 dict(statistics=[[1,-2],[0,3],[-2,1],[1,1]],observed=0),
 dict(hypotheses=3,intersections=[dict(mask=i,mass=q((i*3)%7,7)) for i in range(1,8)]),
 dict(masses=[q(1,20),q(1,10),q(1,5)],alpha=[q(1,10),q(1,20),q(0)],transitions=[[q(0),q(1,2),q(1,2)],[q(1,2),q(0),q(1,2)],[q(1),q(0),q(0)]]),
 dict(initial=[1,2],success_probabilities=[q(1,3),q(2,3)],steps=3),
 dict(probabilities=[q(1,3),q(2,3)],stages=[dict(draws=[1,1],thresholds=[1,0]),dict(draws=[2,1],thresholds=[2,1])]),
 dict(existing=[[1,0,0]],candidates=[dict(row=[0,1,0],cost=2),dict(row=[0,0,1],cost=2),dict(row=[0,1,-1],cost=3)],contrasts=[[0,1,-1]])]
def cases():
 for i,d in enumerate(fixture()):yield i,d
 r=random.Random(134)
 for _ in range(9):
  d=fixture()[0];d["sequences"][0]["count"]=r.randrange(1,5);d["sequences"][1]["sequence"]=[r.randrange(2),r.randrange(2)];yield 0,d
  d=fixture()[1];[x.update(cost=r.randrange(4),maximum=r.randrange(5)) for x in d["candidates"]];yield 1,d
  yield 2,dict(observations=[[[r.randrange(-4,5) for k in range(3)] for j in range(2)] for i in range(2)])
  d=fixture()[3];d["blocks"]=[[r.randrange(4) for i in range(3)] for j in range(3)];yield 3,d
  d=fixture()[4];d["covariates"]=[[0],[r.randrange(1,3)],[r.randrange(3,6)],[7]];d["threshold"]=q(r.randrange(5),2);yield 4,d
  yield 5,dict(statistics=[[r.randrange(-3,4) for i in range(3)] for j in range(5)],observed=r.randrange(5))
  d=fixture()[6];[x.update(mass=q(r.randrange(5),4)) for x in d["intersections"]];r.shuffle(d["intersections"]);yield 6,d
  d=fixture()[7];d["masses"]=[q(r.randrange(5),10) for _ in range(3)];yield 7,d
  yield 8,dict(initial=[r.randrange(1,4),r.randrange(1,4)],success_probabilities=[q(r.randrange(3),2),q(r.randrange(3),2)],steps=r.randrange(5))
  d=fixture()[9];d["probabilities"]=[q(r.randrange(3),2),q(r.randrange(3),2)];d["stages"][0]["thresholds"]=[r.randrange(2),r.randrange(2)];yield 9,d
  d=fixture()[10];[x.update(cost=r.randrange(4),row=[r.randrange(-1,2) for j in range(3)]) for x in d["candidates"]];yield 10,d
 yield 2,dict(observations=[[[0,0],[0,0]],[[0,0],[0,0]]])
 yield 3,dict(treatments=2,blocks=[[0],[1]],contrasts=[[1,-1],[0,0]])
 yield 7,dict(masses=[q(0),q(0)],alpha=[q(1,2),q(1,2)],transitions=[[q(0),q(1)],[q(1),q(0)]])
 yield 9,dict(probabilities=[q(0),q(0)],stages=[dict(draws=[1,1],thresholds=[1,1])])
def refusals():
 for i,d in enumerate(fixture()):
  d[next(iter(d))]=False;yield i,d,"Invalid"
 d=fixture()[4];d["assignments"][1]=d["assignments"][0];yield 4,d,"Invalid"
 d=fixture()[4];d["covariates"]=[[1]]*4;yield 4,d,"Invalid"
 d=fixture()[6];d["intersections"][1]=d["intersections"][0];yield 6,d,"Invalid"
 d=fixture()[7];d["transitions"][0][0]=q(1);yield 7,d,"Invalid"
 d=fixture()[8];d["success_probabilities"][0]=q(2);yield 8,d,"Invalid"
 d=fixture()[0];d["treatments"]=9;yield 0,d,"Limit"
 d=fixture()[8];d["steps"]=17;yield 8,d,"Limit"
 d=fixture()[10];d["candidates"]*=5;yield 10,d,"Limit"
def examples():
 inputs={};ports={};steps=[];out={};source="loom 1;\nformula experiment_wave134;\n"
 for (name,op,ps,_),d,f in zip(OPS,fixture(),REF):
  for k,t in ps.items():key=name+"_"+k;inputs[key]=d[k];ports[key]=t;source+=f"input {key}: {t};\n"
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+name+"_"+k) for k in ps}}));out[name]=f(d)
 for name,op,ps,_ in OPS:source+=f"let {name} = {op}@1.0.0("+", ".join(k+"=$inputs."+name+"_"+k for k in ps)+");\n"
 for name,*_ in OPS:source+=f"output {name} = $steps.{name};\n"
 return inputs,dict(schema=1,name="experiment_wave134",inputs=ports,steps=steps,outputs={name:dict(ref="steps."+name) for name,*_ in OPS}),source,out
def main():
 inputs,formula,source,out=examples()
 if sys.argv[1:]==["--write-fixtures"]:
  for k,v in (("input.json",inputs),("formula.json",formula),("expected.json",out)):(P/k).write_text(json.dumps(v,indent=2)+"\n")
  (P/"formula.loom").write_text(source);return
 exact(inputs,json.loads((P/"input.json").read_text()));exact(formula,json.loads((P/"formula.json").read_text()));exact(out,json.loads((P/"expected.json").read_text()));assert source==(P/"formula.loom").read_text()
 tests=[(i,d,REF[i](d)) for i,d in cases()];assert len(tests)==114
 # Exhaustive declared tiny subset augmentation witness and urn total probability.
 for bits in itertools.product(range(2),repeat=4):
  d=dict(existing=[[1,0]],candidates=[dict(row=[bits[0],bits[1]],cost=1),dict(row=[bits[2],bits[3]],cost=2)],contrasts=[[0,1]])
  augmentation=augment(d);assert augmentation["found"]==bool(bits[1] or bits[3])
 for p in itertools.product(range(3),repeat=2):
  for n in range(4):assert urn(dict(initial=[1,1],success_probabilities=[q(p[0],2),q(p[1],2)],steps=n))["total_mass"]=="1"
 print(f"oracle-only {len(tests)} finite positives + bundle +16 augmentation and36 urn mass checks; native {len(tests)}/{len(list(refusals()))} planned")
 if sys.argv[1:]==["--oracle-only"]:return
 if len(sys.argv)!=2:raise SystemExit("provide exact native binary")
 exe=str(Path(sys.argv[1]).resolve(strict=True))
 def call(*args):return subprocess.run([exe,*map(str,args)],capture_output=True,timeout=60)
 a=call("run-text",P/"formula.loom","--input",P/"input.json");b=call("run",P/"formula.json","--input",P/"input.json")
 assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout;exact(json.loads(a.stdout),out)
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);i=p/"input.json";j=p/"formula.json";l=p/"formula.loom"
  for ix,d,w,bad in [(x,y,z,False) for x,y,z in tests]+[(x,y,None,True) for x,y,_ in refusals()]:
   name,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name="experiment134_"+name,inputs=ports,steps=[dict(id="result",use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.result")))))
   l.write_text("loom 1; formula experiment134_"+name+"; "+"".join("input "+k+": "+v+"; " for k,v in ports.items())+"let result = "+op+"@1.0.0("+", ".join(k+"=$inputs."+k for k in ports)+"); output result=$steps.result;\n");i.write_text(json.dumps(d))
   a=call("run-text",l,"--input",i);b=call("run",j,"--input",i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print("native dual DSL PASS")
if __name__=="__main__":main()
