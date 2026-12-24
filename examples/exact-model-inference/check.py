"""Independent finite model and statistical oracles, exact arithmetic."""
from fractions import Fraction as F
from math import comb,factorial,prod
from itertools import product
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1628);lo,hi=-(1<<63),(1<<63)-1
names=["math.affine_ode_rk4_steps_int","math.discrete_lyapunov_solve_int","metrics.repeated_measures_anova_statistic_int","probability.fisher_noncentral_hypergeometric_pmf_int","probability.categorical_bayes_update_int","probability.hidden_markov_viterbi_int"]
ports=[dict(matrix="array",offset="array",initial="array",numerator="int64",denominator="int64",steps="int64"),dict(matrix="array",rhs="array"),dict(blocks="array"),dict(population="int64",successes="int64",draws="int64",odds_numerator="int64",odds_denominator="int64"),dict(rows="records"),dict(initial_weights="array",transition_weights="array",emission_weights="array",observations="array")]
def rat(x):return dict(numerator=str(F(x).numerator),denominator=str(F(x).denominator))
def read(x):return F(int(x["numerator"]),int(x["denominator"]))
def mul(a,b):return [[sum(x*y for x,y in zip(r,c)) for c in zip(*b)] for r in a]
def trans(a):return list(map(list,zip(*a)))
def rk4(a,b,x,n,d,steps):
 # For autonomous affine ODE, RK4 equals fourth-degree Taylor polynomial of augmented matrix.
 h=F(n,d);m=[r+[v] for r,v in zip(a,b)]+[[0]*(len(x)+1)];x=list(map(F,x))+[F(1)];out=[]
 for t in range(steps+1):
  out.append(dict(step=t,time=rat(t*h),values=list(map(rat,x[:-1]))))
  q=x[:];s=x[:]
  for k in range(1,5):
   q=[sum(v*z for v,z in zip(r,q)) for r in m];s=[u+h**k/factorial(k)*v for u,v in zip(s,q)]
  x=s
 return out
def rank(a):
 a=[list(map(F,r)) for r in a];r=0
 for j in range(len(a[0])):
  p=next((i for i in range(r,len(a)) if a[i][j]),None)
  if p is None:continue
  a[r],a[p]=a[p],a[r];pivot=a[r][j];a[r]=[x/pivot for x in a[r]]
  for i in range(r+1,len(a)):
   k=a[i][j];a[i]=[x-k*y for x,y in zip(a[i],a[r])]
  r+=1
 return r
def lyap_check(a,b,out):
 n=len(a);q=[[int(i==k and j==l)-a[i][k]*a[j][l] for k in range(n) for l in range(n)] for i in range(n) for j in range(n)];r=rank(q);aug=rank([row+[v] for row,v in zip(q,[v for row in b for v in row])])
 expected="unique" if r==n*n else ("inconsistent" if aug>r else "nonunique")
 assert out["status"]==expected
 if expected=="unique":
  x=[list(map(read,r)) for r in out["solution"]];axa=mul(mul(a,x),trans(a));assert [[x[i][j]-axa[i][j] for j in range(n)] for i in range(n)]==b
 else:assert out["solution"] is None
def anova(a):
 n,k=len(a),len(a[0]);gm=F(sum(map(sum,a)),n*k);rm=[F(sum(r),k) for r in a];cm=[F(sum(c),n) for c in zip(*a)]
 t=sum((x-gm)**2 for r in a for x in r);bs=k*sum((x-gm)**2 for x in rm);ts=n*sum((x-gm)**2 for x in cm);es=sum((x-rm[i]-cm[j]+gm)**2 for i,r in enumerate(a) for j,x in enumerate(r));dt,de=k-1,(n-1)*(k-1)
 return dict(blocks=n,treatments=k,ss_total=rat(t),ss_blocks=rat(bs),ss_treatments=rat(ts),ss_error=rat(es),df_treatment=dt,df_error=de,statistic=rat(ts/dt/(es/de)) if es else None)
def fisher(n,s,d,p,q):
 w=[(k,comb(s,k)*comb(n-s,d-k)*F(p,q)**k) for k in range(max(0,d-(n-s)),min(d,s)+1)];z=sum(v for k,v in w);return [dict(successes=k,probability=rat(v/z)) for k,v in w]
def bayes(rows):
 p=[F(r["prior_weight"],sum(z["prior_weight"] for z in rows)) for r in rows];j=[x*F(r["likelihood_numerator"],r["likelihood_denominator"]) for x,r in zip(p,rows)];z=sum(j)
 return dict(defined=bool(z),evidence_probability=rat(z),categories=[dict(category=i,prior=rat(x),joint=rat(y),posterior=rat(y/z) if z else None) for i,(x,y) in enumerate(zip(p,j))])
