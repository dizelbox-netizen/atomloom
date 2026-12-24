"""Independent exact finite quality model references, synthetic only."""
import itertools,json,sys,tempfile,subprocess,random,math
from fractions import Fraction as F
from pathlib import Path
P=Path(__file__).parent
OPS=[
("wilks","metrics.fixed_order_statistic_tolerance_content_mass_int",dict(samples="array",lower_rank="int64",upper_rank="int64",content_numerator="int64",content_denominator="int64"),"v128Wilks"),
("envelope","math.monotone_lipschitz_interval_calibration_envelope_int",dict(knots="records",queries="array",slope_numerator="int64",slope_denominator="int64"),"v128Lipschitz"),
("corner","metrics.three_cornered_hat_variance_int",dict(series="array"),"v128Corner"),
("noise","metrics.nonnegative_pair_noise_variance_projection_int",dict(instruments="int64",pairs="records"),"v128Noise"),
("box","metrics.pooled_covariance_determinant_power_ratio_int",dict(groups="array"),"v128Box"),
("delete","metrics.delete_k_multivariate_prediction_envelope_int",dict(matrix="array",response="array",queries="array",delete_count="int64"),"v128Delete"),
("affine","metrics.affine_interval_calibration_region_int",dict(observations="records",slope_bounds="array",intercept_bounds="array"),"v128Affine"),
("latent","metrics.three_binary_tests_declared_latent_class_witness_int",dict(counts="array",prevalence_numerator="int64",prevalence_denominator="int64"),"v128Latent"),
("simulation","metrics.finite_paired_vs_product_simulation_variance_int",dict(rows="records"),"v128Sim"),
("cdf","metrics.stratified_simulation_cdf_discrepancy_int",dict(strata="records"),"v128CDF"),
("weights","metrics.interval_weight_normalized_mean_sharp_bounds_int",dict(rows="records"),"v128Weight")]
def exact(a,b):
 assert type(a) is type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:exact(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):exact(x,y)
 else:assert a==b,(a,b)
def wilks(d):
 a=sorted(d["samples"]);n=len(a);l=d["lower_rank"];u=d["upper_rank"];p=F(d["content_numerator"],d["content_denominator"]);mass=1-sum(math.comb(n,k)*p**k*(1-p)**(n-k) for k in range(u-l,n+1))
 return dict(lower=a[l-1],upper=a[u-1],content_confidence=str(mass))
def envelope(d):
 # Enumerate all small integer functions on union coordinates. Fixture slopes integral;
 # extreme real solutions are integral for these difference inequalities.
 k=d["knots"];q=d["queries"];xs=sorted(set(q+[a["x"] for a in k]));L=F(d["slope_numerator"],d["slope_denominator"]);assert L.denominator==1
 bounds=[(min(a["lower"] for a in k)-int(L)*(max(xs)-min(xs)),max(a["upper"] for a in k)+int(L)*(max(xs)-min(xs))) for x in xs]
 for a in k:
  i=xs.index(a["x"]);lo,hi=bounds[i];bounds[i]=max(lo,a["lower"]),min(hi,a["upper"])
 vals=[]
 def rec(s):
  i=len(s)
  if i==len(xs):vals.append(s);return
  lo,hi=bounds[i]
  if i:lo=max(lo,s[-1]);hi=min(hi,s[-1]+int(L)*(xs[i]-xs[i-1]))
  for v in range(lo,hi+1):rec(s+[v])
 rec([])
 return dict(feasible=bool(vals),rows=[dict(x=x,lower=str(min(a[xs.index(x)] for a in vals)),upper=str(max(a[xs.index(x)] for a in vals))) for x in q] if vals else [])
def sample_var(x):
 return sum((F(a)-b)**2 for i,a in enumerate(x) for b in x[i+1:])/ (len(x)*(len(x)-1))
def corner(d):
 x=d["series"];v=[sample_var([p-q for p,q in zip(x[i],x[j])]) for i,j in [(0,1),(0,2),(1,2)]]
 w=[(v[0]+v[1]-v[2])/2,(v[0]+v[2]-v[1])/2,(v[1]+v[2]-v[0])/2]
 return dict(pair_variances=list(map(str,v)),noise_variances=list(map(str,w)),nonnegative=min(w)>=0)
def det(a):
 n=len(a)
 return sum((-1)**sum(p[i]>p[j] for i in range(n) for j in range(i+1,n))*math.prod(a[i][p[i]] for i in range(n)) for p in itertools.permutations(range(n)))
