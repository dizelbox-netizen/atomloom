"""Independent finite optimization/certificate oracles; synthetic values only."""
import itertools,json,sys,tempfile,subprocess,random,math
from fractions import Fraction as F
from pathlib import Path
P=Path(__file__).parent
OPS=[
("ilp","optimization.bounded_integer_linear_program_int",dict(lower="array",upper="array",constraints="records",objective="array"),"o137ILP"),
("frontier","optimization.bounded_integer_biobjective_nondominated_witnesses_int",dict(lower="array",upper="array",constraints="records",objectives="array"),"o137Bi"),
("iis","optimization.enumerate_minimal_integer_infeasible_constraint_subsets_int",dict(lower="array",upper="array",constraints="records"),"o137IIS"),
("farkas","optimization.audit_rational_farkas_infeasibility_certificate_int",dict(constraints="records",multipliers="array"),"o137Farkas"),
("dual","optimization.audit_bounded_linear_primal_dual_optimality_certificate_int",dict(lower="array",upper="array",constraints="records",objective="array",point="array",row_dual="array",lower_dual="array",upper_dual="array"),"o137Dual"),
("tu","math.audit_total_unimodularity_minor_witness_int",dict(matrix="array"),"o137TU"),
("circulation","optimization.minimum_cost_lower_bounded_directed_circulation_int",dict(balances="array",arcs="records"),"o137Circulate"),
("hoffman","graph.maximum_hoffman_circulation_cut_deficit_int",dict(balances="array",arcs="records"),"o137Hoffman"),
("assignment","optimization.minimum_cost_generalized_assignment_resource_capacities_int",dict(capacities="array",choices="array"),"o137Assign"),
("recourse","optimization.minimum_cost_two_stage_finite_scenario_integer_recourse_int",dict(plans="records",scenarios="records"),"o137Recourse"),
("cover","optimization.maximum_violated_binary_knapsack_cover_cut_int",dict(weights="array",capacity="int64",point="array"),"o137Cover")]
def exact(a,b):
 assert type(a) is type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:exact(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):exact(x,y)
 else:assert a==b,(a,b)
def Q(a,b=1):return dict(numerator=a,denominator=b)
def f(x):return F(x["numerator"],x["denominator"])
def wire(a):return list(map(str,a))
def dot(x,y):return sum(a*b for a,b in zip(x,y))
def C(a,b):return dict(coefficients=a,rhs=b)
def box(d):return itertools.product(*(range(a,b+1) for a,b in zip(d["lower"],d["upper"])))
def feasible(x,cs):return all(dot(x,r["coefficients"])<=r["rhs"] for r in cs)
def ilp(d):
 a=sorted((dot(x,d["objective"]),x) for x in box(d) if feasible(x,d["constraints"]))
 if not a:return dict(found=False,minimum=None,point=None,feasible_count=0)
 v,x=a[0];return dict(found=True,minimum=v,point=list(x),feasible_count=len(a))
def frontier(d):
 a={}
 for x in box(d):
  if feasible(x,d["constraints"]):
   y=tuple(dot(x,p) for p in d["objectives"]);a[y]=min(a.get(y,x),x)
 return dict(found=bool(a),frontier=[dict(objectives=list(y),point=list(a[y])) for y in sorted(a) if not any(z!=y and all(v<=w for v,w in zip(z,y)) for z in a)])
def iis(d):
 c=d["constraints"];bad=[];xs=list(box(d))
 for mask in range(1,1<<len(c)):
  ids=[i for i in range(len(c)) if mask&(1<<i)]
  if any(feasible(x,[c[i] for i in ids]) for x in xs):continue
  if all(any(feasible(x,[c[i] for i in ids if i!=j]) for x in xs) for j in ids):bad.append(ids)
 return dict(full_feasible=any(feasible(x,c) for x in xs),minimal_infeasible_subsets=bad)
def farkas(d):
 c=d["constraints"];m=list(map(f,d["multipliers"]));a=[dot(col,m) for col in zip(*(r["coefficients"] for r in c))];b=dot([r["rhs"] for r in c],m)
 return dict(valid=not any(a) and b<0,lambda_a=wire(a),lambda_b=str(b))
