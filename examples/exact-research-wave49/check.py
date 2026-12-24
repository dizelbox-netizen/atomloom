"""Independent exact medians, replacement enumeration, cluster allocations, covariance."""
from fractions import Fraction as F
from itertools import product,combinations
from statistics import median
from pathlib import Path
import json,random,subprocess,sys,tempfile
names=["metrics.siegel_repeated_median_regression_int","metrics.replacement_contamination_quantile_bounds_int","metrics.cluster_randomization_pooled_mean_exact_int","metrics.cuped_covariate_adjusted_contrast_int"]
ports=[dict(rows="records"),dict(values="array",replacements="int64",numerator="int64",denominator="int64",support_lower="int64",support_upper="int64"),dict(clusters="records"),dict(rows="records")]
ids=["siegel","replacement","cluster_randomization","cuped"]
def rat(x):
 x=F(x);return dict(numerator=str(x.numerator),denominator=str(x.denominator))
def siegel(rows):
 n=len(rows);per=[[] for _ in rows];pairs=0
 for (i,a),(j,b) in combinations(enumerate(rows),2):
  if a["x"]!=b["x"]:
   s=F(b["y"]-a["y"],b["x"]-a["x"]);per[i].append(s);per[j].append(s);pairs+=1
 slope=median([median(a) for a in per]);intercept=median([r["y"]-slope*r["x"] for r in rows])
 return dict(sample_count=n,usable_unordered_pairs=pairs,slope=rat(slope),intercept=rat(intercept))
def replacement(values,replacements,numerator,denominator,support_lower,support_upper):
 n=len(values);rank=(n*numerator+denominator-1)//denominator;k=replacements;q=lambda xs:sorted(xs)[rank-1]
 ordered=sorted(values);lower=q(ordered[:n-k]+[support_lower]*k);upper=q(ordered[k:]+[support_upper]*k)
 if n<=7:
  trials=[]
  for m in range(k+1):
   for selected in combinations(range(n),m):
    for endpoints in product((support_lower,support_upper),repeat=m):
     changed=values[:]
     for at,v in zip(selected,endpoints):changed[at]=v
     trials.append(q(changed))
  assert (lower,upper)==(min(trials),max(trials))
 return dict(sample_count=n,replacements=k,rank=rank,observed=q(values),lower=lower,upper=upper)
def cluster(clusters):
 n=len(clusters);active={i for i,g in enumerate(clusters) if g["treated"]}
 def gap(chosen):
  a=[v for i in chosen for v in clusters[i]["values"]];b=[v for i in range(n) if i not in chosen for v in clusters[i]["values"]]
  return F(sum(a),len(a))-F(sum(b),len(b)),len(a),len(b)
 observed,a,b=gap(active);trials=[gap(set(c))[0] for c in combinations(range(n),len(active))];extreme=sum(abs(v)>=abs(observed) for v in trials)
 return dict(cluster_count=n,treated_cluster_count=len(active),sample_count=a+b,treated_sample_count=a,control_sample_count=b,observed_treated_minus_control_mean=rat(observed),assignment_count=len(trials),two_sided_extreme_count=extreme,conditional_randomization_p=rat(F(extreme,len(trials))))
def mean(a):return F(sum(a),len(a))
def pair_variance(a):return F(sum((x-y)**2 for x,y in combinations(a,2)),len(a)*(len(a)-1))
def cuped(rows):
 x=[r["pre"] for r in rows];y=[r["post"] for r in rows]
 theta=F(sum((x[i]-x[j])*(y[i]-y[j]) for i,j in combinations(range(len(x)),2)),sum((u-v)**2 for u,v in combinations(x,2)))
 xm=mean(x);adjusted=[b-theta*(a-xm) for a,b in zip(x,y)];out=[];raw=[];adj=[]
 for group in (False,True):
  r=[v for v,q in zip(y,rows) if q["treated"]==group];a=[v for v,q in zip(adjusted,rows) if q["treated"]==group]
  raw.append(mean(r));adj.append(mean(a));out.append(dict(treated=group,sample_count=len(r),raw_mean=rat(raw[-1]),adjusted_mean=rat(adj[-1]),raw_sample_variance=rat(pair_variance(r)),adjusted_sample_variance=rat(pair_variance(a))))
 return dict(sample_count=len(rows),pooled_pre_mean=rat(xm),theta=rat(theta),raw_treated_minus_control_mean=rat(raw[1]-raw[0]),adjusted_treated_minus_control_mean=rat(adj[1]-adj[0]),arms=out)