def solve(A,b):
 den=det(A)
 if not den:return None
 return [F(det([[b[i] if j==k else A[i][j] for j in range(len(b))] for i in range(len(b))]),den) for k in range(len(b))]
def regression(m,y):
 return solve([[sum(a[i]*a[j] for a in m) for j in range(len(m[0]))] for i in range(len(m[0]))],[sum(a[i]*b for a,b in zip(m,y)) for i in range(len(m[0]))])
def noise(d):
 n=d["instruments"];p=d["pairs"];m=[[int(i in (r["left"],r["right"])) for i in range(n)] for r in p];y=[r["variance"] for r in p]
 if regression(m,y) is None:return dict(identifiable=False,variances=None,residual_sse=None)
 for k in range(n+1):
  for I in itertools.combinations(range(n),k):
   w=[F(0)]*n
   if I:
    x=regression([[r[i] for i in I] for r in m],y)
    if x is None or min(x)<0:continue
    for i,v in zip(I,x):w[i]=v
   e=[sum(a*b for a,b in zip(r,w))-z for r,z in zip(m,y)]
   g=[sum(a[i]*b for a,b in zip(m,e)) for i in range(n)]
   if all((z==0 and u>=0) or (z>0 and u==0) for z,u in zip(w,g)):
    return dict(identifiable=True,variances=list(map(str,w)),residual_sse=str(sum(x*x for x in e)))
 raise AssertionError("no KKT witness")
def box(d):
 gs=d["groups"];p=len(gs[0][0]);N=sum(len(g)-1 for g in gs)
 cov=lambda g:[[sum((F(a[i])-b[i])*(F(a[j])-b[j]) for z,a in enumerate(g) for b in g[z+1:])/(len(g)*(len(g)-1)) for j in range(p)] for i in range(p)]
 cs=[cov(g) for g in gs];ds=[det(c) for c in cs];q=det([[sum(c[i][j]*(len(g)-1) for c,g in zip(cs,gs))/N for j in range(p)] for i in range(p)])
 return dict(group_determinants=list(map(str,ds)),pooled_determinant=str(q),determinant_power_ratio=str(math.prod(v**(len(g)-1) for v,g in zip(ds,gs))/q**N),degrees_of_freedom=N)
def delete(d):
 m=d["matrix"];y=d["response"];Q=d["queries"];fits=[]
 for ids in itertools.combinations(range(len(m)),d["delete_count"]):
  keep=[i for i in range(len(m)) if i not in ids];b=regression([m[i] for i in keep],[y[i] for i in keep]);assert b is not None
  fits.append((sum(1<<i for i in ids),list(ids),[sum(a*x for a,x in zip(q,b)) for q in Q]))
 rows=[]
 for j in range(len(Q)):
  lo=min(fits,key=lambda a:(a[2][j],a[0]));hi=min(fits,key=lambda a:(-a[2][j],a[0]));rows.append(dict(lower=str(lo[2][j]),upper=str(hi[2][j]),lower_deleted=lo[1],upper_deleted=hi[1]))
 return dict(fits=len(fits),rows=rows)
def affine(d):
 # Independent clipping of bounded rectangle by half-planes.
 l,u=d["slope_bounds"];a,b=d["intercept_bounds"];poly=[(F(l),F(a)),(F(u),F(a)),(F(u),F(b)),(F(l),F(b))]
 def clip(poly,x,y,z):
  out=[]
  for p,q in zip(poly,poly[1:]+poly[:1]):
   f=x*p[0]+y*p[1]-z;g=x*q[0]+y*q[1]-z
   if f<=0:out.append(p)
   if (f<0<g) or (g<0<f):
    t=f/(f-g);out.append(tuple(v+t*(w-v) for v,w in zip(p,q)))
  return out
 for r in d["observations"]:
  poly=clip(poly,r["reference"],1,r["upper"]);poly=clip(poly,-r["reference"],-1,-r["lower"])
 # Clipping may retain collinear original corners; only actual intersections of independent boundaries.
 cs=[(1,0,u),(-1,0,-l),(0,1,b),(0,-1,-a)]+[c for r in d["observations"] for c in [(r["reference"],1,r["upper"]),(-r["reference"],-1,-r["lower"])]]
 vs=sorted({p for p in poly if any(x*v-y*u for (x,y,z),(u,v,w) in itertools.combinations([c for c in cs if c[0]*p[0]+c[1]*p[1]==c[2]],2))})
 return dict(feasible=bool(vs),vertices=[dict(slope=str(x),intercept=str(y)) for x,y in vs])
