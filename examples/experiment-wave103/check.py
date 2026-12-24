"""Independent exact finite design/calibration models; no significance or certification."""
import argparse,json,random,subprocess,tempfile
from fractions import Fraction as F
from itertools import combinations,product,permutations
from math import prod
from pathlib import Path
HERE=Path(__file__).resolve().parent
OPS=[
("fractional","design.regular_fractional_factorial_generators_int",dict(factors="int64",generators="records")),
("fold","design.minimum_interaction_foldover_mask_int",dict(runs="array",effect_pairs="records")),
("alias","design.weighted_omitted_term_alias_matrix_int",dict(included="array",omitted="array",weights="array")),
("g","design.g_optimal_subset_int",dict(candidates="array",evaluation="array",count="int64")),
("gls","metrics.correlated_covariance_gls_int",dict(matrix="array",response="array",covariance="array")),
("press","metrics.leave_group_out_refit_press_int",dict(matrix="array",response="array",groups="array")),
("stationary","math.quadratic_stationary_point_class_int",dict(hessian="array",gradient="array",constant="int64")),
("fieller","metrics.fieller_ratio_inequality_set_int",dict(numerator_estimate="int64",denominator_estimate="int64",variance_numerator="int64",variance_denominator="int64",covariance="int64",multiplier="object")),
("satter","metrics.satterthwaite_effective_df_int",dict(components="records")),
("blocks","metrics.incomplete_block_adjusted_treatments_int",dict(rows="records",treatment_count="int64",block_count="int64")),
("hysteresis","metrics.calibration_hysteresis_loop_area_int",dict(knots="records"))]
R=lambda n,d:dict(numerator=n,denominator=d)
frac=lambda x:F(x["numerator"],x["denominator"])
trans=lambda a:list(map(list,zip(*a)))
dot=lambda a,b:sum((x*y for x,y in zip(a,b)),F(0))
mv=lambda a,b:[dot(r,b) for r in a]
mul=lambda a,b:[[dot(r,c) for c in trans(b)] for r in a]
def det(a):
 n=len(a)
 if n==0:return F(1)
 return sum(((-1)**sum(p[i]>p[j] for i,j in combinations(range(n),2))*prod(a[i][p[i]] for i in range(n)) for p in permutations(range(n))),F(0))
def inv(a):
 n=len(a);d=det(a)
 if not d:return None
 return [[(-1)**(i+j)*det([[a[r][c] for c in range(n) if c!=i] for r in range(n) if r!=j])/d for j in range(n)] for i in range(n)]
def fit(a,y):
 if not a or len(a)<len(a[0]):return None
 t=trans(a);i=inv(mul(t,a))
 return None if i is None else mv(i,mv(t,y))