def dual(d):
 x=list(map(f,d["point"]));y=list(map(f,d["row_dual"]));mu=list(map(f,d["lower_dual"]));nu=list(map(f,d["upper_dual"]));a=d["constraints"];c=d["objective"];lo=d["lower"];hi=d["upper"]
 rs=[r["rhs"]-dot(r["coefficients"],x) for r in a];ls=[v-l for v,l in zip(x,lo)];us=[u-v for u,v in zip(hi,x)]
 st=[v+sum(y[i]*r["coefficients"][j] for i,r in enumerate(a))-mu[j]+nu[j] for j,v in enumerate(c)]
 primal=all(v>=0 for v in rs+ls+us);dfeas=not any(st);comp=not any(v*w for v,w in zip(y+mu+nu,rs+ls+us));val=dot(c,x);bound=dot(mu,lo)-dot(nu,hi)-dot(y,[r["rhs"] for r in a]);gap=val-bound
 return dict(valid=primal and dfeas and comp and gap==0,primal_feasible=primal,dual_feasible=dfeas,complementary=comp,row_slack=wire(rs),lower_slack=wire(ls),upper_slack=wire(us),stationarity=wire(st),primal_objective=str(val),dual_bound=str(bound) if dfeas else None,algebraic_candidate_bound=str(bound),algebraic_gap=str(gap))
def det(m):
 return sum((-1)**sum(p[i]>p[j] for i in range(len(p)) for j in range(i+1,len(p)))*math.prod(m[i][j] for i,j in enumerate(p)) for p in itertools.permutations(range(len(m))))
def tu(d):
 a=d["matrix"];tested=0
 def comb(n,k):return sorted(itertools.combinations(range(n),k),key=lambda x:sum(1<<i for i in x))
 for k in range(1,min(len(a),len(a[0]))+1):
  for r in comb(len(a),k):
   for c in comb(len(a[0]),k):
    z=det([[a[i][j] for j in c] for i in r]);tested+=1
    if abs(z)>1:return dict(totally_unimodular=False,tested_minors=tested,witness=dict(rows=list(r),columns=list(c),determinant=str(z)))
 return dict(totally_unimodular=True,tested_minors=tested,witness=None)
def arc(i,j,lo,hi,co=None):
 a=dict(from_=i,to=j,lower=lo,upper=hi);a["from"]=a.pop("from_")
 if co is not None:a["cost"]=co
 return a
def circulation(d):
 b=d["balances"];arcs=d["arcs"];a=[]
 for x in itertools.product(*(range(r["lower"],r["upper"]+1) for r in arcs)):
  bal=[sum(v for r,v in zip(arcs,x) if r["from"]==i)-sum(v for r,v in zip(arcs,x) if r["to"]==i) for i in range(len(b))]
  if bal==b:a.append((dot(x,[r["cost"] for r in arcs]),x))
 if not a:return dict(found=False,cost=None,flows=None)
 co,x=min(a);return dict(found=True,cost=co,flows=list(x))
def hoffman(d):
 b=d["balances"];a=d["arcs"];values=[]
 for mask in range(1<<len(b)):
  s=[i for i in range(len(b)) if mask&(1<<i)]
  w=sum(b[i] for i in s);u=sum(r["upper"] for r in a if r["from"] in s and r["to"] not in s);l=sum(r["lower"] for r in a if r["from"] not in s and r["to"] in s)
  values.append((w-u+l,mask,s,w,u,l))
 v,_,ids,b,u,l=min(values,key=lambda x:(-x[0],x[1]))
 return dict(feasible_cut_conditions=v==0,maximum_deficit=v,subset=ids,balance_sum=b,outgoing_upper=u,incoming_lower=l)
