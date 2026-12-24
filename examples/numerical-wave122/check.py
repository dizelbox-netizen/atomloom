"""Independent bounded finite numerical references; synthetic inputs only."""
import itertools,math,json,sys,tempfile,subprocess,random
from fractions import Fraction as F
from pathlib import Path
P=Path(__file__).parent
OPS=[
("pchip","math.monotone_pchip_cubic_segments_int",dict(points="records"),"n122PCHIP"),
("quad","math.moment_matching_quadrature_weights_int",dict(nodes="array",moments="records"),"n122Quadrature"),
("rich","math.richardson_geometric_extrapolation_table_int",dict(samples="array",ratio="int64",order="int64"),"n122Richardson"),
("newton","math.polynomial_interval_newton_contractor_int",dict(coefficients="array",lower="int64",upper="int64"),"n122Newton"),
("minimax","metrics.finite_minimax_polynomial_approximation_int",dict(points="records",degree="int64"),"n122Minimax"),
("envelope","optimization.affine_parameter_lower_envelope_int",dict(lines="records",lower="int64",upper="int64"),"n122Envelope"),
("regret","optimization.minimum_worst_affine_parameter_regret_int",dict(lines="records",lower="int64",upper="int64"),"n122Regret"),
("morris","design.morris_declared_trajectory_effects_int",dict(trajectories="array"),"n122Morris"),
("sobol","design.balanced_product_grid_sobol_components_int",dict(levels="array",responses="array"),"n122Sobol"),
("shapley","design.weighted_dependent_explained_variance_shapley_int",dict(rows="records"),"n122Shapley"),
("coord","optimization.finite_grid_coordinate_descent_trace_int",dict(levels="array",objective="array",initial="array",max_sweeps="int64"),"n122Coordinate")]
def exact(a,b):
 assert type(a) is type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:exact(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):exact(x,y)
 else:assert a==b,(a,b)
def wire(a):return list(map(str,a))
def det(a):
 return sum((-1)**sum(p[i]>p[j] for i in range(len(p)) for j in range(i+1,len(p)))*math.prod(a[i][j] for i,j in enumerate(p)) for p in itertools.permutations(range(len(a))))
def solve(a,b):
 z=det(a)
 if not z:return None
 return [F(det([[b[i] if j==k else a[i][j] for j in range(len(b))] for i in range(len(b))]),z) for k in range(len(b))]
def pchip(d):
 p=d["points"];x=[v["x"] for v in p];y=[v["y"] for v in p];h=[b-a for a,b in zip(x,x[1:])];sec=[F(b-a,w) for a,b,w in zip(y,y[1:],h)];sgn=lambda v:(v>0)-(v<0)
 def endpoint(a,b,u,v):
  m= u+F(a,a+b)*(u-v)
  if sgn(m)!=sgn(u):return F(0)
  if sgn(u)!=sgn(v) and abs(m)>3*abs(u):return 3*u
  return m
 if len(x)==2:slopes=[sec[0]]*2
 else:
  slopes=[endpoint(h[0],h[1],sec[0],sec[1])]
  for i in range(1,len(x)-1):
   a,b=sec[i-1:i+1];alpha=F(2*h[i]+h[i-1],3*(h[i]+h[i-1]))
   slopes.append(1/(alpha/a+(1-alpha)/b) if a*b>0 else F(0))
  slopes.append(endpoint(h[-1],h[-2],sec[-1],sec[-2]))
 rows=[]
 for i,w in enumerate(h):
  # Recover coefficients from four endpoint value/derivative constraints.
  c=solve([[1,0,0,0],[0,1,0,0],[1,w,w*w,w**3],[0,1,2*w,3*w*w]],[y[i],slopes[i],y[i+1],slopes[i+1]])
  if sec[i]:
   for j in range(33):
    t=F(w*j,32);der=sum(k*c[k]*t**(k-1) for k in range(1,4));assert der*sec[i]>=0
  rows.append(dict(start=x[i],end=x[i+1],coefficients=wire(c)))
 return dict(slopes=wire(slopes),segments=rows)
