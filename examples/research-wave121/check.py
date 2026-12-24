"""Exact independent finite-model oracles, synthetic only; native dual DSL optional."""
import collections,itertools,json,sys,tempfile,subprocess,random
from fractions import Fraction as F
from pathlib import Path
P=Path(__file__).parent
OPS=[
("ohlc","quality.aggregate_complete_ohlc_intervals_int",dict(rows="records",start="int64",end="int64",step="int64",width="int64"),"r121OHLC"),
("drawdown","metrics.ohlc_extremum_order_drawdown_envelope_int",dict(bars="records"),"r121Drawdown"),
("uniqueness","metrics.interval_average_inverse_concurrency_int",dict(intervals="records"),"r121Uniqueness"),
("folds","research.combinatorial_purged_group_fold_plan_int",dict(rows="records",groups="int64",test_groups="int64",embargo="int64"),"r121Folds"),
("block","metrics.finite_moving_block_mean_distribution_int",dict(samples="array",width="int64",blocks="int64"),"r121Block"),
("hac","metrics.bartlett_hac_mean_variance_int",dict(samples="array",lag="int64"),"r121HAC"),
("sign","metrics.block_sign_flip_absolute_sum_exact_int",dict(blocks="array"),"r121Sign"),
("lr","metrics.binary_likelihood_ratio_capital_path_int",dict(outcomes="array",null_probability="int64",alternative_probability="int64",scale="int64"),"r121LR"),
("mix","metrics.optimal_convex_two_prediction_squared_mix_int",dict(rows="records"),"r121Mix"),
("threshold","metrics.binary_discrete_threshold_loss_dominance_int",dict(rows="records",scale="int64"),"r121Threshold"),
("rps","metrics.ordered_categorical_ranked_probability_score_int",dict(rows="records",classes="int64",scale="int64"),"r121RPS")]
def exact(a,b):
 assert type(a) is type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:exact(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):exact(x,y)
 else:assert a==b,(a,b)