def latent_counts(p,u,v):
 a=[(1-p)*math.prod(u[i] if k>>i&1 else 1-u[i] for i in range(3))+p*math.prod(v[i] if k>>i&1 else 1-v[i] for i in range(3)) for k in range(8)]
 den=math.lcm(*(x.denominator for x in a));return [int(x*den) for x in a]
def latent(d):
 # Exhaustively search supplied quarter-grid rates for oracle cases generated on that grid.
 a=d["counts"];s=sum(a);p=F(d["prevalence_numerator"],d["prevalence_denominator"]);m=[F(sum(x for k,x in enumerate(a) if k>>i&1),s) for i in range(3)]
 cov=[F(sum(x for k,x in enumerate(a) if k>>i&1 and k>>j&1),s)-m[i]*m[j] for i,j in [(0,1),(0,2),(1,2)]]
 if not all(cov):return dict(status="degenerate_not_resolved",witnesses=[])
 z=cov[0]*cov[1]/(p*(1-p)*cov[2])
 if z<0:return dict(status="incompatible",witnesses=[])
 if math.isqrt(z.numerator)**2!=z.numerator or math.isqrt(z.denominator)**2!=z.denominator:return dict(status="irrational_contrast_not_resolved",witnesses=[])
 out=[]
 grid=[F(i,4) for i in range(5)]
 for u in itertools.product(grid,repeat=3):
  v=[(m[i]-(1-p)*u[i])/p for i in range(3)]
  if not all(0<=x<=1 for x in v):continue
  n=latent_counts(p,u,v)
  if all(x*sum(n)==y*s for x,y in zip(a,n)):out.append((v[0]-u[0],dict(class0_positive=list(map(str,u)),class1_positive=list(map(str,v)))))
 return dict(status="compatible_rational_witness" if out else "incompatible",witnesses=[x[1] for x in sorted(out,key=lambda x:x[0])])
def simulation(d):
 a=[(r["left"],r["right"]) for r in d["rows"] for _ in range(r["weight"])];n=len(a);D=[x-y for x,y in a];P=[x-v for x,y in a for u,v in a]
 var=lambda x:F(sum(z*z for z in x),len(x))-F(sum(x),len(x))**2
 return dict(mean_difference=str(F(sum(D),n)),paired_variance=str(var(D)),product_variance=str(var(P)),covariance=str((var(P)-var(D))/2))
def cdf(d):
 def calc(a,b):
  return min((-(abs(F(sum(x<=t for x in a),len(a))-F(sum(x<=t for x in b),len(b)))),t) for t in set(a+b))
 rows=[]
 for i,r in enumerate(d["strata"]):
  v,t=calc(r["observed"],r["simulated"]);rows.append(dict(stratum=i,distance=str(-v),threshold=t))
 v,t=calc(sum([r["observed"] for r in d["strata"]],[]),sum([r["simulated"] for r in d["strata"]],[]))
 return dict(strata=rows,worst_distance=str(max(F(r["distance"]) for r in rows)),pooled_distance=str(-v),pooled_threshold=t)
def weights(d):
 a=d["rows"];vals=[]
 for w in itertools.product(*[(r["lower_weight"],r["upper_weight"]) for r in a]):
  if sum(w):vals.append(F(sum(r["value"]*u for r,u in zip(a,w)),sum(w)))
 if not vals:return dict(defined=False,lower=None,upper=None,lower_weights=None,upper_weights=None)
 # Exact witness: enumerate specified stable sorted prefix/suffix choices and select earliest achieving independently found extrema.
 order=sorted(range(len(a)),key=lambda i:a[i]["value"])
 wits=[]
 for k in range(len(a)+1):
  for rev in (False,True):
   w=[None]*len(a)
   for j,i in enumerate(order):w[i]=a[i]["upper_weight" if (j<k)!=rev else "lower_weight"]
   if sum(w):wits.append((F(sum(r["value"]*u for r,u in zip(a,w)),sum(w)),w))
 lo,hi=min(vals),max(vals);return dict(defined=True,lower=str(lo),upper=str(hi),lower_weights=next(w for x,w in wits if x==lo),upper_weights=next(w for x,w in wits if x==hi))