def choice(use,cost):return dict(resource=use,cost=cost)
def assignment(d):
 cp=d["capacities"];ch=d["choices"];a=[]
 for path in itertools.product(*([j for j,v in enumerate(row) if v is not None] for row in ch)):
  used=[sum(ch[i][j]["resource"] for i,k in enumerate(path) if k==j) for j in range(len(cp))]
  if all(a<=b for a,b in zip(used,cp)):a.append((sum(ch[i][j]["cost"] for i,j in enumerate(path)),path,used))
 if not a:return dict(found=False,cost=None,assignment=None,resource_used=None)
 v,w,u=min(a);return dict(found=True,cost=v,assignment=list(w),resource_used=u)
def recourse(d):
 opts=[];evidence=[]
 for i,p in enumerate(d["plans"]):
  a=[]
  for s in d["scenarios"]:
   a.append([(x["cost"],j) for j,x in enumerate(s["options"]) if all(a<=b for a,b in zip(x["required"],p["capacity"]))])
  combos=[(sum(f(s["probability"])*x[0] for s,x in zip(d["scenarios"],combo))+p["cost"],tuple(x[1] for x in combo)) for combo in itertools.product(*a)]
  if combos:
   c,w=min(combos);opts.append((c,i,w));evidence.append(dict(plan=i,feasible=True,expected_total_cost=str(c),recourse=list(w)))
  else:evidence.append(dict(plan=i,feasible=False,expected_total_cost=None,recourse=[min(x)[1] if x else None for x in a]))
 if not opts:return dict(found=False,plan=None,minimum_expected_cost=None,recourse=None,plans=evidence)
 c,i,w=min(opts);return dict(found=True,plan=i,minimum_expected_cost=str(c),recourse=list(w),plans=evidence)
def cover(d):
 w=d["weights"];x=list(map(f,d["point"]));cap=d["capacity"];a=[]
 for k in range(1,len(w)+1):
  for ids in itertools.combinations(range(len(w)),k):
   load=sum(w[i] for i in ids)
   if load<=cap or any(load-w[i]>cap for i in ids):continue
   v=sum(x[i] for i in ids)-(k-1)
   if v>0:a.append((v,sum(1<<i for i in ids),ids,load))
 if not a:return dict(found=False,violation="0",cover=[],rhs=None,cover_weight=None,fractional_load=str(dot(w,x)))
 v,_,ids,weight=min(a,key=lambda x:(-x[0],x[1]));return dict(found=True,violation=str(v),cover=list(ids),rhs=len(ids)-1,cover_weight=weight,fractional_load=str(dot(w,x)))
REF=[ilp,frontier,iis,farkas,dual,tu,circulation,hoffman,assignment,recourse,cover]
def fixture():
 a=[arc(0,1,1,3,2),arc(1,2,0,3,-4),arc(2,0,0,3,1),arc(0,0,0,2,-1)]
 return [dict(lower=[0,0],upper=[3,3],constraints=[C([1,2],4),C([-1,-1],-2)],objective=[-2,1]),
 dict(lower=[0,0],upper=[3,3],constraints=[C([1,1],3)],objectives=[[-1,0],[0,-1]]),
 dict(lower=[0,0],upper=[2,2],constraints=[C([1,0],0),C([-1,0],-1),C([0,1],0),C([0,-1],-1)]),
 dict(constraints=[C([1],0),C([-1],-1)],multipliers=[Q(1),Q(1)]),
 dict(lower=[0,0],upper=[4,4],constraints=[C([-1,-1],-2)],objective=[1,2],point=[Q(2),Q(0)],row_dual=[Q(1)],lower_dual=[Q(0),Q(1)],upper_dual=[Q(0),Q(0)]),
 dict(matrix=[[1,1],[1,-1]]),
 dict(balances=[1,0,-1],arcs=a),
 dict(balances=[1,0,-1],arcs=[{k:v for k,v in r.items() if k!="cost"} for r in a]),
 dict(capacities=[3,4],choices=[[choice(2,1),choice(2,3)],[choice(2,-1),choice(1,2)],[None,choice(2,1)]]),
 dict(plans=[dict(capacity=[1,1],cost=1),dict(capacity=[2,1],cost=3),dict(capacity=[2,2],cost=4)],scenarios=[dict(probability=Q(1,3),options=[dict(required=[1,1],cost=8),dict(required=[2,1],cost=2)]),dict(probability=Q(2,3),options=[dict(required=[1,2],cost=8),dict(required=[2,2],cost=0)])]),
 dict(weights=[2,2,3],capacity=3,point=[Q(3,4),Q(3,4),Q(0)])]