def ohlc(d):
 by={x["start"]:x for x in d["rows"]};w=d["width"];s=d["step"];out=[]
 for t in range(d["start"],d["end"],w):
  values=[by[x] for x in range(t,t+w,s) if x in by];full=len(values)==w//s
  out.append(dict(start=t,end=t+w,observed=len(values),expected=w//s,complete=full,ohlc=dict(open=values[0]["open"],high=max(x["high"] for x in values),low=min(x["low"] for x in values),close=values[-1]["close"]) if full else None))
 return dict(rows=out)
def drawdown(d):
 a=d["bars"];paths=[]
 for b in a:paths.append(([b[k] for k in ("open","high","low","close")],[b[k] for k in ("open","low","high","close")]))
 def dd(x):return max(x[i]-x[j] for j in range(len(x)) for i in range(j+1))
 vals=[dd(sum((list(p) for p in x),[])) for x in itertools.product(*paths)]
 rows=[]
 for i,p in enumerate(paths):
  prev=max((b["high"] for b in a[:i]),default=a[0]["open"])
  rows.append(dict(high_first=dd([prev]+p[0]),low_first=dd([prev]+p[1])))
 return dict(minimum_max_drawdown=min(vals),maximum_max_drawdown=max(vals),per_bar=rows)
def uniqueness(d):
 a=d["intervals"];rows=[]
 # direct unit-width expansion on small integer oracle fixtures
 for i,x in enumerate(a):
  z=sum(F(1,sum(y["start"]<=t<y["end"] for y in a)) for t in range(x["start"],x["end"]))
  rows.append(dict(ordinal=i,weight=str(z/(x["end"]-x["start"]))))
 return dict(rows=rows)
def folds(d):
 a=d["rows"];result=[]
 for groups in sorted(itertools.combinations(range(d["groups"]),d["test_groups"]),key=lambda g:sum(2**j for j in g)):
  test=[i for i,x in enumerate(a) if x["group"] in groups]
  bad=set(t for i in test for t in range(a[i]["start"],a[i]["end"]+d["embargo"]))
  tr=[];purge=[]
  for i,x in enumerate(a):
   if i not in test:(purge if any(t in bad for t in range(x["start"],x["end"])) else tr).append(i)
  result.append(dict(test_groups=list(groups),test=test,train=tr,purged=purge))
 return dict(folds=result)
def block(d):
 a=d["samples"];w=d["width"];windows=[a[i:i+w] for i in range(len(a)-w+1)]
 count=collections.Counter(F(sum(sum(x) for x in choice),w*d["blocks"]) for choice in itertools.product(windows,repeat=d["blocks"]));total=sum(count.values())
 return dict(total=total,distribution=[dict(mean=str(x),count=c,mass=str(F(c,total))) for x,c in sorted(count.items())])
def hac(d):
 a=d["samples"];n=len(a);mean=F(sum(a),n);x=[v-mean for v in a];lag=d["lag"]
 gamma=[sum(x[i]*x[i+k] for i in range(n-k))/n for k in range(lag+1)]
 # independent pairwise triangular kernel, not lag-weighted covariance sum.
 long=sum(x[i]*x[j]*F(max(0,lag+1-abs(i-j)),lag+1) for i in range(n) for j in range(n))/n
 return dict(mean=str(mean),autocovariances=list(map(str,gamma)),long_run_variance=str(long),mean_variance=str(long/n))
def sign(d):
 a=d["blocks"];obs=sum(sum(x) for x in a)
 vals=[sum(v for block,sgn in zip(a,choice) for v in [sgn*x for x in block]) for choice in itertools.product((-1,1),repeat=len(a))]
 e=sum(abs(v)>=abs(obs) for v in vals);return dict(observed_sum=obs,total=len(vals),extreme=e,two_sided_mass=str(F(e,len(vals))))
def lr(d):
 p=d["null_probability"];q=d["alternative_probability"];s=d["scale"];a=d["outcomes"];rows=[]
 for i in range(1,len(a)+1):
  ones=sum(a[:i]);zero=i-ones;rows.append(F(q,p)**ones*F(s-q,s-p)**zero)
 return dict(capital=list(map(str,rows)),peak=str(max([F(1)]+rows)))
def mix(d):
 a=d["rows"];delta=[x["left"]-x["right"] for x in a];target=[x["actual"]-x["right"] for x in a]
 f=lambda w:sum((y-w*x)**2 for x,y in zip(delta,target))
 if not any(delta):return dict(unique=False,left_weight=None,sse=str(f(F(0))))
 # quadratic coefficients from exact evaluations at -1,0,1, not direct dot products
 qa=(f(F(1))+f(F(-1))-2*f(F(0)))/2;qb=(f(F(1))-f(F(-1)))/2
 w=min([F(0),F(1)]+[x for x in [-qb/(2*qa)] if 0<=x<=1],key=f)
 return dict(unique=True,left_weight=str(w),sse=str(f(w)))
def threshold(d):
 a=d["rows"];s=d["scale"];rows=[];diff=[]
 for c in range(1,s+1):
  loss=[]
  for col in ("left","right"):
   false_positive=sum(x["actual"]==0 and x[col]>=c for x in a);false_negative=sum(x["actual"]==1 and x[col]<c for x in a)
   loss.append(F(false_positive*c+false_negative*(s-c),s*len(a)))
  diff.append(loss[0]-loss[1]);rows.append(dict(threshold=c,left_loss=str(loss[0]),right_loss=str(loss[1])))
 r="crossing" if min(diff)<0<max(diff) else "left_dominates" if min(diff)<0 else "right_dominates" if max(diff)>0 else "equal"
 return dict(profile=rows,relation=r)
def rps(d):
 a=d["rows"];s=d["scale"];n=d["classes"]
 # finite ordinal CDF distance, from direct distribution support.
 scores=[sum((sum(F(p,s) for j,p in enumerate(x["probabilities"]) if j<=k)-int(x["actual"]<=k))**2 for k in range(n-1))/(n-1) for x in a]
 return dict(scores=list(map(str,scores)),mean=str(sum(scores)/len(scores)))
REF=[ohlc,drawdown,uniqueness,folds,block,hac,sign,lr,mix,threshold,rps]
def fixture():
 def bar(s,o,h,l,c):return dict(start=s,end=s+1,open=o,high=h,low=l,close=c)
 return [
 dict(rows=[bar(0,4,6,3,5),bar(1,5,7,4,6),bar(3,6,8,5,7)],start=0,end=4,step=1,width=2),
 dict(bars=[dict(open=5,high=9,low=2,close=6),dict(open=6,high=10,low=4,close=8)]),
 dict(intervals=[dict(start=0,end=4),dict(start=2,end=6),dict(start=3,end=5)]),
 dict(rows=[dict(group=0,start=0,end=2),dict(group=1,start=2,end=4),dict(group=2,start=5,end=7),dict(group=2,start=8,end=9)],groups=3,test_groups=1,embargo=1),
 dict(samples=[1,2,4,8],width=2,blocks=2),
 dict(samples=[1,3,-2,4],lag=2),
 dict(blocks=[[1,2],[-1],[2,-1]]),
 dict(outcomes=[1,0,1,1],null_probability=2,alternative_probability=3,scale=4),
 dict(rows=[dict(actual=3,left=4,right=0),dict(actual=4,left=6,right=2)]),
 dict(rows=[dict(actual=0,left=1,right=3),dict(actual=1,left=3,right=2),dict(actual=1,left=1,right=4)],scale=4),
 dict(rows=[dict(actual=1,probabilities=[1,2,1]),dict(actual=2,probabilities=[0,1,3])],classes=3,scale=4)]
def examples():
 data=fixture();inputs={};ports={};steps=[];out={};source="loom 1;\nformula research_wave121;\n"
 for (name,op,ps,_),d,f in zip(OPS,data,REF):
  for k,t in ps.items():key=name+"_"+k;inputs[key]=d[k];ports[key]=t;source+=f"input {key}: {t};\n"
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+name+"_"+k) for k in ps}}))
  out[name]=f(d)
 for name,op,ps,_ in OPS:source+=f"let {name} = {op}@1.0.0("+", ".join(k+"=$inputs."+name+"_"+k for k in ps)+");\n"
 for name,*_ in OPS:source+=f"output {name} = $steps.{name};\n"
 return inputs,dict(schema=1,name="research_wave121",inputs=ports,steps=steps,outputs={name:dict(ref="steps."+name) for name,*_ in OPS}),source,out
