"""Independent finite observational model references, synthetic inputs only."""
import itertools,json,sys,tempfile,subprocess,random,math
from fractions import Fraction as F
from pathlib import Path
P=Path(__file__).parent
OPS=[
("manski","metrics.bounded_outcome_manski_ate_bounds_int",dict(rows="records",lower="int64",upper="int64"),"o127Manski"),
("lee","metrics.lee_monotone_selection_trim_bounds_int",dict(treated_selected="array",control_selected="array",treated_total="int64",control_total="int64"),"o127Lee"),
("iv","causal.binary_iv_response_type_ate_bounds_int",dict(table="array"),"o127IV"),
("monotone","causal.monotone_binary_iv_principal_strata_int",dict(table="array"),"o127Monotone"),
("mediation","causal.declared_mediation_g_formula_contrasts_int",dict(mediator_control="array",mediator_treated="array",outcome_control="array",outcome_treated="array",scale="int64"),"o127Mediation"),
("did","metrics.staggered_group_time_did_not_yet_controls_int",dict(units="records"),"o127DID"),
("balance","metrics.supplied_propensity_overlap_balance_int",dict(rows="records",scale="int64"),"o127Balance"),
("benefit","metrics.binary_potential_outcome_benefit_harm_bounds_int",dict(control_probability="int64",treated_probability="int64",scale="int64"),"o127Benefit"),
("ar","metrics.finite_anderson_rubin_assignment_inversion_int",dict(outcomes="array",received="array",observed="array",assignments="array",effects="array",alpha_numerator="int64",alpha_denominator="int64"),"o127AR"),
("placebo","metrics.supplied_placebo_pre_post_squared_error_rank_int",dict(units="records",target="int64"),"o127Placebo"),
("bias","metrics.additive_binary_confounding_bias_interval_int",dict(observed_difference="int64",treated_prevalence="array",control_prevalence="array",confounder_effect="array",scale="int64"),"o127Bias")]
def exact(a,b):
 assert type(a) is type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:exact(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):exact(x,y)
 else:assert a==b,(a,b)
def wire(a):return None if a is None else str(a)
def manski(d):
 lo,hi=d["lower"],d["upper"];a=d["rows"];vs=[]
 for x in a:
  y=x["outcome"];t=x["treated"];pairs=[(u,v) for u,v in itertools.product((lo,hi) if t or y is None else (y,),(lo,hi) if not t or y is None else (y,))]
  vs.append([v-u for u,v in pairs])
 return dict(lower=str(F(sum(min(x) for x in vs),len(a))),upper=str(F(sum(max(x) for x in vs),len(a))),observed_outcomes=sum(x["outcome"] is not None for x in a),units=len(a))
def lee(d):
 a=d["treated_selected"];b=d["control_selected"];keep=F(d["treated_total"]*len(b),d["control_total"]);c=F(sum(b),len(b))
 # Expand rational retained mass into equal denominator subunits; independent discrete trim.
 v=sorted(a*keep.denominator);n=keep.numerator;low=F(sum(v[:n]),n);high=F(sum(v[-n:]),n)
 return dict(retained_treated_mass=str(keep),control_mean=str(c),lower=str(low-c),upper=str(high-c))
TYPES=list(itertools.product((0,1),repeat=4))
def composition(n,k):
 if k==1:yield (n,);return
 for x in range(n+1):
  for a in composition(n-x,k-1):yield (x,)+a
