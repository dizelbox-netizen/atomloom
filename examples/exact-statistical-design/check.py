"""Independent rational covariance, regression, paired-table and group test oracles."""
from fractions import Fraction as F
from itertools import combinations
from math import factorial
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1688);lo,hi=-(1<<63),(1<<63)-1
names=["metrics.partial_autocorrelation_sequence_int","math.local_polynomial_derivative_weights_int","metrics.bowker_symmetry_statistic_int","metrics.stuart_maxwell_marginal_homogeneity_int","metrics.welch_one_way_anova_statistic_int","metrics.brown_forsythe_dispersion_statistic_int"]
ports=[dict(samples="array",max_lag="int64"),dict(nodes="array",at="int64",degree="int64",order="int64"),dict(counts="array"),dict(counts="array"),dict(groups="array"),dict(groups="array")]
def rat(x):return dict(numerator=str(F(x).numerator),denominator=str(F(x).denominator))
def read(x):return F(int(x["numerator"]),int(x["denominator"]))
def mean(a):return F(sum(a),len(a))
def solve(a,b):
 q=[list(map(F,r))+[F(v)] for r,v in zip(a,b)];n=len(a[0]);piv=[];row=0
 for j in range(n):
  p=next((i for i in range(row,len(q)) if q[i][j]),None)
  if p is None:continue
  q[row],q[p]=q[p],q[row];v=q[row][j];q[row]=[x/v for x in q[row]]
  for i in range(len(q)):
   if i!=row:
    v=q[i][j];q[i]=[a-v*b for a,b in zip(q[i],q[row])]
  piv.append(j);row+=1
 assert not any(r[-1] for r in q[row:])
 x=[F() for _ in range(n)]
 for i,j in enumerate(piv):x[j]=q[i][-1]
 return x,len(piv)
def pacf(a,k):
 mu=mean(a);a=[x-mu for x in a];g=[sum(a[j]*a[j-i] for j in range(i,len(a)))/len(a) for i in range(k+1)];out=[]
 for i in range(1,k+1):
  if not g[0]:out.append(dict(lag=i,partial_autocorrelation=None,prediction_variance=None));continue
  x,_=solve([[g[abs(j-l)] for l in range(i)] for j in range(i)],g[1:i+1]);v=g[0]-sum(v*c for v,c in zip(x,g[1:i+1]));out.append(dict(lag=i,partial_autocorrelation=rat(x[-1]),prediction_variance=rat(v)))
 return out
def stencil_check(nodes,at,d,o,out):
 w=list(map(read,out));z=[x-at for x in nodes];assert len(w)==len(z);assert all(sum(v*x**k for v,x in zip(w,z))==(factorial(o) if k==o else 0) for k in range(d+1))
 # Minimum-norm member lies in column span of design; check interpolating polynomial using first d+1 nodes.
 c,_=solve([[x**k for k in range(d+1)] for x in z[:d+1]],w[:d+1]);assert all(sum(v*x**k for k,v in enumerate(c))==y for x,y in zip(z,w))
def bowker(a):
 terms=[F((a[i][j]-a[j][i])**2,a[i][j]+a[j][i]) for i,j in combinations(range(len(a)),2) if a[i][j]+a[j][i]]
 return dict(degrees_freedom=len(terms),statistic=rat(sum(terms)) if terms else None)
def stuart(a):
 n=len(a);d=[sum(a[i])-sum(c[i] for c in a) for i in range(n)];v=[[-a[i][j]-a[j][i] if j!=i else sum(a[i][k]+a[k][i] for k in range(n) if k!=i) for j in range(n)] for i in range(n)]
 x,r=solve(v,d);return dict(degrees_freedom=r,marginal_differences=list(map(str,d)),statistic=rat(sum(xi*di for xi,di in zip(x,d))) if r else None)