def cases():
 for i,d in enumerate(fixture()):yield i,d
 r=random.Random(121)
 for _ in range(12):
  bars=[];raw=[]
  for i in range(4):
   o,c=r.randrange(-5,6),r.randrange(-5,6);h=max(o,c)+r.randrange(3);l=min(o,c)-r.randrange(3);b=dict(open=o,close=c,high=h,low=l);bars.append(b)
   if r.randrange(2):raw.append(dict(start=i,end=i+1,**b))
  yield 0,dict(rows=raw,start=0,end=4,step=1,width=2);yield 1,dict(bars=bars)
  iv=[dict(start=x,end=x+r.randrange(1,5)) for x in [r.randrange(-3,4) for i in range(5)]]
  yield 2,dict(intervals=iv)
  yield 3,dict(rows=[dict(group=i%3,**x) for i,x in enumerate(iv)],groups=3,test_groups=r.randrange(1,3),embargo=r.randrange(3))
  a=[r.randrange(-5,6) for i in range(5)];yield 4,dict(samples=a,width=r.randrange(1,6),blocks=2);yield 5,dict(samples=a,lag=r.randrange(5))
  yield 6,dict(blocks=[a[:2],a[2:]])
  yield 7,dict(outcomes=[r.randrange(2) for i in range(5)],null_probability=r.randrange(1,5),alternative_probability=r.randrange(6),scale=5)
  yield 8,dict(rows=[dict(actual=r.randrange(-5,6),left=r.randrange(-5,6),right=r.randrange(-5,6)) for i in range(4)])
  yield 9,dict(rows=[dict(actual=r.randrange(2),left=r.randrange(6),right=r.randrange(6)) for i in range(4)],scale=5)
  yield 10,dict(rows=[dict(actual=r.randrange(3),probabilities=[x,y,5-x-y]) for x,y in [(0,5),(2,1),(5,0)]],classes=3,scale=5)
 yield 8,dict(rows=[dict(actual=3,left=2,right=2)])
def refusals():
 for i,d in enumerate(fixture()):
  q=json.loads(json.dumps(d));key=next(iter(q));q[key]=False;yield i,q
 yield 0,dict(rows=[],start=0,end=5,step=1,width=2)
 yield 4,dict(samples=list(range(20)),width=1,blocks=16)
 yield 10,dict(rows=[dict(actual=0,probabilities=[1,1])],classes=2,scale=3)
def main():
 inputs,formula,source,out=examples()
 if sys.argv[1:]==["--write-fixtures"]:
  for k,v in (("input.json",inputs),("formula.json",formula),("expected.json",out)):(P/k).write_text(json.dumps(v,indent=2)+"\n")
  (P/"formula.loom").write_text(source);return
 exact(inputs,json.loads((P/"input.json").read_text()));exact(formula,json.loads((P/"formula.json").read_text()));exact(out,json.loads((P/"expected.json").read_text()));assert source==(P/"formula.loom").read_text()
 tests=[(i,d,REF[i](d)) for i,d in cases()]
 assert len(tests)==144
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
   name,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name="research121_"+name,inputs=ports,steps=[dict(id="result",use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.result")))))
   l.write_text("loom 1; formula research121_"+name+"; "+"".join("input "+k+": "+v+"; " for k,v in ports.items())+"let result = "+op+"@1.0.0("+", ".join(k+"=$inputs."+k for k in ports)+"); output result=$steps.result;\n");i.write_text(json.dumps(d))
   a=call("run-text",l,"--input",i);b=call("run",j,"--input",i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print("native dual DSL PASS")
if __name__=="__main__":main()