def sm(a):return [list(map(str,row)) for row in a]
def effect(row,mask):return prod(v for j,v in enumerate(row) if mask>>j&1)
def reference(k,x):
 if k=="fractional":
  n=x["factors"];g=x["generators"];span={}
  for s in product((0,1),repeat=len(g)):
   m=0;sign=1
   for take,r in zip(s,g):
    if take:m^=r["mask"];sign*=r["sign"]
   assert m not in span or span[m]==sign;span[m]=sign
  words=[dict(mask=m,sign=span[m]) for m in sorted(span) if m]
  runs=[[(-1 if m>>i&1 else 1) for i in range(n)] for m in range(2**n)]
  runs=[r for r in runs if all(effect(r,g["mask"])==g["sign"] for g in g)]
  return dict(rank=len(span).bit_length()-1,resolution=min((w["mask"].bit_count() for w in words),default=None),word_length_pattern=[sum(w["mask"].bit_count()==i for w in words) for i in range(1,n+1)],defining_words=words,runs=runs)
 if k=="fold":
  a=x["runs"];n=len(a[0]);pairs=x["effect_pairs"]
  cross=lambda rows,p:sum(effect(r,p["left_mask"])*effect(r,p["right_mask"]) for r in rows)
  initial=[dict(ordinal=i,cross_product=cross(a,p)) for i,p in enumerate(pairs)]
  for m in sorted(range(2**n),key=lambda v:(v.bit_count(),v)):
   b=a+[[v*(-1 if m>>i&1 else 1) for i,v in enumerate(r)] for r in a]
   if all(cross(b,p)==0 for p in pairs):return dict(feasible=True,flip_mask=m,flip_count=m.bit_count(),original_cross_products=initial)
  return dict(feasible=False,flip_mask=None,flip_count=None,original_cross_products=initial)
 if k=="alias":
  a,b=x["included"],x["omitted"];t=[[v*w for v,w in zip(r,x["weights"])] for r in trans(a)];return dict(alias_matrix=sm(mul(inv(mul(t,a)),mul(t,b))))
 if k=="g":
  a=x["candidates"];best=None;plan=None;k=x["count"]
  for ids in combinations(range(len(a)),k):
   m=[a[i] for i in ids];i=inv(mul(trans(m),m))
   if i is None:continue
   vals=[dot(r,mv(i,r)) for r in x["evaluation"]];v=max(vals);mask=sum(1<<j for j in ids);s=(v,mask)
   if best is None or s<best:best=s;plan=dict(ordinals=list(ids),maximum_variance_factor=str(v),evaluation_factors=list(map(str,vals)))
  return dict(feasible=plan is not None,plan=plan)
 if k=="gls":
  a,y,c=x["matrix"],x["response"],x["covariance"];ci=inv(c);t=mul(trans(a),ci);v=inv(mul(t,a));b=mv(v,mv(t,y));r=[u-v for u,v in zip(y,mv(a,b))]
  return dict(coefficients=list(map(str,b)),model_coefficient_covariance=sm(v),residual_weighted_square=str(dot(r,mv(ci,r))))
 if k=="press":
  a,y,g=x["matrix"],x["response"],x["groups"];out=[]
  for k in dict.fromkeys(g):
   ids=[i for i,v in enumerate(g) if v!=k];b=fit([a[i] for i in ids],[y[i] for i in ids])
   if b is None:out.append(dict(group=k,defined=False,predictions=[],squared_error=None));continue
   p=[(i,dot(r,b)) for i,r in enumerate(a) if g[i]==k];out.append(dict(group=k,defined=True,predictions=[dict(ordinal=i,prediction=str(v)) for i,v in p],squared_error=str(sum((y[i]-v)**2 for i,v in p))))
  all_=all(r["defined"] for r in out);return dict(groups=out,all_defined=all_,press=str(sum(F(r["squared_error"]) for r in out)) if all_ else None)
 if k=="stationary":
  a=x["hessian"];g=x["gradient"];p=mv(inv(a),[-v for v in g]);n=len(a)
  def pd(s):return all(det([[s*v for v in r[:j]] for r in a[:j]])>0 for j in range(1,n+1))
  return dict(point=list(map(str,p)),value=str(x["constant"]+dot(g,p)+dot(p,mv(a,p))/2),classification="minimum" if pd(1) else "maximum" if pd(-1) else "saddle")
 if k=="fieller":
  a,b=x["numerator_estimate"],x["denominator_estimate"];q=frac(x["multiplier"]);A=b*b-q*x["variance_denominator"];B=-2*a*b+2*q*x["covariance"];C=a*a-q*x["variance_numerator"]
  def root(c,d=0,s=0):return dict(center=str(c),radicand=str(d),sqrt_sign=s)
  lo=hi=None
  if not A:
   if not B:kind="all" if C<=0 else "empty"
   elif B>0:kind="lower_closed_ray";hi=root(-C/B)
   else:kind="upper_closed_ray";lo=root(-C/B)
  else:
   d=B*B-4*A*C
   if d<0:kind="all" if A<0 else "empty"
   elif not d:
    kind="all" if A<0 else "singleton"
    if A>0:lo=hi=root(-B/(2*A))
   else:
    c=-B/(2*A);r=d/(4*A*A);lo=root(c,r,-1);hi=root(c,r,1);kind="closed_interval" if A>0 else "two_closed_rays"
  # Independent exact sample membership test via polynomial sign and symbolic root ordering.
  def compare(z,r):
   t=z-F(r["center"]);w=F(r["radicand"]);s=r["sqrt_sign"]
   if not s:return (t>0)-(t<0)
   if s>0:return -1 if t<0 else (t*t>w)-(t*t<w)
   if t>0:return 1
   return (w>t*t)-(w<t*t)
  for z in map(F,range(-5,6)):
   truth=A*z*z+B*z+C<=0
   model=kind=="all" or kind=="singleton" and compare(z,lo)==0 or kind=="closed_interval" and compare(z,lo)>=0 and compare(z,hi)<=0 or kind=="two_closed_rays" and (compare(z,lo)<=0 or compare(z,hi)>=0) or kind=="lower_closed_ray" and compare(z,hi)<=0 or kind=="upper_closed_ray" and compare(z,lo)>=0
   assert truth==model,(x,z,kind)
  return dict(quadratic=list(map(str,[A,B,C])),set=kind,lower=lo,upper=hi)
 if k=="satter":
  a=x["components"];s=sum(r["variance"] for r in a);d=sum(F(r["variance"]**2,r["df"]) for r in a);return dict(total_variance=str(s),effective_df=str(F(s*s,d)) if d else None)
 if k=="blocks":
  t,b=x["treatment_count"],x["block_count"];a=[];y=[]
  for r in x["rows"]:a.append([int(i==r["block"]) for i in range(b)]+[int(i==r["treatment"]) for i in range(1,t)]);y.append(r["response"])
  c=fit(a,y);assert c is not None;return dict(block_intercepts=list(map(str,c[:b])),treatment_contrasts_vs_zero=["0",*map(str,c[b:])],residual_square=str(sum((u-v)**2 for u,v in zip(y,mv(a,c)))))
 if k=="hysteresis":
  a=x["knots"];s=q=F(0)
  for l,r in zip(a,a[1:]):
   u=l["up"]-l["down"];v=r["up"]-r["down"];w=r["x"]-l["x"];z=F(w*(u+v),2);s+=z
   if u*v<0:
    t=F(-u,v-u);q+=F(w,2)*(abs(u)*t+abs(v)*(1-t))
   else:q+=abs(z)
  return dict(signed_area_up_minus_down=str(s),absolute_area=str(q))
 raise ValueError(k)
