"""Independent exact estimation, allocation and conditional rank calibration oracles."""
from fractions import Fraction as F
from itertools import product,combinations
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1748);lo,hi=-(1<<63),(1<<63)-1
names=["metrics.ratio_of_means_delta_variance_int","metrics.stratified_finite_population_mean_int","design.minimum_variance_stratified_allocation_int","metrics.split_conformal_symmetric_interval_int","design.audit_balanced_incomplete_block_int","design.audit_weighted_contrast_orthogonality_int"]
ports=[dict(rows="records"),dict(strata="records"),dict(strata="records",budget="int64"),dict(calibration="records",prediction="int64",alpha_numerator="int64",alpha_denominator="int64"),dict(treatments="int64",blocks="array"),dict(contrasts="array",weights="array")]
def rat(x):return dict(numerator=str(F(x).numerator),denominator=str(F(x).denominator))
def mean(a):return F(sum(a),len(a))
def var(a):return sum((x-mean(a))**2 for x in a)/(len(a)-1)
def ratio(rows):
 a=[r["numerator"] for r in rows];b=[r["denominator"] for r in rows];ma,mb=mean(a),mean(b);n=len(a);r=ma/mb if mb else None
 # Covariance expression for first-order variance, rather than residuals.
 s=var(a)+r*r*var(b)-2*r*sum((x-ma)*(y-mb) for x,y in zip(a,b))/(n-1) if mb else None
 return dict(count=n,mean_numerator=rat(ma),mean_denominator=rat(mb),defined=bool(mb),ratio=rat(r) if mb else None,residual_sample_variance=rat(s) if mb else None,delta_variance=rat(s/(n*mb*mb)) if mb else None)
def stratified(rows):
 N=sum(r["population"] for r in rows);mu=F();variance=F();out=[];defined=True
 for r in rows:
  a=r["samples"];n=len(a);p=r["population"];m=mean(a);mu+=F(p,N)*m;s=var(a) if n>1 else None;c=F(p,N)**2*(1-F(n,p))*s/n if n>1 else F() if n==p else None
  if c is None:defined=False
  else:variance+=c
  out.append(dict(population=p,sample_count=n,mean=rat(m),sample_variance=rat(s) if s is not None else None,variance_numerator_component=rat(c*N*N) if c is not None else None))
 return dict(total_population=str(N),mean=rat(mu),variance=rat(variance) if defined else None,variance_defined=defined,strata=out)
def alloc(rows,budget):
 N=sum(r["population"] for r in rows);best=None
 for a in product(*(range(r["min_sample"],r["max_sample"]+1) for r in rows)):
  if sum(a)!=budget:continue
  v=sum(F(r["population"],N)**2*(1-F(n,r["population"]))*F(r["variance_numerator"],r["variance_denominator"])/n for r,n in zip(rows,a))
  cand=v,a
  if best is None or cand<best:best=cand
 return dict(possible=best is not None,allocation=list(best[1]) if best else [],modeled_variance=rat(best[0]) if best else None)
def conformal(rows,p,a,b):
 n=len(rows);k=next(k for k in range(1,n+2) if F(k,n+1)>=1-F(a,b))
 s=sorted(abs(r["observed"]-r["predicted"]) for r in rows);q=s[k-1] if k<=n else None
 return dict(calibration_count=n,rank=k,finite=q is not None,radius=str(q) if q is not None else None,lower=str(p-q) if q is not None else None,upper=str(p+q) if q is not None else None)
def bibd(v,blocks):
 sizes=list(map(len,blocks));reps=[sum(i in r for r in blocks) for i in range(v)];pair=[[sum(i in r and j in r for r in blocks) if i!=j else 0 for j in range(v)] for i in range(v)];u=len(set(sizes))==1;w=len(set(reps))==1;p=len({pair[i][j] for i,j in combinations(range(v),2)})==1
 return dict(block_sizes=sizes,replications=reps,pair_counts=pair,uniform_block_size=u,uniform_replication=w,uniform_pair_count=p,balanced_incomplete=u and w and p and 2<=sizes[0]<v and pair[0][1]>0)
def contrasts(a,w):
 sums=[sum(x*y for x,y in zip(r,w)) for r in a];g=[[sum(x*y*z for x,y,z in zip(r,q,w)) for q in a] for r in a];c=all(x==0 for x in sums);o=all(g[i][j]==0 for i,j in combinations(range(len(a)),2));n=all(g[i][i]>0 for i in range(len(a)))
 return dict(weighted_sums=list(map(str,sums)),weighted_gram=[list(map(str,r)) for r in g],centered=c,pairwise_orthogonal=o,nonzero=n,valid_orthogonal_contrasts=c and o and n)