def quad(d):
 nodes=d["nodes"];mom=[F(v["numerator"],v["denominator"]) for v in d["moments"]];w=[]
 # Integrate Lagrange cardinal polynomials against declared moment functional.
 for i,x in enumerate(nodes):
  poly=[F(1)]
  for j,y in enumerate(nodes):
   if i==j:continue
   p=[F(0)]*(len(poly)+1)
   for k,c in enumerate(poly):p[k]-=F(y,x-y)*c;p[k+1]+=c/F(x-y)
   poly=p
  w.append(sum(a*b for a,b in zip(poly,mom)))
 return dict(weights=wire(w),moment_residuals=wire(sum(c*x**k for c,x in zip(w,nodes))-v for k,v in enumerate(mom)))
def rich(d):
 a=d["samples"];r=d["ratio"];p=d["order"];rows=[]
 # Table entry equals interpolation at zero in z=h^p, using consecutive samples.
 for i in range(len(a)):
  row=[]
  for j in range(i+1):
   xs=[F(1,r**(p*k)) for k in range(i-j,i+1)]
   row.append(sum(F(a[i-j+k])*math.prod(-v/(x-v) for v in xs if v!=x) for k,x in enumerate(xs)))
  rows.append(row)
 return dict(table=[wire(x) for x in rows],estimate=str(rows[-1][-1]))
def newton(d):
 c=d["coefficients"];lo=F(d["lower"]);hi=F(d["upper"]);mid=(lo+hi)/2
 deriv=[k*c[k] for k in range(1,len(c))]
 a=b=F(0)
 for v in deriv[::-1]:
  q=[a*lo,a*hi,b*lo,b*hi];a=min(q)+v;b=max(q)+v
 f=sum(v*mid**i for i,v in enumerate(c));out=dict(derivative_lower=str(a),derivative_upper=str(b),midpoint_value=str(f),lower=str(lo),upper=str(hi),status="inconclusive")
 if a<=0<=b:return out
 z=sorted([mid-f/a,mid-f/b]);l=max(lo,z[0]);h=min(hi,z[1])
 out.update(status="excluded",lower=None,upper=None) if l>h else out.update(status="contracted",lower=str(l),upper=str(h))
 # Any tested exact rational zero must survive contraction.
 for j in range(41):
  t=lo+(hi-lo)*F(j,40)
  if sum(v*t**i for i,v in enumerate(c))==0:assert l<=t<=h
 return out
def minimax(d):
 p=d["points"];n=d["degree"]+1;x=[v["x"] for v in p];y=[v["y"] for v in p]
 cost=lambda c:max(abs(sum(v*t**k for k,v in enumerate(c))-u) for t,u in zip(x,y))
 a=solve([[t**k for k in range(n)] for t in x[:n]],y[:n]);assert a is not None
 if cost(a)==0:return dict(coefficients=wire(a),max_absolute_error="0")
 # Discrete Chebyshev alternation theorem for strictly ordered distinct nodes.
 opts=[]
 for ids in itertools.combinations(range(len(x)),n+1):
  for sign in (-1,1):
   z=solve([[x[i]**k for k in range(n)]+[sign*(-1)**j] for j,i in enumerate(ids)],[y[i] for i in ids])
   if z is not None and abs(z[-1])==cost(z[:-1]):opts.append((cost(z[:-1]),tuple(z[:-1])))
 v,c=min(opts);return dict(coefficients=wire(c),max_absolute_error=str(v))
def value(line,x):return line["slope"]*x+line["intercept"]
def winners(lines,x):
 vals=[value(l,x) for l in lines];m=min(vals);return m,[i for i,v in enumerate(vals) if v==m]
def envelope(d):
 a=d["lines"];lo=F(d["lower"]);hi=F(d["upper"]);ticks={lo,hi}
 for u,v in itertools.combinations(a,2):
  if u["slope"]!=v["slope"]:
   x=F(v["intercept"]-u["intercept"],u["slope"]-v["slope"])
   if lo<x<hi and value(u,x)==winners(a,x)[0]:ticks.add(x)
 t=sorted(ticks)
 return dict(points=[dict(at=str(x),value=str(winners(a,x)[0]),winners=winners(a,x)[1]) for x in t],open_segments=[dict(lower=str(x),upper=str(y),winners=winners(a,(x+y)/2)[1]) for x,y in zip(t,t[1:])])