FRAC=dict(factors=3,generators=[dict(mask=7,sign=1)])
A=[[1,-1],[1,0],[1,1],[1,2]]
G=[dict(mask=7,sign=1)]
BLOCKS=[dict(block=b,treatment=t,response=y) for b,t,y in [(0,0,10),(0,1,13),(1,1,23),(1,2,25),(2,0,30),(2,2,35)]]
FIX={
"fractional":FRAC,"fold":dict(runs=reference("fractional",FRAC)["runs"],effect_pairs=[dict(left_mask=1,right_mask=6)]),
"alias":dict(included=A,omitted=[[1],[0],[1],[4]],weights=[1,1,1,1]),
"g":dict(candidates=A,evaluation=[[1,-2],[1,3]],count=2),
"gls":dict(matrix=[[1,0],[1,1],[1,2]],response=[1,2,5],covariance=[[2,1,0],[1,2,0],[0,0,1]]),
"press":dict(matrix=A,response=[1,2,3,7],groups=[0,0,1,1]),
"stationary":dict(hessian=[[2,0],[0,-4]],gradient=[2,8],constant=3),
"fieller":dict(numerator_estimate=2,denominator_estimate=3,variance_numerator=1,variance_denominator=1,covariance=0,multiplier=R(1,1)),
"satter":dict(components=[dict(variance=2,df=4),dict(variance=3,df=6)]),
"blocks":dict(rows=BLOCKS,treatment_count=3,block_count=3),
"hysteresis":dict(knots=[dict(x=0,up=4,down=2),dict(x=3,up=1,down=2),dict(x=5,up=4,down=0)])}
def bundle():
 ins={};data={};steps=[];outs={};want={}
 for k,op,ports in OPS:
  args={}
  if k=="fold":steps.append(dict(id="fractional_runs",use="object.get_array@1.0.0",**{"with":dict(object=dict(ref="steps.fractional"),field=dict(value="runs"))}))
  for p,t in ports.items():
   if k=="fold" and p=="runs":args[p]=dict(ref="steps.fractional_runs")
   else:key=k+"_"+p;ins[key]=t;data[key]=FIX[k][p];args[p]=dict(ref="inputs."+key)
  steps.append(dict(id=k,use=op+"@1.0.0",**{"with":args}));outs[k]=dict(ref="steps."+k);want[k]=reference(k,FIX[k])
 return dict(schema=1,name="experiment_lab",inputs=ins,steps=steps,outputs=outs),data,want
def loom(d):
 s="loom 1;\nformula "+d["name"]+";\n"
 for p,t in d["inputs"].items():s+=f"input {p}: {t};\n"
 for st in d["steps"]:
  a=", ".join(p+" = "+("$"+v["ref"] if "ref" in v else json.dumps(v["value"])) for p,v in st["with"].items());s+=f"let {st['id']} = {st['use']}({a});\n"
 return s+"".join(f"output {k} = ${v['ref']};\n" for k,v in d["outputs"].items())
