"""Independent exact finite-field, partition, predictive and survival oracles."""
from fractions import Fraction as F
from itertools import combinations
from math import comb,factorial,prod
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1478);lo,hi=-(1<<63),(1<<63)-1
names=["math.number_theoretic_transform_int","math.binomial_transform_int","math.set_partition_block_counts_int","probability.dirichlet_multinomial_count_probability_int","metrics.nelson_aalen_hazard_int","metrics.harrell_survival_concordance_int"]
ports=[dict(values="array",prime="int64",root="int64",inverse="bool"),dict(values="array",inverse="bool"),dict(elements="int64"),dict(rows="records"),dict(observations="records"),dict(observations="records")]
def rat(x):return dict(numerator=str(F(x).numerator),denominator=str(F(x).denominator))
def ntt(a,p,r,inv):return [sum(x*pow(r,(-1 if inv else 1)*j*k,p) for j,x in enumerate(a))*(pow(len(a),-1,p) if inv else 1)%p for k in range(len(a))]
def binomial(a,inv):return [str(sum(comb(n,k)*int(a[k])*(-1 if inv and (n-k)%2 else 1) for k in range(n+1))) for n in range(len(a))]
def partitions(n):return [str(sum((-1)**(k-j)*comb(k,j)*j**n for j in range(k+1))//factorial(k)) for k in range(n+1)]
def dirichlet(rows):
 a=[r["alpha"] for r in rows];v=[r["count"] for r in rows];n=sum(v);p=F(factorial(n),prod(map(factorial,v)))
 for x,y in zip(a,v):p*=prod(range(x,x+y))
 p/=prod(range(sum(a),sum(a)+n))
 return dict(trials=n,categories=len(a),probability=rat(p))
def hazard(a):
 out=[];h=v=F()
 for t in sorted({r["time"] for r in a}):
  risk=sum(r["time"]>=t for r in a);d=sum(r["time"]==t and r["event"] for r in a);c=sum(r["time"]==t and not r["event"] for r in a);i=F(d,risk);h+=i;v+=F(d,risk*risk)
  out.append(dict(time=t,at_risk=risk,events=d,censored=c,increment=rat(i),cumulative_hazard=rat(h),variance_estimate=rat(v)))
 return out
def concordance(a):
 signs=[]
 for x,y in combinations(a,2):
  if x["time"]==y["time"]:continue
  if x["time"]>y["time"]:x,y=y,x
  if x["event"]:signs.append((x["score"]>y["score"])-(x["score"]<y["score"]))
 n=len(signs);c=signs.count(1);d=signs.count(-1);t=signs.count(0)
 return dict(comparable_pairs=n,concordant=c,discordant=d,tied_score=t,concordance=rat(F(2*c+t,2*n)) if n else None)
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
  p0=257;n=rng.choice([1,2,4,8,16,32,64]);r=pow(3,256//n,p0);a=rng.choices([lo,hi,-2,0,1,2],k=n)
  forward=run(0,dict(values=a,prime=p0,root=r,inverse=False));assert forward==ntt(a,p0,r,False);assert run(0,dict(values=forward,prime=p0,root=r,inverse=True))==[x%p0 for x in a]
  a=rng.choices([lo,hi,-2,0,1,2,str(10**70)],k=rng.randrange(1,15));forward=run(1,dict(values=a,inverse=False));assert forward==binomial(a,False);assert run(1,dict(values=forward,inverse=True))==list(map(str,a))
  n=rng.randrange(0,35);assert run(2,dict(elements=n))==partitions(n)
  a=[dict(alpha=rng.randrange(1,8),count=rng.randrange(0,7)) for _ in range(rng.randrange(1,8))];assert run(3,dict(rows=a))==dirichlet(a)
  a=[dict(time=rng.choice([0,1,2,3,hi]),event=rng.choice([False,True])) for _ in range(rng.randrange(1,18))];assert run(4,dict(observations=a))==hazard(a)
  a=[dict(**r,score=rng.choice([lo,hi,-1,0,1])) for r in a];assert run(5,dict(observations=a))==concordance(a)
 a=[hi]*128;p0=257;r=pow(3,2,p0);assert run(0,dict(values=a,prime=p0,root=r,inverse=False))==ntt(a,p0,r,False)
 a=[lo]*128;assert run(1,dict(values=a,inverse=False))==binomial(a,False)
 assert run(2,dict(elements=64))==partitions(64)
 a=[dict(alpha=128,count=8)]*16;assert run(3,dict(rows=a))==dirichlet(a)
 a=[dict(time=i,event=i%2==0) for i in range(256)];assert run(4,dict(observations=a))==hazard(a)
 a=[dict(time=i,event=i%2==0,score=1024-i) for i in range(1024)];assert run(5,dict(observations=a))==concordance(a)
 for i,inp in [(0,dict(values=[1,2],prime=15,root=14,inverse=False)),(0,dict(values=[1,2,3,4],prime=17,root=1,inverse=False)),(0,dict(values=[1,2,3],prime=17,root=4,inverse=False)),(0,dict(values=[1]*129,prime=257,root=3,inverse=False)),(1,dict(values=["01"],inverse=False)),(1,dict(values=["9"*128,"9"*128],inverse=False)),(1,dict(values=[1]*129,inverse=False)),(2,dict(elements=-1)),(2,dict(elements=65)),(3,dict(rows=[dict(alpha=0,count=1)])),(3,dict(rows=[dict(alpha=1,count=128),dict(alpha=1,count=1)])),(4,dict(observations=[dict(time=-1,event=True)])),(4,dict(observations=[dict(time=0,event=1)])),(4,dict(observations=[dict(time=0,event=True)]*257)),(5,dict(observations=[dict(time=0,event=True)])),(5,dict(observations=[dict(time=0,event=True,score=0)]*1025))]:run(i,inp,True)
 print(f"{count} exact, {refusals} whole refusals, both DSL forms")