def iv_options(table,monotone=False):
 n=[sum(x) for x in table];D=math.lcm(*n);assert D<=6,"oracle small equal mass fixture only"
 wanted=[[v*D//N for v in row] for row,N in zip(table,n)]
 options=[]
 for mass in composition(D,16):
  if monotone and any(m and d0>d1 for m,(d0,d1,y0,y1) in zip(mass,TYPES)):continue
  t=[[0]*4 for z in range(2)]
  for m,(d0,d1,y0,y1) in zip(mass,TYPES):
   for z,d in enumerate((d0,d1)):t[z][2*d+(y0,y1)[d]]+=m
  if t==wanted:options.append((sum(m*(y1-y0) for m,(d0,d1,y0,y1) in zip(mass,TYPES)),mass))
 return D,options
def iv(d):
 D,o=iv_options(d["table"])
 if not o:return dict(feasible=False,lower=None,upper=None,lower_weights=None,upper_weights=None)
 lo,a=min(o);hi,b=min(o,key=lambda x:(-x[0],x[1]))
 return dict(feasible=True,lower=str(F(lo,D)),upper=str(F(hi,D)),lower_weights=[str(F(v,D)) for v in a],upper_weights=[str(F(v,D)) for v in b])
def monotone(d):
 D,o=iv_options(d["table"],True)
 if not o:return dict(feasible=False,always=None,never=None,complier=None,late=None)
 _,mass=o[0];always=sum(v for v,(a,b,c,e) in zip(mass,TYPES) if a==b==1);never=sum(v for v,(a,b,c,e) in zip(mass,TYPES) if a==b==0);complier=D-always-never
 late=F(sum(v*(e-c) for v,(a,b,c,e) in zip(mass,TYPES) if a==0 and b==1),complier) if complier else None
 return dict(feasible=True,always=str(F(always,D)),never=str(F(never,D)),complier=str(F(complier,D)),late=wire(late))
def mediation(d):
 s=d["scale"];mu=lambda a,b:sum(F(x,s)*y for x,y in zip(a,b));a=mu(d["mediator_control"],d["outcome_control"]);b=mu(d["mediator_control"],d["outcome_treated"]);c=mu(d["mediator_treated"],d["outcome_treated"])
 return dict(y00=str(a),y10=str(b),y11=str(c),direct=str(b-a),indirect=str(c-b),total=str(c-a))
def did(d):
 u=d["units"];T=len(u[0]["outcomes"]);gs=sorted({x["adopt"] for x in u if x["adopt"] is not None});out=[]
 for g in gs:
  for t in range(g,T):
   tr=[];co=[]
   for x in u:
    a,b=x["outcomes"][g-1],x["outcomes"][t]
    if a is None or b is None:continue
    if x["adopt"]==g:tr.append(b-a)
    elif x["adopt"] is None or x["adopt"]>t:co.append(b-a)
   a=F(sum(tr),len(tr)) if tr else None;b=F(sum(co),len(co)) if co else None
   out.append(dict(group=g,time=t,treated_count=len(tr),control_count=len(co),treated_change=wire(a),control_change=wire(b),contrast=wire(a-b if a is not None and b is not None else None)))
 return dict(rows=out)
def balance(d):
 a=d["rows"];s=d["scale"];dim=len(a[0]["covariates"]);groups=[];vals=[]
 for t in (0,1):
  rows=[x for x in a if x["treated"]==t];w=[F(s-x["propensity"] if t else x["propensity"],s) for x in rows];z=sum(w);m=[sum(v*x["covariates"][j] for v,x in zip(w,rows))/z if z else None for j in range(dim)];vals.append(m);groups.append(dict(treated=t,weight_sum=str(z),ess=str(z*z/sum(v*v for v in w)) if z else None,means=list(map(wire,m))))
 return dict(groups=groups,treated_minus_control=[wire(a-b if a is not None and b is not None else None) for a,b in zip(vals[1],vals[0])])
def benefit(d):
 a,b,s=d["control_probability"],d["treated_probability"],d["scale"]
 # Enumerate all integer joint-cell tables with supplied marginal counts.
 cells=[(b-k,a-k,k) for k in range(max(0,a+b-s),min(a,b)+1)]
 bounds=lambda j:dict(lower=str(F(min(x[j] for x in cells),s)),upper=str(F(max(x[j] for x in cells),s)))
 return dict(benefit=bounds(0),harm=bounds(1),both_success=bounds(2))
def ar(d):
 out=[];accepted=[];a=d["assignments"];alpha=F(d["alpha_numerator"],d["alpha_denominator"])
 for tau in d["effects"]:
  y=[x-tau*z for x,z in zip(d["outcomes"],d["received"])]
  def stat(z):
   u=[x for x,t in zip(y,z) if t];v=[x for x,t in zip(y,z) if not t];return abs(F(sum(u),len(u))-F(sum(v),len(v)))
  obs=stat(d["observed"]);n=sum(stat(z)>=obs for z in a);m=F(n,len(a));ok=m>=alpha
  out.append(dict(effect=tau,observed_absolute=str(obs),extreme=n,mass=str(m),accepted=ok))
  if ok:accepted.append(tau)
 return dict(assignments=len(a),rows=out,accepted_effects=accepted)
def placebo(d):
 vals=[]
 for x in d["units"]:
  a=F(sum(v*v for v in x["pre_errors"]),len(x["pre_errors"]));b=F(sum(v*v for v in x["post_errors"]),len(x["post_errors"]));vals.append(b/a if a else None)
 v=vals[d["target"]];eligible=sum(x is not None for x in vals)
 if v is None:return dict(ratios=list(map(wire,vals)),eligible=eligible,greater=None,equal=None,upper_rank_fraction=None)
 g=sum(x is not None and x>v for x in vals);e=vals.count(v);return dict(ratios=list(map(wire,vals)),eligible=eligible,greater=g,equal=e,upper_rank_fraction=str(F(g+e,eligible)))
def bias(d):
 corners=[F(a-b,d["scale"])*c for a,b,c in itertools.product(d["treated_prevalence"],d["control_prevalence"],d["confounder_effect"])];lo,hi=min(corners),max(corners);x=d["observed_difference"];return dict(bias_lower=str(lo),bias_upper=str(hi),adjusted_lower=str(x-hi),adjusted_upper=str(x-lo))
REF=[manski,lee,iv,monotone,mediation,did,balance,benefit,ar,placebo,bias]
def fixture():
 assign=[list(x) for x in itertools.product((0,1),repeat=4) if sum(x)==2]
 return [
 dict(rows=[dict(treated=1,outcome=7),dict(treated=0,outcome=3),dict(treated=1,outcome=None)],lower=0,upper=10),
 dict(treated_selected=[1,4,8],control_selected=[2,5],treated_total=4,control_total=3),
 dict(table=[[2,1,0,1],[1,0,1,2]]),dict(table=[[2,1,0,1],[1,0,1,2]]),
 dict(mediator_control=[3,1],mediator_treated=[1,3],outcome_control=[2,4],outcome_treated=[4,8],scale=4),
 dict(units=[dict(adopt=1,outcomes=[1,3,4,5]),dict(adopt=2,outcomes=[2,3,6,7]),dict(adopt=None,outcomes=[0,1,2,None])]),
 dict(rows=[dict(treated=0,propensity=1,covariates=[1,2]),dict(treated=1,propensity=2,covariates=[3,5]),dict(treated=0,propensity=3,covariates=[2,4])],scale=4),
 dict(control_probability=2,treated_probability=3,scale=5),
 dict(outcomes=[1,3,6,8],received=[0,1,0,1],observed=[0,0,1,1],assignments=assign,effects=[-1,0,1,2],alpha_numerator=1,alpha_denominator=3),
 dict(units=[dict(pre_errors=[1,2],post_errors=[2,3]),dict(pre_errors=[1,1],post_errors=[3,3]),dict(pre_errors=[0,0],post_errors=[1,2])],target=0),
 dict(observed_difference=5,treated_prevalence=[1,3],control_prevalence=[2,4],confounder_effect=[-2,6],scale=5)]
def cases():
 for i,d in enumerate(fixture()):yield i,d
 r=random.Random(127)
 for _ in range(9):
  yield 0,dict(rows=[dict(treated=r.randrange(2),outcome=r.choice([None,0,1,2,3])) for j in range(4)],lower=0,upper=3)
  yield 1,dict(treated_selected=[r.randrange(-4,5) for j in range(3)],control_selected=[r.randrange(-4,5) for j in range(2)],treated_total=4,control_total=4)
  table=[]
  for z in range(2):
   row=[0]*4
   for j in range(3):row[r.randrange(4)]+=1
   table.append(row)
  yield 2,dict(table=table);yield 3,dict(table=table)
  a,b=r.randrange(5),r.randrange(5)
  yield 4,dict(mediator_control=[a,4-a],mediator_treated=[b,4-b],outcome_control=[r.randrange(-4,5) for j in range(2)],outcome_treated=[r.randrange(-4,5) for j in range(2)],scale=4)
  yield 5,dict(units=[dict(adopt=g,outcomes=[r.choice([None,0,1,2]) for j in range(4)]) for g in [1,2,None,3]])
  yield 6,dict(rows=[dict(treated=r.randrange(2),propensity=r.randrange(5),covariates=[r.randrange(-4,5),r.randrange(-4,5)]) for j in range(5)],scale=4)
  yield 7,dict(control_probability=r.randrange(6),treated_probability=r.randrange(6),scale=5)
  d=fixture()[8];d["outcomes"]=[r.randrange(-5,6) for j in range(4)];d["received"]=[r.randrange(2) for j in range(4)];yield 8,d
  yield 9,dict(units=[dict(pre_errors=[r.randrange(-2,3) for j in range(2)],post_errors=[r.randrange(-2,3) for j in range(3)]) for k in range(3)],target=r.randrange(3))
  yield 10,dict(observed_difference=r.randrange(-4,5),treated_prevalence=sorted([r.randrange(6),r.randrange(6)]),control_prevalence=sorted([r.randrange(6),r.randrange(6)]),confounder_effect=sorted([r.randrange(-4,5),r.randrange(-4,5)]),scale=5)
 yield 2,dict(table=[[1,0,0,0],[0,1,0,0]])
 yield 3,dict(table=[[1,0,0,1],[1,0,0,1]])
 yield 1,dict(treated_selected=[1,4],control_selected=[3],treated_total=3,control_total=2)
def refusals():
 for i,d in enumerate(fixture()):
  q=json.loads(json.dumps(d));q[next(iter(q))]=False;yield i,q
 yield 1,dict(treated_selected=[1],control_selected=[1,2],treated_total=3,control_total=2)
 yield 2,dict(table=[[0,0,0,0],[1,0,0,0]])
 yield 8,dict(outcomes=[1,2],received=[0,1],observed=[0,1],assignments=[[1,0]],effects=[0],alpha_numerator=1,alpha_denominator=2)
 yield 10,dict(observed_difference=1,treated_prevalence=[2,1],control_prevalence=[0,1],confounder_effect=[0,1],scale=2)
 yield 2,dict(table=[[1000001,0,0,0],[1,0,0,0]])
 yield 7,dict(control_probability=1,treated_probability=1,scale=1000001)
 yield 8,dict(outcomes=[1,2],received=[0,1],observed=[0,1],assignments=[[0,1]],effects=list(range(33)),alpha_numerator=1,alpha_denominator=2)
def examples():
 inputs={};ports={};steps=[];out={};source="loom 1;\nformula observational_wave127;\n"
 for (name,op,ps,_),d,f in zip(OPS,fixture(),REF):
  for k,t in ps.items():key=name+"_"+k;inputs[key]=d[k];ports[key]=t;source+=f"input {key}: {t};\n"
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+name+"_"+k) for k in ps}}));out[name]=f(d)
 for name,op,ps,_ in OPS:source+=f"let {name} = {op}@1.0.0("+", ".join(k+"=$inputs."+name+"_"+k for k in ps)+");\n"
 for name,*_ in OPS:source+=f"output {name} = $steps.{name};\n"
 return inputs,dict(schema=1,name="observational_wave127",inputs=ports,steps=steps,outputs={name:dict(ref="steps."+name) for name,*_ in OPS}),source,out