def cases():
 yield from FIX.items();rng=random.Random(103)
 for _ in range(8):
  f=dict(factors=3,generators=[dict(mask=rng.randint(1,7),sign=rng.choice([-1,1]))]);yield "fractional",f;yield "fold",dict(runs=reference("fractional",f)["runs"],effect_pairs=[dict(left_mask=0,right_mask=rng.randint(1,7)),dict(left_mask=1,right_mask=2)])
  yield "alias",dict(included=A,omitted=[[rng.randrange(-5,6)] for _ in A],weights=[rng.randint(1,4) for _ in A])
  yield "g",dict(candidates=A,evaluation=[[1,rng.randrange(-4,5)] for _ in range(3)],count=rng.randint(2,4))
  yield "gls",dict(matrix=[[1,0],[1,1],[1,2]],response=[rng.randrange(-5,6) for _ in range(3)],covariance=[[2,1,0],[1,2,0],[0,0,rng.randint(1,3)]])
  yield "press",dict(matrix=A,response=[rng.randrange(-5,6) for _ in A],groups=rng.choice([[0,0,1,1],[0,0,0,1],[0,1,2,3]]))
  yield "stationary",dict(hessian=[[rng.choice([-3,-2,2,3]),0],[0,rng.choice([-3,-2,2,3])]],gradient=[rng.randrange(-5,6),rng.randrange(-5,6)],constant=rng.randrange(6))
  yield "fieller",dict(numerator_estimate=rng.randrange(-3,4),denominator_estimate=rng.randrange(-3,4),variance_numerator=rng.randrange(4),variance_denominator=rng.randrange(4),covariance=0,multiplier=R(rng.randrange(4),1))
  yield "satter",dict(components=[dict(variance=rng.randrange(6),df=rng.randint(1,7)) for _ in range(3)])
  yield "blocks",dict(rows=[dict(r,response=rng.randrange(-4,9)) for r in BLOCKS],treatment_count=3,block_count=3)
  yield "hysteresis",dict(knots=[dict(x=i*2,up=rng.randrange(-5,6),down=rng.randrange(-5,6)) for i in range(5)])
 yield "hysteresis",dict(knots=[dict(x=-2**63,up=-2**63,down=2**63-1),dict(x=2**63-1,up=2**63-1,down=-2**63)])
 yield "fractional",dict(factors=1,generators=[])
 yield "satter",dict(components=[dict(variance=0,df=1)])
 yield "fold",dict(runs=[[1,1]],effect_pairs=[dict(left_mask=0,right_mask=1),dict(left_mask=0,right_mask=2),dict(left_mask=0,right_mask=3)])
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
 p=argparse.ArgumentParser();p.add_argument("--oracle-only",action="store_true");p.add_argument("--binary",type=Path);p.add_argument("--write-fixture",action="store_true");a=p.parse_args();d,x,y=bundle()
 if a.write_fixture:
  for n,v in (("formula.json",d),("input.json",x),("expected.json",y)):(HERE/n).write_text(json.dumps(v,indent=2)+"\n")
  (HERE/"formula.loom").write_text(loom(d));return
 for n,v in (("formula.json",d),("input.json",x),("expected.json",y)):strict(json.loads((HERE/n).read_text()),v)
 assert (HERE/"formula.loom").read_text()==loom(d)
 checks=list(cases())
 for k,x in checks:reference(k,x)
 if a.oracle_only:print("PASS independent fixture and",len(checks),"positive references; native not run");return
 ops={k:(op,p) for k,op,p in OPS};binary=str(a.binary.resolve(strict=True))
 bad=[("fractional","generators",[dict(mask=1,sign=1),dict(mask=1,sign=-1)]),("fold","runs",[[0,1,1]]),("alias","weights",[0,1,1,1]),("g","count",1),("gls","covariance",[[1,2,0],[2,1,0],[0,0,1]]),("press","groups",[0]),("stationary","hessian",[[0,0],[0,0]]),("fieller","covariance",2),("satter","components",[dict(variance=1,df=0)]),("blocks","rows",[BLOCKS[0]]),("hysteresis","knots",[dict(x=0,up=1,down=0),dict(x=0,up=0,down=0)])]
 with tempfile.TemporaryDirectory() as td:
  root=Path(td)
  def one(k):
   op,p=ops[k];return dict(schema=1,name="experiment_case",inputs=p,steps=[dict(id="r",use=op+"@1.0.0",**{"with":{f:dict(ref="inputs."+f) for f in p}})],outputs=dict(result=dict(ref="steps.r")))
  def run(d,x,y,refuse=False):
   p=root/"formula.json";l=root/"formula.loom";i=root/"input.json";p.write_text(json.dumps(d));l.write_text(loom(d));i.write_text(json.dumps(x))
   rs=[subprocess.run([binary,cmd,str(f),"--input",str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30) for cmd,f in (("run",p),("run-text",l))]
   if refuse:assert all(r.returncode==1 and not r.stdout.strip() for r in rs);return
   assert all(r.returncode==0 and not r.stderr for r in rs),[(r.returncode,r.stderr) for r in rs];assert rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout),y)
  d,x,y=bundle();run(d,x,y)
  for k,x in checks:run(one(k),x,dict(result=reference(k,x)))
  for k,p,v in bad:run(one(k),dict(FIX[k],**{p:v}),None,True)
 print("PASS",len(checks),"dual positives",len(bad),"whole refusals and 12-step fixture")
if __name__=="__main__":main()