def welch(a):
 k=len(a);m=list(map(mean,a));v=[sum((x-mu)**2 for x in r)/(len(r)-1) for r,mu in zip(a,m)];groups=[dict(count=len(r),mean=rat(mu),sample_variance=rat(s)) for r,mu,s in zip(a,m,v)]
 if not all(v):return dict(defined=False,df_numerator=k-1,df_denominator=None,statistic=None,groups=groups)
 w=[len(r)/s for r,s in zip(a,v)];gm=sum(x*y for x,y in zip(w,m))/sum(w);adj=sum((1-x/sum(w))**2/(len(r)-1) for x,r in zip(w,a));f=sum(x*(y-gm)**2 for x,y in zip(w,m))/(k-1)/(1+F(2*(k-2),k*k-1)*adj)
 return dict(defined=True,df_numerator=k-1,df_denominator=rat(F(k*k-1,3)/adj),statistic=rat(f),groups=groups)
def brown(a):
 med=[mean(sorted(r)[(len(r)-1)//2:len(r)//2+1]) for r in a];z=[[abs(x-v) for x in r] for r,v in zip(a,med)];m=list(map(mean,z));gm=mean([v for r in z for v in r]);k=len(z);n=sum(map(len,z));between=sum(len(r)*(mu-gm)**2 for r,mu in zip(z,m));within=sum((v-mu)**2 for r,mu in zip(z,m) for v in r)
 return dict(df_numerator=k-1,df_denominator=n-k,ss_between=rat(between),ss_within=rat(within),statistic=rat(between*(n-k)/(within*(k-1))) if within else None,groups=[dict(count=len(r),median=rat(v),mean_absolute_deviation=rat(mu)) for r,v,mu in zip(a,med,m)])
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
  a=rng.choices([lo,hi,-1,0,1],k=rng.randrange(2,14));k=rng.randrange(1,len(a));assert run(0,dict(samples=a,max_lag=k))==pacf(a,k)
  nodes=rng.sample([lo,hi,*range(-8,9)],rng.randrange(1,9));at=rng.choice([lo,hi,0]);d=rng.randrange(min(7,len(nodes)));o=rng.randrange(d+1);stencil_check(nodes,at,d,o,run(1,dict(nodes=nodes,at=at,degree=d,order=o)))
  n=rng.randrange(2,6);a=[rng.choices([0,1,2,hi],k=n) for _ in range(n)];assert run(2,dict(counts=a))==bowker(a);assert run(3,dict(counts=a))==stuart(a)
  a=[rng.choices([lo,hi,-1,0,1],k=rng.randrange(2,8)) for _ in range(rng.randrange(2,6))];assert run(4,dict(groups=a))==welch(a);assert run(5,dict(groups=a))==brown(a)
 a=[hi]*256;assert run(0,dict(samples=a,max_lag=16))==pacf(a,16)
 nodes=list(range(16));stencil_check(nodes,lo,6,6,run(1,dict(nodes=nodes,at=lo,degree=6,order=6)))
 a=[[hi]*16 for _ in range(16)];assert run(2,dict(counts=a))==bowker(a);assert run(3,dict(counts=a))==stuart(a)
 a=[[lo,hi]*32 for _ in range(16)];assert run(4,dict(groups=a))==welch(a);assert run(5,dict(groups=a))==brown(a)
 for i,inp in [(0,dict(samples=[1],max_lag=1)),(0,dict(samples=[1]*20,max_lag=17)),(0,dict(samples=[1]*257,max_lag=1)),(1,dict(nodes=[1,1],at=0,degree=1,order=1)),(1,dict(nodes=[1,2],at=0,degree=2,order=1)),(1,dict(nodes=list(range(9)),at=0,degree=7,order=1)),(2,dict(counts=[[1,2]])),(2,dict(counts=[[1,-1],[0,1]])),(3,dict(counts=[[1,2],[3]])),(3,dict(counts=[[1]*17]*17)),(4,dict(groups=[[1],[2,3]])),(4,dict(groups=[[1,2]])),(5,dict(groups=[[1,2],[1]])),(5,dict(groups=[[1]*65,[1,2]]))]:run(i,inp,True)
 print(f"{count} exact, {refusals} whole refusals, both DSL forms")