REF=[wilks,envelope,corner,noise,box,delete,affine,latent,simulation,cdf,weights]
def fixture():
 return [
 dict(samples=[8,2,5,1,9,3],lower_rank=1,upper_rank=5,content_numerator=2,content_denominator=3),
 dict(knots=[dict(x=0,lower=0,upper=1),dict(x=2,lower=2,upper=3)],queries=[0,1,2,3],slope_numerator=1,slope_denominator=1),
 dict(series=[[2,4,1,5],[3,3,2,4],[1,1,3,3]]),
 dict(instruments=3,pairs=[dict(left=0,right=1,variance=2),dict(left=0,right=2,variance=3),dict(left=1,right=2,variance=8)]),
 dict(groups=[[[0,0],[2,0],[0,2]],[[0,0],[3,0],[0,3],[2,2]]]),
 dict(matrix=[[1,0],[1,1],[1,2],[1,3],[1,4]],response=[0,3,3,6,7],queries=[[1,2],[1,5]],delete_count=2),
 dict(observations=[dict(reference=0,lower=0,upper=2),dict(reference=2,lower=3,upper=5)],slope_bounds=[0,4],intercept_bounds=[-1,3]),
 dict(counts=latent_counts(F(1,3),[F(0),F(1,4),F(1,2)],[F(1),F(3,4),F(0)]),prevalence_numerator=1,prevalence_denominator=3),
 dict(rows=[dict(left=1,right=3,weight=2),dict(left=3,right=2,weight=1),dict(left=5,right=7,weight=3)]),
 dict(strata=[dict(observed=[0,1],simulated=[3,4]),dict(observed=[3,4],simulated=[0,1])]),
 dict(rows=[dict(value=0,lower_weight=0,upper_weight=2),dict(value=3,lower_weight=1,upper_weight=2),dict(value=5,lower_weight=0,upper_weight=1)])]
def cases():
 for i,d in enumerate(fixture()):yield i,d
 r=random.Random(128)
 for _ in range(9):
  d=fixture()[0];d["samples"]=r.sample(range(-10,11),6);d["lower_rank"],d["upper_rank"]=sorted(r.sample(range(1,7),2));yield 0,d
  d=fixture()[1];d["knots"][1]["lower"]=r.randrange(-1,4);d["knots"][1]["upper"]=d["knots"][1]["lower"]+1;yield 1,d
  yield 2,dict(series=[[r.randrange(-4,5) for i in range(4)] for j in range(3)])
  d=fixture()[3];[x.update(variance=r.randrange(9)) for x in d["pairs"]];yield 3,d
  a,b,c,e=[r.randrange(1,5) for i in range(4)];yield 4,dict(groups=[[[0,0],[a,0],[0,b]],[[0,0],[c,0],[0,e],[1,1]]])
  d=fixture()[5];d["response"]=[r.randrange(-7,8) for i in range(5)];yield 5,d
  d=fixture()[6];d["observations"][1]["lower"]=r.randrange(-3,7);d["observations"][1]["upper"]=d["observations"][1]["lower"]+1;yield 6,d
  u=[F(r.randrange(5),4) for i in range(3)];v=[r.choice([F(j,4) for j in range(5) if F(j,4)!=u[i]]) for i in range(3)];yield 7,dict(counts=latent_counts(F(1,3),u,v),prevalence_numerator=1,prevalence_denominator=3)
  yield 8,dict(rows=[dict(left=r.randrange(-5,6),right=r.randrange(-5,6),weight=r.randrange(1,4)) for i in range(4)])
  yield 9,dict(strata=[dict(observed=[r.randrange(5) for i in range(3)],simulated=[r.randrange(5) for i in range(4)]) for j in range(3)])
  yield 10,dict(rows=[dict(value=r.randrange(-5,6),lower_weight=0,upper_weight=r.randrange(4)) for i in range(4)])
 yield 3,dict(instruments=3,pairs=[dict(left=0,right=1,variance=2)])
 yield 7,dict(counts=[1]*8,prevalence_numerator=1,prevalence_denominator=2)
 yield 10,dict(rows=[dict(value=1,lower_weight=0,upper_weight=0)])
 yield 3,dict(instruments=4,pairs=[dict(left=i,right=j,variance=v) for (i,j),v in zip(itertools.combinations(range(4),2),[2,3,8,1,4,7])])
 yield 6,dict(observations=[dict(reference=1,lower=2,upper=2)],slope_bounds=[0,2],intercept_bounds=[0,2])
 yield 6,dict(observations=[dict(reference=0,lower=5,upper=6)],slope_bounds=[0,2],intercept_bounds=[0,2])
 yield 1,dict(knots=[dict(x=0,lower=1,upper=1),dict(x=1,lower=1,upper=1)],queries=[-1,0,1,2],slope_numerator=0,slope_denominator=1)
 yield 7,dict(counts=latent_counts(F(1,2),[F(0),F(1,4),F(1,2)],[F(1),F(3,4),F(0)]),prevalence_numerator=1,prevalence_denominator=2)