def assignment_product_regression():
 return dict(capacities=[0]*8,choices=[[choice(0,0) for _ in range(8)] for _ in range(6)]+[[None]*8])
def cases():
 for i,d in enumerate(fixture()):yield i,d
 r=random.Random(137)
 for _ in range(9):
  d=fixture()[0];d["objective"]=[r.randrange(-3,4) for i in range(2)];d["constraints"][0]["rhs"]=r.randrange(1,7);yield 0,d
  d=fixture()[1];d["objectives"]=[[r.randrange(-3,4) for i in range(2)] for j in range(2)];yield 1,d
  yield 2,dict(lower=[0,0],upper=[2,2],constraints=[C([r.randrange(-2,3) for i in range(2)],r.randrange(-2,3)) for j in range(4)])
  d=fixture()[3];d["multipliers"]=[Q(r.randrange(4),2),Q(r.randrange(4),2)];yield 3,d
  d=fixture()[4];d["point"]=[Q(r.randrange(5)),Q(r.randrange(5))];d["row_dual"]=[Q(r.randrange(3))];yield 4,d
  yield 5,dict(matrix=[[r.randrange(-1,2) for i in range(3)] for j in range(3)])
  d=fixture()[6];d["arcs"][0]["lower"]=r.randrange(3);d["arcs"][1]["cost"]=r.randrange(-4,5);d["balances"]=[r.randrange(-2,3),0,0];d["balances"][2]=-d["balances"][0];yield 6,d
  yield 7,dict(balances=d["balances"],arcs=[{k:v for k,v in a.items() if k!="cost"} for a in d["arcs"]])
  d=fixture()[8];d["capacities"]=[r.randrange(5),r.randrange(5)];yield 8,d
  d=fixture()[9];d["plans"][2]["cost"]=r.randrange(-5,8);yield 9,d
  weights=[r.randrange(1,5) for i in range(4)];x=[Q(r.randrange(5),4) for i in weights];load=dot(weights,list(map(f,x)));yield 10,dict(weights=weights,capacity=math.ceil(load),point=x)
 yield 6,dict(balances=[0],arcs=[])
 yield 7,dict(balances=[1,-1],arcs=[])
 yield 5,dict(matrix=[[0,1,-1],[-1,0,1],[1,-1,0]])
 yield 10,dict(weights=[2,3,4],capacity=0,point=[Q(0)]*3)
 yield 8,assignment_product_regression()
def refusals():
 for i,d in enumerate(fixture()):d[next(iter(d))]=False;yield i,d,"Invalid"
 d=fixture()[0];d["upper"]=[-1,3];yield 0,d,"Invalid"
 d=fixture()[0];d["upper"]=[1000000,1000000];yield 0,d,"Limit"
 d=fixture()[3];d["multipliers"][0]=Q(-1);yield 3,d,"Invalid"
 d=fixture()[4];d["point"][0]=Q(1,0);yield 4,d,"Invalid"
 d=fixture()[5];d["matrix"]=[[1]*7];yield 5,d,"Limit"
 d=fixture()[6];d["balances"]=[0,0,1];yield 6,d,"Invalid"
 d=fixture()[7];d["arcs"][0]["upper"]=0;yield 7,d,"Invalid"
 d=fixture()[9];d["scenarios"][0]["probability"]=Q(1,2);yield 9,d,"Invalid"
 d=fixture()[10];d["point"][0]=Q(1);yield 10,d,"Invalid"
 d=assignment_product_regression();d["choices"][-1][0]=False;yield 8,d,"Invalid"
 d=assignment_product_regression();d["choices"].pop();yield 8,d,"Limit"