def xy(x,y):return dict(x=x,y=y)
def cu(t,x,y):return dict(treated=t,pre=x,post=y)
def cl(t,v):return dict(treated=t,values=v)
samples=[dict(rows=[xy(0,0),xy(1,2),xy(2,4),xy(3,30),xy(4,8)]),dict(values=[2,4,6,10,20],replacements=1,numerator=1,denominator=2,support_lower=0,support_upper=30),dict(clusters=[cl(True,[4,6]),cl(False,[1]),cl(True,[8]),cl(False,[2,3,4])]),dict(rows=[cu(False,0,1),cu(False,1,3),cu(True,2,7),cu(True,3,8)])]
oracles=[siegel,replacement,cluster,cuped]
bad=[
 (0,dict(rows=[xy(1,2)])),(0,dict(rows=[xy(1,2),xy(1,3)])),(0,dict(rows=[xy(True,1),xy(2,3)])),(0,dict(rows=[xy(0,1)]*129)),
 (1,dict(values=[],replacements=0,numerator=1,denominator=2,support_lower=0,support_upper=1)),(1,dict(values=[1,2],replacements=-1,numerator=1,denominator=2,support_lower=0,support_upper=2)),(1,dict(values=[1,2],replacements=3,numerator=1,denominator=2,support_lower=0,support_upper=2)),(1,dict(values=[1,2],replacements=1,numerator=0,denominator=2,support_lower=0,support_upper=2)),(1,dict(values=[1,3],replacements=1,numerator=1,denominator=2,support_lower=0,support_upper=2)),(1,dict(values=[1,2],replacements=1,numerator=3,denominator=2,support_lower=0,support_upper=2)),
 (2,dict(clusters=[cl(True,[1]),cl(True,[2])])),(2,dict(clusters=[cl(True,[]),cl(False,[2])])),(2,dict(clusters=[cl(1,[1]),cl(False,[2])])),(2,dict(clusters=[cl(True,[1])]*16+[cl(False,[2])])),(2,dict(clusters=[cl(True,[1]*256)]*4+[cl(False,[2])])),
 (3,dict(rows=[cu(False,0,1),cu(False,1,2),cu(True,2,3)])),(3,dict(rows=[cu(False,1,1),cu(False,1,2),cu(True,1,3),cu(True,1,4)])),(3,dict(rows=[cu(False,0,1),cu(False,1,1),cu(False,2,2),cu(True,3,3)])),(3,dict(rows=[cu(1,0,1),cu(False,1,2),cu(True,2,3),cu(True,3,4)])),(3,dict(rows=[cu(False,0,1),cu(True,1,2)]*257))]
def bundle():
 inputs={};data={};steps=[];outputs={};lines=["loom 1;","formula research_wave49;"]
 for ident,ps,inp in zip(ids,ports,samples):
  for k,v in ps.items():
   key=ident+"_"+k;inputs[key]=v;data[key]=inp[k];lines.append(f"input {key}: {v};")
 for ident,op,ps in zip(ids,names,ports):
  op+="@1.0.0";step=dict(id=ident,use=op);step["with"]={k:dict(ref="inputs."+ident+"_"+k) for k in ps};steps.append(step);outputs[ident]=dict(ref="steps."+ident)
  lines.append(f"let {ident} = {op}("+", ".join(f"{k} = $inputs.{ident}_{k}" for k in ps)+");")
 lines.extend(f"output {ident} = $steps.{ident};" for ident in ids)
 return dict(schema=1,name="research_wave49",inputs=inputs,steps=steps,outputs=outputs),"\n".join(lines)+"\n",data,{ident:f(**s) for ident,f,s in zip(ids,oracles,samples)}