with tempfile.TemporaryDirectory() as tmp:
 p=Path(tmp);count=refusals=0
 def run(i,inp,reject=False):
  global count,refusals
  op=names[i]+"@1.0.0";ps=ports[i];j=p/"f.json";t=p/"f.loom";q=p/"in.json"
  j.write_text(json.dumps({"schema":1,"name":"probe","inputs":ps,"steps":[{"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in ps}}],"outputs":{"report":{"ref":"steps.r"}}}))
  t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ps.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ps)+");\noutput report=$steps.r;\n")
  q.write_text(json.dumps(inp));rs=[subprocess.run([cli,c,path,"--input",q],capture_output=True,timeout=20) for c,path in (("run",j),("run-text",t))]
  if reject:
   assert all(r.returncode and not r.stdout.strip() for r in rs),(i,inp,rs);refusals+=1;return
  assert all(not r.returncode for r in rs),(i,inp,[r.stderr for r in rs]);assert rs[0].stdout==rs[1].stdout;count+=1;return json.loads(rs[0].stdout)["report"]
 for _ in range(16):
  rows=[dict(numerator=rng.choice([lo,hi,-1,0,1]),denominator=rng.choice([lo,hi,-1,0,1])) for _ in range(rng.randrange(2,9))];assert run(0,dict(rows=rows))==ratio(rows)
  rows=[dict(population=rng.choice([n,n+1,hi]),samples=rng.choices([lo,hi,-1,0,1],k=n)) for n in [rng.randrange(1,7) for _ in range(rng.randrange(1,5))]];assert run(1,dict(strata=rows))==stratified(rows)
  rows=[]
  for _ in range(rng.randrange(1,5)):
   n=rng.randrange(1,7);low=rng.randrange(1,n+1);high=rng.randrange(low,n+1);rows.append(dict(population=n,variance_numerator=rng.choice([0,1,hi]),variance_denominator=rng.choice([1,2,hi]),min_sample=low,max_sample=high))
  budget=rng.randrange(1,sum(r["max_sample"] for r in rows)+2);assert run(2,dict(strata=rows,budget=budget))==alloc(rows,budget)
  rows=[dict(observed=rng.choice([lo,hi,-1,0,1]),predicted=rng.choice([lo,hi,-1,0,1])) for _ in range(rng.randrange(1,8))];p0=rng.choice([lo,hi,0]);b=rng.choice([2,3,hi]);a=rng.choice([1,b-1]);assert run(3,dict(calibration=rows,prediction=p0,alpha_numerator=a,alpha_denominator=b))==conformal(rows,p0,a,b)
  n=rng.randrange(2,8);blocks=[rng.sample(range(n),rng.randrange(1,n+1)) for _ in range(rng.randrange(1,8))];assert run(4,dict(treatments=n,blocks=blocks))==bibd(n,blocks)
  n,k=rng.randrange(1,8),rng.randrange(1,8);a=[rng.choices([lo,hi,-1,0,1],k=k) for _ in range(n)];w=rng.choices([1,2,hi],k=k);assert run(5,dict(contrasts=a,weights=w))==contrasts(a,w)
 rows=[dict(numerator=hi,denominator=lo)]*256;assert run(0,dict(rows=rows))==ratio(rows)
 rows=[dict(population=hi,samples=[lo,hi]*32)]*16;assert run(1,dict(strata=rows))==stratified(rows)
 rows=[dict(population=128,variance_numerator=1,variance_denominator=1,min_sample=1,max_sample=16)]*16;assert run(2,dict(strata=rows,budget=128))==dict(possible=True,allocation=[8]*16,modeled_variance=rat(F(1,128)-F(1,2048)))
 rows=[dict(observed=hi,predicted=lo)]*256;assert run(3,dict(calibration=rows,prediction=hi,alpha_numerator=1,alpha_denominator=257))==conformal(rows,hi,1,257)
 blocks=[list(range(32))]*128;assert run(4,dict(treatments=32,blocks=blocks))==bibd(32,blocks)
 a=[[hi]*32 for _ in range(32)];w=[hi]*32;assert run(5,dict(contrasts=a,weights=w))==contrasts(a,w)
 for i,inp in [(0,dict(rows=[dict(numerator=1,denominator=1)])),(0,dict(rows=[dict(numerator=1,denominator=1)]*257)),(1,dict(strata=[dict(population=1,samples=[1,2])])),(1,dict(strata=[dict(population=2,samples=[])])),(2,dict(strata=[dict(population=2,variance_numerator=-1,variance_denominator=1,min_sample=1,max_sample=2)],budget=1)),(2,dict(strata=[dict(population=2,variance_numerator=1,variance_denominator=1,min_sample=1,max_sample=3)],budget=1)),(3,dict(calibration=[dict(observed=1,predicted=0)],prediction=0,alpha_numerator=0,alpha_denominator=1)),(3,dict(calibration=[dict(observed=1,predicted=0)],prediction=0,alpha_numerator=1,alpha_denominator=1)),(4,dict(treatments=2,blocks=[[0,0]])),(4,dict(treatments=2,blocks=[[0,2]])),(4,dict(treatments=33,blocks=[[0]])),(5,dict(contrasts=[[1,2]],weights=[1])),(5,dict(contrasts=[[1]],weights=[0])),(5,dict(contrasts=[[1]*33],weights=[1]*33))]:run(i,inp,True)
 print(f"{count} exact, {refusals} whole refusals, both DSL forms")