def main():
 inputs,formula,source,out=examples()
 if sys.argv[1:]==["--write-fixtures"]:
  for k,v in (("input.json",inputs),("formula.json",formula),("expected.json",out)):(P/k).write_text(json.dumps(v,indent=2)+"\n")
  (P/"formula.loom").write_text(source);return
 exact(inputs,json.loads((P/"input.json").read_text()));exact(formula,json.loads((P/"formula.json").read_text()));exact(out,json.loads((P/"expected.json").read_text()));assert source==(P/"formula.loom").read_text()
 tests=[(i,d,REF[i](d)) for i,d in cases()];assert len(tests)==113
 # Exhaustive 2-unit marginals; monotone model implies nonmonotone feasibility.
 for a,b in itertools.product(composition(2,4),repeat=2):
  d=dict(table=[list(a),list(b)]);m=monotone(d);u=iv(d);assert not m["feasible"] or u["feasible"]
 print(f"oracle-only {len(tests)} finite positives + bundle +100 exhaustive IV table pairs; native {len(tests)}/{len(list(refusals()))} planned")
 if sys.argv[1:]==["--oracle-only"]:return
 if len(sys.argv)!=2:raise SystemExit("provide exact native binary")
 exe=str(Path(sys.argv[1]).resolve(strict=True))
 def call(*args):return subprocess.run([exe,*map(str,args)],capture_output=True,timeout=60)
 a=call("run-text",P/"formula.loom","--input",P/"input.json");b=call("run",P/"formula.json","--input",P/"input.json")
 assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout;exact(json.loads(a.stdout),out)
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);i=p/"input.json";j=p/"formula.json";l=p/"formula.loom"
  for ix,d,w,bad in [(x,y,z,False) for x,y,z in tests]+[(x,y,None,True) for x,y in refusals()]:
   name,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name="observational127_"+name,inputs=ports,steps=[dict(id="result",use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.result")))))
   l.write_text("loom 1; formula observational127_"+name+"; "+"".join("input "+k+": "+v+"; " for k,v in ports.items())+"let result = "+op+"@1.0.0("+", ".join(k+"=$inputs."+k for k in ports)+"); output result=$steps.result;\n");i.write_text(json.dumps(d))
   a=call("run-text",l,"--input",i);b=call("run",j,"--input",i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print("native dual DSL PASS")
if __name__=="__main__":main()