def regret(d):
 a=d["lines"];lo=d["lower"];hi=d["upper"];rows=[];v=[]
 # Independent max over each affine pair, endpoint maximizers.
 for l in a:
  x=max(value(l,lo)-value(k,lo) for k in a);y=max(value(l,hi)-value(k,hi) for k in a);w=max(x,y);v.append(w);rows.append(dict(lower_regret=str(x),upper_regret=str(y),worst_regret=str(w)))
 return dict(candidates=rows,winners=[i for i,w in enumerate(v) if w==min(v)],minimax_regret=str(min(v)))
def morris(d):
 tr=d["trajectories"];n=len(tr[0])-1;eff=[[] for _ in range(n)]
 for path in tr:
  for a,b in zip(path,path[1:]):
   j=next(i for i,(v,w) in enumerate(zip(a["x"],b["x"])) if v!=w);eff[j].append(F(b["y"]-a["y"],b["x"][j]-a["x"][j]))
 out=[]
 for a in eff:
  mean=sum(a)/len(a);out.append(dict(effects=wire(a),mean=str(mean),mean_absolute=str(sum(map(abs,a))/len(a)),population_variance=str(sum((v-mean)**2 for v in a)/len(a))))
 return dict(factors=out)
def sobol(d):
 levels=d["levels"];y=d["responses"];xs=list(itertools.product(*(range(k) for k in levels)));N=len(y);dim=len(levels);g=F(sum(y),N);var=sum((v-g)**2 for v in y)/N
 # Direct ANOVA function decomposition on full points, then squared norm of each component.
 comp={0:[g]*N};rows=[];vs={0:F(0)}
 for mask in range(1,1<<dim):
  def key(x):return tuple(v for j,v in enumerate(x) if mask>>j&1)
  v=[]
  for x in xs:
   group=[u for z,u in zip(xs,y) if key(z)==key(x)]
   v.append(F(sum(group),len(group))-sum(a[len(v)] for k,a in comp.items() if k&mask==k))
  comp[mask]=v;z=sum(w*w for w in v)/N;vs[mask]=z
  rows.append(dict(mask=mask,variance=str(z),fraction=str(z/var) if var else None))
 return dict(variance=str(var),components=rows,first_order=[str(vs[1<<j]/var) if var else None for j in range(dim)],total_order=[str(sum(v for k,v in vs.items() if k>>j&1)/var) if var else None for j in range(dim)])
def shapley(d):
 a=d["rows"];dim=len(a[0]["levels"]);W=sum(x["weight"] for x in a);m=F(sum(x["weight"]*x["value"] for x in a),W);var=sum(x["weight"]*(x["value"]-m)**2 for x in a)/W
 def explained(s):
  z=F(0)
  for x in a:
   g=[v for v in a if all(x["levels"][j]==v["levels"][j] for j in s)]
   mu=F(sum(v["weight"]*v["value"] for v in g),sum(v["weight"] for v in g));z+=x["weight"]*(mu-m)**2
  return z/W
 cache={frozenset(s):explained(s) for k in range(dim+1) for s in itertools.combinations(range(dim),k)}
 v=[F(0)]*dim
 for p in itertools.permutations(range(dim)):
  s=frozenset()
  for j in p:t=s|{j};v[j]+=cache[t]-cache[s];s=t
 full=cache[frozenset(range(dim))]
 return dict(total_variance=str(var),explained_variance=str(full),residual_variance=str(var-full),attributions=wire(x/math.factorial(dim) for x in v))