def examples():
 inputs={};ports={};steps=[];out={};source="loom 1;\nformula optcert_wave137;\n"
 for (name,op,ps,_),d,f in zip(OPS,fixture(),REF):
  for k,t in ps.items():key=name+"_"+k;inputs[key]=d[k];ports[key]=t;source+=f"input {key}: {t};\n"
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+name+"_"+k) for k in ps}}));out[name]=f(d)
 for name,op,ps,_ in OPS:source+=f"let {name} = {op}@1.0.0("+", ".join(k+"=$inputs."+name+"_"+k for k in ps)+");\n"
 for name,*_ in OPS:source+=f"output {name} = $steps.{name};\n"
 return inputs,dict(schema=1,name="optcert_wave137",inputs=ports,steps=steps,outputs={name:dict(ref="steps."+name) for name,*_ in OPS}),source,out
def main():
 inputs,formula,source,out=examples()
 if sys.argv[1:]==["--write-fixtures"]:
  for k,v in (("input.json",inputs),("formula.json",formula),("expected.json",out)):(P/k).write_text(json.dumps(v,indent=2)+"\n")
  (P/"formula.loom").write_text(source);return
 exact(inputs,json.loads((P/"input.json").read_text()));exact(formula,json.loads((P/"formula.json").read_text()));exact(out,json.loads((P/"expected.json").read_text()));assert source==(P/"formula.loom").read_text()
 tests=[(i,d,REF[i](d)) for i,d in cases()];assert len(tests)==115
 # Independent exhaustive circulation feasibility vs cut across 180 tiny capacities/lower bounds and balances.
 for u,v in itertools.product(range(3),repeat=2):
  for l0 in range(u+1):
   for l1 in range(v+1):
    for balance in range(-2,3):
     a=[arc(0,1,l0,u,0),arc(1,0,l1,v,0)]
     d=dict(balances=[balance,-balance],arcs=a)
     expect=circulation(d)["found"]
     cut=hoffman(dict(balances=d["balances"],arcs=[{k:v for k,v in r.items() if k!="cost"} for r in a]))
     assert expect==cut["feasible_cut_conditions"]
 # Verify cover-cut validity against every binary feasible vector for
 # all 81 fractional points of a four-variable tiny model (only LP feasible retained).
 for x in itertools.product(range(3),repeat=4):
  d=dict(weights=[1,2,2,3],capacity=3,point=[Q(i,2) for i in x])
  if dot(d["weights"],list(map(f,d["point"])))>d["capacity"]:continue
  c=cover(d)
  if c["found"]:
   for b in itertools.product(range(2),repeat=4):
    if dot(d["weights"],b)<=3:assert sum(b[i] for i in c["cover"])<=c["rhs"]
 print(f"oracle-only {len(tests)} finite positives + bundle +180 circulation-cut pairs +81 candidate cover vectors (feasible subset); native {len(tests)}/{len(list(refusals()))} planned")
 if sys.argv[1:]==["--oracle-only"]:return
 if len(sys.argv)!=2:raise SystemExit("provide exact native binary")
 exe=str(Path(sys.argv[1]).resolve(strict=True))
 def call(*args):return subprocess.run([exe,*map(str,args)],capture_output=True,timeout=60)
 a=call("run-text",P/"formula.loom","--input",P/"input.json");b=call("run",P/"formula.json","--input",P/"input.json")
 assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout;exact(json.loads(a.stdout),out)
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);i=p/"input.json";j=p/"formula.json";l=p/"formula.loom"
  for ix,d,w,bad in [(x,y,z,False) for x,y,z in tests]+[(x,y,None,True) for x,y,_ in refusals()]:
   name,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name="optcert137_"+name,inputs=ports,steps=[dict(id="result",use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.result")))))
   l.write_text("loom 1; formula optcert137_"+name+"; "+"".join("input "+k+": "+v+"; " for k,v in ports.items())+"let result = "+op+"@1.0.0("+", ".join(k+"=$inputs."+k for k in ports)+"); output result=$steps.result;\n");i.write_text(json.dumps(d))
   a=call("run-text",l,"--input",i);b=call("run",j,"--input",i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print("native dual DSL PASS")
if __name__=="__main__":main()
