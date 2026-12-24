"""Independent exact model construction and scoring oracles."""
from fractions import Fraction as F
from itertools import combinations
from math import comb,prod
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1478);lo,hi=-(1<<63),(1<<63)-1
names=["math.integer_haar_lifting_transform_int","math.newton_divided_difference_coefficients_int","math.bezier_subdivide_rational_int","probability.markov_finite_horizon_reward_int","metrics.expected_value_of_perfect_information_int","metrics.spatial_semivariogram_bins_int"]
ports=[dict(values="array",inverse="bool"),dict(points="records"),dict(points="records",numerator="int64",denominator="int64"),dict(initial_weights="array",transition_weights="array",steps="int64",rewards="array"),dict(weights="array",payoffs="array"),dict(points="records",upper_squared="array")]
def rat(x):return dict(numerator=str(F(x).numerator),denominator=str(F(x).denominator))
def read(x):return F(int(x["numerator"]),int(x["denominator"]))
def haar(a):
 if len(a)==1:return [str(a[0])]
 return haar([(x+y)//2 for x,y in zip(a[::2],a[1::2])])+[str(y-x) for x,y in zip(a[::2],a[1::2])]
def newton(points):
 # Each coefficient is leading coefficient of prefix Lagrange interpolation.
 out=[]
 for k,p in enumerate(points):
  c=sum(F(r["y"],prod(r["x"]-s["x"] for j,s in enumerate(points[:k+1]) if i!=j)) for i,r in enumerate(points[:k+1]))
  out.append(dict(node=p["x"],coefficient=rat(c)))
 return out
def bezier(points,n,d):
 t=F(n,d);m=len(points)-1
 def component(i,k,axis):return rat(sum(comb(k,j)*t**j*(1-t)**(k-j)*points[i+j][axis] for j in range(k+1)))
 def p(i,k):return {axis:component(i,k,axis) for axis in ("x","y")}
 return dict(left=[p(0,k) for k in range(m+1)],right=[p(i,m-i) for i in range(m+1)])
def reward(w,m,steps,r):
 # Backward value iteration for each horizon, not forward probability propagation.
 values=list(map(F,r));p=[F(x,sum(w)) for x in w];m=[[F(x,sum(a)) for x in a] for a in m];out=[];total=F()
 for k in range(steps+1):
  v=sum(x*y for x,y in zip(p,values));total+=v;out.append(dict(step=k,expected_reward=rat(v),cumulative_reward=rat(total)))
  values=[sum(x*y for x,y in zip(a,values)) for a in m]
 return dict(total_expected_reward=rat(total),steps=out)
def evpi(w,a):
 p=[F(x,sum(w)) for x in w];means=[sum(x*y for x,y in zip(p,col)) for col in zip(*a)];best=max(means);perfect=sum(x*max(row) for x,row in zip(p,a))
 return dict(actions=[dict(action=j,expected_payoff=rat(v)) for j,v in enumerate(means)],optimal_actions=[j for j,v in enumerate(means) if v==best],best_fixed_expected_payoff=rat(best),perfect_expected_payoff=rat(perfect),value_of_information=rat(perfect-best))
def semivariogram(points,bounds):
 pairs=[((a["x"]-b["x"])**2+(a["y"]-b["y"])**2,(a["value"]-b["value"])**2) for a,b in combinations(points,2)];out=[];lower=-1
 for u in bounds:
  sq=[v for d,v in pairs if lower<d<=u];out.append(dict(upper_squared=u,pair_count=len(sq),semivariance=rat(F(sum(sq),2*len(sq))) if sq else None));lower=u
 return dict(bins=out,outside_pairs=sum(d>bounds[-1] for d,v in pairs))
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
  a=rng.choices([lo,hi,-3,0,2,10**60],k=rng.choice([1,2,4,8,16,32]));forward=run(0,dict(values=[str(x) if abs(x)>hi and x!=lo else x for x in a],inverse=False));assert forward==haar(a);assert run(0,dict(values=forward,inverse=True))==list(map(str,a))
  points=[dict(x=x,y=rng.choice([lo,hi,-1,0,1])) for x in rng.sample([lo,hi,*range(-10,11)],rng.randrange(1,9))];assert run(1,dict(points=points))==newton(points)
  pts=[dict(x=rng.choice([lo,hi,-1,0,1]),y=rng.choice([lo,hi,-1,0,1])) for _ in range(rng.randrange(1,9))];d=rng.choice([1,3,hi]);n=rng.choice([0,d,d//2]);assert run(2,dict(points=pts,numerator=n,denominator=d))==bezier(pts,n,d)
  n=rng.randrange(1,5);w=rng.choices([0,1,2,hi],k=n);w[0]=1;m=[rng.choices([0,1,2,hi],k=n) for _ in range(n)];m=[a if sum(a) else [1]*n for a in m];steps=rng.randrange(0,8);r=rng.choices([lo,hi,-1,0,1],k=n);assert run(3,dict(initial_weights=w,transition_weights=m,steps=steps,rewards=r))==reward(w,m,steps,r)
  a=[rng.choices([lo,hi,-1,0,1],k=4) for _ in range(n)];assert run(4,dict(weights=w,payoffs=a))==evpi(w,a)
  pts=[dict(**p0,value=rng.choice([lo,hi,-1,0,1])) for p0 in pts];bounds=[0,1,4,hi];assert run(5,dict(points=pts,upper_squared=bounds))==semivariogram(pts,bounds)
 a=[lo,hi]*64;assert run(0,dict(values=a,inverse=False))==haar(a)
 points=[dict(x=x,y=hi) for x in range(16)];assert run(1,dict(points=points))==newton(points)
 pts=[dict(x=lo,y=hi)]*16;assert run(2,dict(points=pts,numerator=hi-1,denominator=hi))==bezier(pts,hi-1,hi)
 w=[hi]*8;m=[[hi]*8 for _ in range(8)];r=[lo]*8;assert run(3,dict(initial_weights=w,transition_weights=m,steps=16,rewards=r))==reward(w,m,16,r)
 w=[hi]*64;a=[[lo]*64 for _ in w];assert run(4,dict(weights=w,payoffs=a))==evpi(w,a)
 pts=[dict(x=i,y=0,value=hi if i%2 else lo) for i in range(128)];bounds=list(range(32));assert run(5,dict(points=pts,upper_squared=bounds))==semivariogram(pts,bounds)
 for i,inp in [(0,dict(values=[1,2,3],inverse=False)),(0,dict(values=["01"],inverse=True)),(0,dict(values=["9"*128,"-"+"9"*128],inverse=False)),(1,dict(points=[dict(x=1,y=2),dict(x=1,y=3)])),(1,dict(points=[dict(x=i,y=0) for i in range(17)])),(2,dict(points=[dict(x=0,y=0)],numerator=2,denominator=1)),(2,dict(points=[dict(x=0,y=0)]*17,numerator=0,denominator=1)),(3,dict(initial_weights=[0],transition_weights=[[1]],steps=1,rewards=[0])),(3,dict(initial_weights=[1],transition_weights=[[0]],steps=1,rewards=[0])),(3,dict(initial_weights=[1],transition_weights=[[1]],steps=17,rewards=[0])),(4,dict(weights=[1],payoffs=[[1],[2]])),(4,dict(weights=[-1],payoffs=[[1]])),(5,dict(points=[dict(x=0,y=0,value=0)],upper_squared=[1,1])),(5,dict(points=[dict(x=0,y=0,value=0)]*129,upper_squared=[1]))]:run(i,inp,True)
 print(f"{count} exact, {refusals} whole refusals, both DSL forms")