def coord(d):
 levels=d["levels"];model=dict(zip(itertools.product(*(range(k) for k in levels)),d["objective"]));x=tuple(d["initial"]);trace=[dict(position=list(x),objective=model[x])];status="sweep_cap"
 for used in range(1,d["max_sweeps"]+1):
  old=x
  for j,k in enumerate(levels):
   best=min((x[:j]+(v,)+x[j+1:] for v in range(k)),key=lambda a:(model[a],a[j]))
   if model[best]<model[x]:x=best;trace.append(dict(position=list(x),objective=model[x]))
  if old==x:status="coordinate_stationary";break
 return dict(status=status,sweeps=used,trace=trace,final_position=list(x),objective=model[x])
REF=[pchip,quad,rich,newton,minimax,envelope,regret,morris,sobol,shapley,coord]
def fixture():
 pts=lambda xs,ys:[dict(x=x,y=y) for x,y in zip(xs,ys)]
 lines=[dict(slope=2,intercept=0),dict(slope=-1,intercept=3),dict(slope=0,intercept=1)]
 return [
 dict(points=pts([0,1,3,4],[0,2,3,3])),
 dict(nodes=[-1,0,1],moments=[dict(numerator=a,denominator=b) for a,b in [(2,1),(0,1),(2,3),(0,1),(2,5)]]),
 dict(samples=[20,8,5,4],ratio=2,order=1),
 dict(coefficients=[-2,0,1],lower=1,upper=2),
 dict(points=pts([-2,-1,0,1,2],[3,0,2,0,3]),degree=2),
 dict(lines=lines,lower=-1,upper=4),
 dict(lines=lines,lower=-1,upper=4),
 dict(trajectories=[[dict(x=[0,0],y=1),dict(x=[2,0],y=5),dict(x=[2,1],y=9)],[dict(x=[3,2],y=9),dict(x=[3,0],y=3),dict(x=[1,0],y=1)]]),
 dict(levels=[2,3],responses=[0,1,2,4,6,8]),
 dict(rows=[dict(levels=[0,0],value=1,weight=2),dict(levels=[1,1],value=5,weight=1),dict(levels=[1,1],value=7,weight=1),dict(levels=[0,1],value=2,weight=1)]),
 dict(levels=[2,3],objective=[5,3,4,2,4,1],initial=[0,0],max_sweeps=3)]
def examples():
 inputs={};ports={};steps=[];out={};source="loom 1;\nformula numerical_wave122;\n"
 for (name,op,ps,_),d,f in zip(OPS,fixture(),REF):
  for k,t in ps.items():key=name+"_"+k;inputs[key]=d[k];ports[key]=t;source+=f"input {key}: {t};\n"
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+name+"_"+k) for k in ps}}));out[name]=f(d)
 for name,op,ps,_ in OPS:source+=f"let {name} = {op}@1.0.0("+", ".join(k+"=$inputs."+name+"_"+k for k in ps)+");\n"
 for name,*_ in OPS:source+=f"output {name} = $steps.{name};\n"
 return inputs,dict(schema=1,name="numerical_wave122",inputs=ports,steps=steps,outputs={name:dict(ref="steps."+name) for name,*_ in OPS}),source,out