def refusals():
 for i,d in enumerate(fixture()):
  d[next(iter(d))]=False;yield i,d
 d=fixture()[0];d["samples"]=[1,1];d["upper_rank"]=2;yield 0,d
 d=fixture()[1];d["knots"][0]["lower"]=2;yield 1,d
 d=fixture()[4];d["groups"][0]=[[0,0],[1,1],[2,2]];yield 4,d
 d=fixture()[5];d["matrix"]=[[1,1]]*5;yield 5,d
 d=fixture()[6];d["slope_bounds"]=[3,1];yield 6,d
 d=fixture()[7];d["counts"]=[0]*8;yield 7,d
 d=fixture()[8];d["rows"][0]["weight"]=0;yield 8,d
 d=fixture()[0];d["samples"]=list(range(129));yield 0,d
 d=fixture()[3];d["instruments"]=9;yield 3,d
 d=fixture()[8];d["rows"][0]["weight"]=1000001;yield 8,d
 d=fixture()[10];d["rows"][0]["upper_weight"]=1000001;yield 10,d
def examples():
 inputs={};ports={};steps=[];out={};source="loom 1;\nformula measurement_wave128;\n"
 for (name,op,ps,_),d,f in zip(OPS,fixture(),REF):
  for k,t in ps.items():key=name+"_"+k;inputs[key]=d[k];ports[key]=t;source+=f"input {key}: {t};\n"
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+name+"_"+k) for k in ps}}));out[name]=f(d)
 for name,op,ps,_ in OPS:source+=f"let {name} = {op}@1.0.0("+", ".join(k+"=$inputs."+name+"_"+k for k in ps)+");\n"
 for name,*_ in OPS:source+=f"output {name} = $steps.{name};\n"
 return inputs,dict(schema=1,name="measurement_wave128",inputs=ports,steps=steps,outputs={name:dict(ref="steps."+name) for name,*_ in OPS}),source,out
def main():
 inputs,formula,source,out=examples()
 if sys.argv[1:]==["--write-fixtures"]:
  for k,v in (("input.json",inputs),("formula.json",formula),("expected.json",out)):(P/k).write_text(json.dumps(v,indent=2)+"\n")
  (P/"formula.loom").write_text(source);return
 exact(inputs,json.loads((P/"input.json").read_text()));exact(formula,json.loads((P/"formula.json").read_text()));exact(out,json.loads((P/"expected.json").read_text()));assert source==(P/"formula.loom").read_text()
 tests=[(i,d,REF[i](d)) for i,d in cases()];assert len(tests)==118
 # Exhaustive three-row small integer positive-denominator weight boxes.
 intervals=list(itertools.combinations_with_replacement(range(3),2))
 for I in itertools.product(intervals,repeat=3):
  d=dict(rows=[dict(value=i-1,lower_weight=l,upper_weight=u) for i,(l,u) in enumerate(I)])
  w=weights(d);vals=[F(sum((i-1)*x for i,x in enumerate(v)),sum(v)) for v in itertools.product(*(range(l,u+1) for l,u in I)) if sum(v)]
  assert w["defined"]==bool(vals)
  if vals:assert F(w["lower"])==min(vals) and F(w["upper"])==max(vals)
 print(f"oracle-only {len(tests)} finite positives + bundle +216 exhaustive integer weight boxes; native {len(tests)}/{len(list(refusals()))} planned")
 if sys.argv[1:]==["--oracle-only"]:return
 if len(sys.argv)!=2:raise SystemExit("provide exact native binary")
 exe=str(Path(sys.argv[1]).resolve(strict=True))
 def call(*args):return subprocess.run([exe,*map(str,args)],capture_output=True,timeout=60)
 a=call("run-text",P/"formula.loom","--input",P/"input.json");b=call("run",P/"formula.json","--input",P/"input.json")
 assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout;exact(json.loads(a.stdout),out)
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);i=p/"input.json";j=p/"formula.json";l=p/"formula.loom"
  for ix,d,w,bad in [(x,y,z,False) for x,y,z in tests]+[(x,y,None,True) for x,y in refusals()]:
   name,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name="measurement128_"+name,inputs=ports,steps=[dict(id="result",use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.result")))))
   l.write_text("loom 1; formula measurement128_"+name+"; "+"".join("input "+k+": "+v+"; " for k,v in ports.items())+"let result = "+op+"@1.0.0("+", ".join(k+"=$inputs."+k for k in ports)+"); output result=$steps.result;\n");i.write_text(json.dumps(d))
   a=call("run-text",l,"--input",i);b=call("run",j,"--input",i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print("native dual DSL PASS")
if __name__=="__main__":main()