def main():
 cli=Path(sys.argv[1]).resolve(strict=True);rng=random.Random(194849);lo,hi=-(1<<63),(1<<63)-1;count=refusals=0
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);j=p/"f.json";t=p/"f.loom";q=p/"input.json"
  def run(i,inp,reject=False):
   nonlocal count,refusals
   op=names[i]+"@1.0.0";ps=ports[i];step=dict(id="r",use=op);step["with"]={k:dict(ref="inputs."+k) for k in ps}
   j.write_text(json.dumps(dict(schema=1,name="probe",inputs=ps,steps=[step],outputs=dict(report=dict(ref="steps.r")))))
   t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ps.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ps)+");\noutput report=$steps.r;\n")
   q.write_text(json.dumps(inp))
   rs=[subprocess.run([cli,c,f,"--input",q],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for c,f in (("run",j),("run-text",t))]
   if reject:
    assert all(r.returncode==1 and not r.stdout.strip() for r in rs),(i,inp,[(r.returncode,r.stderr,r.stdout) for r in rs]);refusals+=1;return
   assert all(not r.returncode and not r.stderr for r in rs),(i,inp,[r.stderr for r in rs]);assert rs[0].stdout==rs[1].stdout
   observed=json.loads(rs[0].stdout)["report"];assert observed==oracles[i](**inp),(i,inp,observed,oracles[i](**inp));count+=1
  for i,s in enumerate(samples):run(i,s)
  for _ in range(10):
   x=[lo,hi]+[rng.choice([lo,0,hi,1]) for _ in range(rng.randrange(1,7))];run(0,dict(rows=[xy(v,rng.choice([lo,hi,-7,0])) for v in x]))
   n=rng.randrange(1,8);d=rng.choice([2,7,hi]);run(1,dict(values=[rng.choice([lo,hi,0,3,-5]) for _ in range(n)],replacements=rng.randrange(n+1),numerator=rng.choice([1,d]),denominator=d,support_lower=lo,support_upper=hi))
   n=rng.randrange(2,8);treated_count=rng.randrange(1,n);run(2,dict(clusters=[cl(i<treated_count,[rng.choice([lo,hi,-10,0,3]) for _ in range(rng.randrange(1,5))]) for i in range(n)]))
   n=rng.randrange(4,11);rows=[cu(False,lo,hi),cu(False,hi,lo),cu(True,lo,0),cu(True,hi,1)]+[cu(rng.choice([False,True]),rng.choice([lo,hi,0]),rng.choice([lo,hi,0])) for _ in range(n-4)];run(3,dict(rows=rows))
  ext=[dict(rows=[xy(lo,hi),xy(hi,lo)]*64),dict(values=[lo,hi]*2048,replacements=4096,numerator=hi-1,denominator=hi,support_lower=lo,support_upper=hi),dict(clusters=[cl(i<8,[hi if i%2 else lo]) for i in range(16)]),dict(rows=[cu(False,lo,hi),cu(False,hi,lo),cu(True,lo,hi),cu(True,hi,lo)]*128)]
  for i,s in enumerate(ext):run(i,s)
  for i,s in bad:run(i,s,True)
  here=Path(__file__).parent;portable,text,inp,expected=bundle()
  assert json.loads((here/"formula.json").read_text())==portable and (here/"formula.loom").read_text()==text
  assert json.loads((here/"input.json").read_text())==inp and json.loads((here/"expected.json").read_text())==expected
  rs=[subprocess.run([cli,c,here/f,"--input",here/"input.json"],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for c,f in (("run","formula.json"),("run-text","formula.loom"))]
  assert all(r.returncode==0 and not r.stderr for r in rs) and rs[0].stdout==rs[1].stdout and json.loads(rs[0].stdout)==expected
 print(f"{count} exact, {refusals} whole refusals both DSL and four-atom bundle")
if __name__=="__main__":main()