def cases():
 for i,d in enumerate(fixture()):yield i,d
 r=random.Random(122)
 for _ in range(10):
  pts=lambda x,y:[dict(x=a,y=b) for a,b in zip(x,y)]
  yield 0,dict(points=pts([0,1,3,6],[r.randrange(-4,5) for j in range(4)]))
  yield 1,dict(nodes=[-2,0,1],moments=[dict(numerator=r.randrange(-4,5),denominator=r.randrange(1,5)) for j in range(5)])
  yield 2,dict(samples=[r.randrange(-9,10) for j in range(4)],ratio=r.randrange(2,5),order=r.randrange(1,4))
  yield 3,dict(coefficients=[r.randrange(-5,6),r.randrange(-5,6),r.choice([-2,-1,1,2])],lower=-2,upper=3)
  yield 4,dict(points=pts([-2,-1,0,1,2],[r.randrange(-5,6) for j in range(5)]),degree=2)
  lines=[dict(slope=r.randrange(-3,4),intercept=r.randrange(-3,4)) for j in range(4)]
  yield 5,dict(lines=lines,lower=-2,upper=3);yield 6,dict(lines=lines,lower=-2,upper=3)
  yield 7,dict(trajectories=[[dict(x=[0,0],y=r.randrange(-5,6)),dict(x=[2,0],y=r.randrange(-5,6)),dict(x=[2,-1],y=r.randrange(-5,6))]])
  yield 8,dict(levels=[2,2,2],responses=[r.randrange(-3,4) for j in range(8)])
  yield 9,dict(rows=[dict(levels=[r.randrange(2),r.randrange(2),r.randrange(2)],value=r.randrange(-3,4),weight=r.randrange(1,4)) for j in range(6)])
  yield 10,dict(levels=[2,3],objective=[r.randrange(5) for j in range(6)],initial=[r.randrange(2),r.randrange(3)],max_sweeps=3)
 yield 0,dict(points=[dict(x=0,y=3),dict(x=3,y=1)])
 yield 4,dict(points=[dict(x=x,y=x*x) for x in range(-2,3)],degree=2)
 yield 4,dict(points=[dict(x=x,y=(x**4)%5) for x in range(-3,4)],degree=3)
 yield 8,dict(levels=[2,2],responses=[1]*4)
def refusals():
 for i,d in enumerate(fixture()):
  q=json.loads(json.dumps(d));q[next(iter(q))]=False;yield i,q
 yield 1,dict(nodes=[1,1],moments=[dict(numerator=1,denominator=1)]*2)
 yield 4,dict(points=[dict(x=0,y=1),dict(x=1,y=2)],degree=2)
 yield 10,dict(levels=[2,2],objective=[1,2,3,4],initial=[2,0],max_sweeps=1)
 yield 1,dict(nodes=list(range(9)),moments=[dict(numerator=1,denominator=1)]*9)
 yield 4,dict(points=[dict(x=0,y=1),dict(x=1,y=2)],degree=4)
 yield 8,dict(levels=[8,8,8],responses=[])
 yield 10,dict(levels=[8,8,8,8,8],objective=[],initial=[0]*5,max_sweeps=1)
def main():
 inputs,formula,source,out=examples()
 if sys.argv[1:]==["--write-fixtures"]:
  for k,v in (("input.json",inputs),("formula.json",formula),("expected.json",out)):(P/k).write_text(json.dumps(v,indent=2)+"\n")
  (P/"formula.loom").write_text(source);return
 exact(inputs,json.loads((P/"input.json").read_text()));exact(formula,json.loads((P/"formula.json").read_text()));exact(out,json.loads((P/"expected.json").read_text()));assert source==(P/"formula.loom").read_text()
 tests=[(i,d,REF[i](d)) for i,d in cases()];assert len(tests)==125
 print(f"oracle-only {len(tests)} finite positives + bundle; native {len(tests)}/{len(list(refusals()))} planned")
 if sys.argv[1:]==["--oracle-only"]:return
 if len(sys.argv)!=2:raise SystemExit("provide exact native binary")
 exe=str(Path(sys.argv[1]).resolve(strict=True))
 def call(*args):return subprocess.run([exe,*map(str,args)],capture_output=True,timeout=60)
 a=call("run-text",P/"formula.loom","--input",P/"input.json");b=call("run",P/"formula.json","--input",P/"input.json")
 assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout;exact(json.loads(a.stdout),out)
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);i=p/"input.json";j=p/"formula.json";l=p/"formula.loom"
  for ix,d,w,bad in [(x,y,z,False) for x,y,z in tests]+[(x,y,None,True) for x,y in refusals()]:
   name,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name="numerical122_"+name,inputs=ports,steps=[dict(id="result",use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.result")))))
   l.write_text("loom 1; formula numerical122_"+name+"; "+"".join("input "+k+": "+v+"; " for k,v in ports.items())+"let result = "+op+"@1.0.0("+", ".join(k+"=$inputs."+k for k in ports)+"); output result=$steps.result;\n");i.write_text(json.dumps(d))
   a=call("run-text",l,"--input",i);b=call("run",j,"--input",i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print("native dual DSL PASS")
if __name__=="__main__":main()