def viterbi(p,t,g,o):
 norm=lambda r:[F(x,sum(r)) for x in r]
 p=norm(p);t=list(map(norm,t));g=list(map(norm,g));best=None
 for path in product(range(len(p)),repeat=len(o)):
  mass=p[path[0]]*g[path[0]][o[0]]*prod(t[a][b]*g[b][v] for a,b,v in zip(path,path[1:],o[1:]))
  if best is None or mass>best[0]:best=mass,path
 mass,path=best;return dict(defined=bool(mass),joint_probability=rat(mass),states=list(path) if mass else [])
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
  k=rng.randrange(1,4);a=[rng.choices([lo,hi,-1,0,1],k=k) for _ in range(k)];b=rng.choices([lo,hi,-1,0,1],k=k);x=rng.choices([lo,hi,-1,0,1],k=k);d=rng.choice([1,3,hi]);n=rng.choice([1,d]);steps=rng.randrange(0,5);assert run(0,dict(matrix=a,offset=b,initial=x,numerator=n,denominator=d,steps=steps))==rk4(a,b,x,n,d,steps)
  n=rng.randrange(1,4);a=[rng.choices([-2,-1,0,1,2],k=n) for _ in range(n)];b=[rng.choices([lo,hi,-1,0,1],k=n) for _ in range(n)];lyap_check(a,b,run(1,dict(matrix=a,rhs=b)))
  n,k=rng.randrange(2,8),rng.randrange(2,6);a=[rng.choices([lo,hi,-1,0,1],k=k) for _ in range(n)];assert run(2,dict(blocks=a))==anova(a)
  n=rng.randrange(0,25);s=rng.randrange(n+1);d=rng.randrange(n+1);u,v=rng.choice([1,2,hi]),rng.choice([1,2,hi]);assert run(3,dict(population=n,successes=s,draws=d,odds_numerator=u,odds_denominator=v))==fisher(n,s,d,u,v)
  rows=[dict(prior_weight=rng.choice([0,1,hi]),likelihood_numerator=rng.randrange(4),likelihood_denominator=3) for _ in range(rng.randrange(1,9))];rows[0]["prior_weight"]=1;assert run(4,dict(rows=rows))==bayes(rows)
  n,k=rng.randrange(1,4),rng.randrange(1,5);p0=rng.choices([0,1,2,hi],k=n);p0[0]=1;t=[rng.choices([0,1,2,hi],k=n) for _ in range(n)];g=[rng.choices([0,1,2,hi],k=k) for _ in range(n)];t=[r if sum(r) else [1]*n for r in t];g=[r if sum(r) else [1]*k for r in g];o=rng.choices(range(k),k=rng.randrange(1,6));assert run(5,dict(initial_weights=p0,transition_weights=t,emission_weights=g,observations=o))==viterbi(p0,t,g,o)
 a=[[0]*6 for _ in range(6)];b=[hi]*6;x=[lo]*6;assert run(0,dict(matrix=a,offset=b,initial=x,numerator=1,denominator=hi,steps=8))==rk4(a,b,x,1,hi,8)
 a=[[int(i==j) for j in range(4)] for i in range(4)];b=[[0]*4 for _ in range(4)];lyap_check(a,b,run(1,dict(matrix=a,rhs=b)))
 a=[[hi]*16 for _ in range(128)];assert run(2,dict(blocks=a))==anova(a)
 assert run(3,dict(population=128,successes=64,draws=64,odds_numerator=hi,odds_denominator=hi-1))==fisher(128,64,64,hi,hi-1)
 rows=[dict(prior_weight=hi,likelihood_numerator=1,likelihood_denominator=hi)]*128;assert run(4,dict(rows=rows))==bayes(rows)
 p0=[1]*6;t=[[int(i==j) for j in range(6)] for i in range(6)];g=[[1]*8 for _ in range(6)];o=[0]*16;assert run(5,dict(initial_weights=p0,transition_weights=t,emission_weights=g,observations=o))==dict(defined=True,joint_probability=rat(F(1,6*8**16)),states=[0]*16)
 for i,inp in [(0,dict(matrix=[[1]],offset=[0],initial=[0],numerator=0,denominator=1,steps=1)),(0,dict(matrix=[[1]],offset=[0],initial=[0],numerator=1,denominator=1,steps=9)),(1,dict(matrix=[[1,2]],rhs=[[1]])),(1,dict(matrix=[[1]],rhs=[[1,2]])),(2,dict(blocks=[[1,2]])),(2,dict(blocks=[[1]*17]*2)),(3,dict(population=4,successes=5,draws=1,odds_numerator=1,odds_denominator=1)),(3,dict(population=129,successes=5,draws=1,odds_numerator=1,odds_denominator=1)),(4,dict(rows=[dict(prior_weight=0,likelihood_numerator=1,likelihood_denominator=1)])),(4,dict(rows=[dict(prior_weight=1,likelihood_numerator=2,likelihood_denominator=1)])),(5,dict(initial_weights=[1],transition_weights=[[0]],emission_weights=[[1]],observations=[0])),(5,dict(initial_weights=[1],transition_weights=[[1]],emission_weights=[[1]],observations=[1])),(5,dict(initial_weights=[1],transition_weights=[[1]],emission_weights=[[0]],observations=[0])),(5,dict(initial_weights=[1],transition_weights=[[1]],emission_weights=[[1]],observations=[0]*17))]:run(i,inp,True)
 print(f"{count} exact, {refusals} whole refusals, both DSL forms")
