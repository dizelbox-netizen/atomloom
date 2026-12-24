"""Independent exact finite-game reference and dual-DSL native runner."""
import itertools as it
import json
import math
import random
import subprocess
import sys
import tempfile
from fractions import Fraction as F
from pathlib import Path

OPS=["math.solve_zero_sum_game_exact_int","math.audit_pure_nash_profiles_int","math.eliminate_strict_pure_dominance_int",
 "math.maximize_correlated_equilibrium_welfare_int","math.audit_mixed_strategy_regret_int","math.cooperative_shapley_allocation_int",
 "math.audit_cooperative_core_allocation_int","math.minimum_nonnegative_least_core_slack_int"]
PORTS=[dict(payoffs="array"),dict(row_payoffs="array",column_payoffs="array"),dict(row_payoffs="array",column_payoffs="array"),
 dict(row_payoffs="array",column_payoffs="array"),dict(row_payoffs="array",column_payoffs="array",row_weights="array",column_weights="array"),
 dict(coalition_values="array"),dict(coalition_values="array",allocation="array"),dict(coalition_values="array")]
def txt(x):return str(F(x))
def dot(a,b):return sum((x*y for x,y in zip(a,b)),F(0))
def unit(n,i):return [int(j==i) for j in range(n)]
def solve(rows):
 # Forward elimination and independent back substitution; pivot max abs
 # rather than first nonzero and no Gauss-Jordan elimination above pivot.
 n=len(rows);m=[list(map(F,a))+[F(b)] for a,b in rows]
 for j in range(n):
  k=max(range(j,n),key=lambda k:abs(m[k][j]))
  if not m[k][j]:return None
  m[j],m[k]=m[k],m[j]
  for i in range(j+1,n):
   f=m[i][j]/m[j][j]
   if f:m[i]=[x-f*y for x,y in zip(m[i],m[j])]
 x=[F(0)]*n
 for i in reversed(range(n)):x[i]=(m[i][-1]-sum(m[i][j]*x[j] for j in range(i+1,n)))/m[i][i]
 return tuple(x)
def vertices(eq,cons,obj,maximize):
 n=len(obj);good=[]
 for active in it.combinations(cons,n-1):
  x=solve([eq,*active])
  if x is not None and all(dot(a,x)>=b for a,b in cons):
   v=dot(obj,x);good.append((-v if maximize else v,x))
 best,x=min(good);return x,(-best if maximize else best)
def row_lp(a):
 n,m=len(a),len(a[0]);d=n+1
 constraints=[(unit(d,i),0) for i in range(n)]+[([a[i][j] for i in range(n)]+[-1],0) for j in range(m)]
 x,v=vertices(([1]*n+[0],1),constraints,unit(d,n),True);return x[:n],v
def line_envelope(a,maximize):
 # Independent direct endpoints/intersection of two payoff lines, for 2x2 only.
 (a,b),(c,d)=a;points=[F(0),F(1)];den=a-c-b+d
 if den:
  p=F(d-c,den)
  if 0<=p<=1:points.append(p)
 options=[]
 for p in points:
  vals=[c+p*(a-c),d+p*(b-d)];value=min(vals) if maximize else max(vals)
  options.append((-value if maximize else value,p))
 value,p=min(options);return (p,1-p),(-value if maximize else value)
def zero(payoffs):
 p,v=row_lp(payoffs);q,u=row_lp([[-x for x in row] for row in zip(*payoffs)]);assert v==-u
 if len(payoffs)==len(payoffs[0])==2:
  direct,v2=line_envelope(payoffs,True);other,u2=line_envelope(list(zip(*payoffs)),False)
  assert p==direct and q==other and v==v2==u2
 return dict(value=txt(v),row_strategy=list(map(txt,p)),column_strategy=list(map(txt,q)))
def nash(row_payoffs,column_payoffs):
 a,b=row_payoffs,column_payoffs;n,m=len(a),len(a[0]);profiles=[(i,j) for i in range(n) for j in range(m)]
 eq=[];pareto=[]
 for i,j in profiles:
  u,v=a[i][j],b[i][j]
  efficient=not any(a[r][c]>=u and b[r][c]>=v and (a[r][c]>u or b[r][c]>v) for r,c in profiles)
  record=dict(row=i,column=j,row_payoff=u,column_payoff=v)
  if efficient:pareto.append(record)
  if u==max(a[r][j] for r in range(n)) and v==max(b[i]):eq.append(dict(record,pure_pareto_efficient=efficient))
 return dict(pure_equilibria=eq,pure_pareto_profiles=pareto)
def dominance(row_payoffs,column_payoffs):
 a,b=row_payoffs,column_payoffs;rs=list(range(len(a)));cs=list(range(len(a[0])));rounds=[]
 while True:
  rows=[dict(strategy=i,dominated_by=min(x)) for i in rs if (x:=[j for j in rs if all(a[j][c]>a[i][c] for c in cs)])]
  cols=[dict(strategy=i,dominated_by=min(x)) for i in cs if (x:=[j for j in cs if all(b[r][j]>b[r][i] for r in rs)])]
  if not rows and not cols:break
  rounds.append(dict(rows=rows,columns=cols));rs=[i for i in rs if not any(x["strategy"]==i for x in rows)];cs=[i for i in cs if not any(x["strategy"]==i for x in cols)]
 return dict(remaining_rows=rs,remaining_columns=cs,rounds=rounds)
def correlated(row_payoffs,column_payoffs):
 a,b=row_payoffs,column_payoffs;n,m=len(a),len(a[0]);d=n*m
 cons=[(unit(d,i),0) for i in range(d)]
 for i,j in it.permutations(range(n),2):cons.append(([a[r][c]-a[j][c] if r==i else 0 for r in range(n) for c in range(m)],0))
 for i,j in it.permutations(range(m),2):cons.append(([b[r][c]-b[r][j] if c==i else 0 for r in range(n) for c in range(m)],0))
 u=[x for row in a for x in row];v=[x for row in b for x in row];obj=[x+y for x,y in zip(u,v)]
 q,w=vertices(([1]*d,1),cons,obj,True)
 return dict(joint_strategy=[list(map(txt,q[i*m:(i+1)*m])) for i in range(n)],row_payoff=txt(dot(q,u)),column_payoff=txt(dot(q,v)),welfare=txt(w))
def regret(row_payoffs,column_payoffs,row_weights,column_weights):
 a,b=row_payoffs,column_payoffs;p=[F(x,sum(row_weights)) for x in row_weights];q=[F(x,sum(column_weights)) for x in column_weights]
 def detail(payoffs,weights):
  actual=dot(payoffs,weights);best=max(payoffs)
  return dict(strategy=list(map(txt,weights)),pure_deviation_payoffs=list(map(txt,payoffs)),expected_payoff=txt(actual),best_responses=[i for i,x in enumerate(payoffs) if x==best],regret=txt(best-actual))
 row=detail([dot(r,q) for r in a],p);col=detail([dot(c,p) for c in zip(*b)],q)
 return dict(row=row,column=col,is_nash=row["regret"]==col["regret"]=="0")
def shapley(coalition_values):
 # Direct permutation marginal sums, independent of subset factorial weights.
 n=(len(coalition_values)-1).bit_length();v=coalition_values;s=[0]*n
 for order in it.permutations(range(n)):
  mask=0
  for i in order:s[i]+=v[mask|1<<i]-v[mask];mask|=1<<i
 return dict(allocation=[txt(F(x,math.factorial(n))) for x in s],grand_value=txt(v[-1]))
def core(coalition_values,allocation):
 a=list(map(F,allocation));v=coalition_values;n=len(a);excesses=[]
 for mask in range(1,len(v)-1):
  members=[i for i in range(n) if mask&(1<<i)];excess=F(v[mask])-sum(a[i] for i in members)
  excesses.append((excess,mask,members))
 blocks=[dict(mask=m,members=i,excess=txt(x)) for x,m,i in excesses if x>0]
 gap=F(v[-1])-sum(a)
 return dict(allocation=list(map(txt,a)),grand_value=txt(v[-1]),allocation_sum=txt(sum(a)),efficiency_gap=txt(gap),maximum_proper_excess=txt(max(x for x,_,_ in excesses)),blocking_coalitions=blocks,in_core=gap==0 and not blocks)
def least(coalition_values):
 v=coalition_values;n=(len(v)-1).bit_length();d=n+1
 cons=[(unit(d,i),0) for i in range(d)]
 cons.extend(([int(mask&(1<<i)!=0) for i in range(n)]+[1],v[mask]) for mask in range(1,len(v)-1))
 x,eps=vertices(([1]*n+[0],v[-1]),cons,unit(d,n),False)
 allocation=list(map(txt,x[:n]));return dict(allocation=allocation,epsilon=txt(eps),core_audit=core(v,allocation))
ORACLES=[zero,nash,dominance,correlated,regret,shapley,core,least]
A=[[1,-1],[-1,1]];B=[[-1,1],[1,-1]];coal=[0,1,2,3,3,4,5,10];majority=[0,0,0,1,0,1,1,1]
SAMPLES=[dict(payoffs=A),dict(row_payoffs=[[3,0],[0,2]],column_payoffs=[[2,0],[0,3]]),dict(row_payoffs=[[3,2],[1,0]],column_payoffs=[[1,4],[2,5]]),
 dict(row_payoffs=[[3,0],[0,2]],column_payoffs=[[2,0],[0,3]]),dict(row_payoffs=A,column_payoffs=B,row_weights=[1,2],column_weights=[3,1]),
 dict(coalition_values=coal),dict(coalition_values=coal,allocation=shapley(coal)["allocation"]),dict(coalition_values=majority)]
def strict(a,b):
 assert type(a)==type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys(),(a,b)
  for k in a:strict(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):strict(x,y)
 else:assert a==b,(a,b)
def bundle():
 inp={};data={};steps=[];lines=[];out={};expected={}
 def input_(k,t,v):inp[k]=t;data[k]=v;return "inputs."+k
 def add(id,op,args,want):
  ref=lambda x:isinstance(x,str) and x.startswith(("steps.","inputs."))
  steps.append(dict(id=id,use=op+"@1.0.0",**{"with":{k:dict(ref=v) if ref(v) else dict(value=v) for k,v in args.items()}}));out[id]=dict(ref="steps."+id);expected[id]=want
  lines.append("let "+id+"="+op+"@1.0.0("+",".join(k+"="+("$"+v if ref(v) else json.dumps(v)) for k,v in args.items())+");")
 for i,id in enumerate(["minimax","pure","dominance","correlated","regret","shapley"]):
  args={k:input_(id+"_"+k,PORTS[i][k],v) for k,v in SAMPLES[i].items()};add(id,OPS[i],args,ORACLES[i](**SAMPLES[i]))
 a=expected["shapley"]["allocation"]
 add("shapley_allocation","object.get_array",dict(object="steps.shapley",field="allocation"),a)
 add("shapley_core",OPS[6],dict(coalition_values="inputs.shapley_coalition_values",allocation="steps.shapley_allocation"),core(coal,a))
 add("least_core",OPS[7],dict(coalition_values=input_("least_values","array",majority)),least(majority))
 a=expected["least_core"]["allocation"]
 add("least_allocation","object.get_array",dict(object="steps.least_core",field="allocation"),a)
 add("least_core_audit",OPS[6],dict(coalition_values="inputs.least_values",allocation="steps.least_allocation"),core(majority,a))
 text="loom 1;\nformula finite_game63;\n"+"".join(f"input {k}: {v};\n" for k,v in inp.items())+"\n".join(lines)+"\n"+"".join(f"output {k}=$steps.{k};\n" for k in out)
 return dict(schema=1,name="finite_game63",inputs=inp,steps=steps,outputs=out),text,data,expected
def main():
 only=sys.argv[1]=="--oracle-only";cli=None if only else Path(sys.argv[1]).resolve(strict=True);rng=random.Random(632097);good=bad=0
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);fj=p/"f.json";ft=p/"f.loom";fi=p/"input.json"
  def run(i,data,reject=False):
   nonlocal good,bad
   if only:
    if reject:return
    good+=1;return ORACLES[i](**data)
   op=OPS[i]+"@1.0.0";ports=PORTS[i]
   fj.write_text(json.dumps(dict(schema=1,name="probe",inputs=ports,steps=[dict(id="r",use=op,**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.r")))))
   ft.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+"let r="+op+"("+",".join(k+"=$inputs."+k for k in ports)+");\noutput result=$steps.r;\n")
   fi.write_text(json.dumps(data))
   rs=[subprocess.run([cli,cmd,fp,"--input",fi],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,fp in [("run",fj),("run-text",ft)]]
   if reject:
    assert all(x.returncode==1 and not x.stdout.strip() for x in rs),(i,[(x.returncode,x.stderr) for x in rs]);bad+=1;return
   assert all(x.returncode==0 and not x.stderr for x in rs),(i,[(x.returncode,x.stderr) for x in rs]);assert rs[0].stdout==rs[1].stdout
   got=json.loads(rs[0].stdout)["result"];strict(got,ORACLES[i](**data));good+=1;return got
  for i,s in enumerate(SAMPLES):run(i,s)
  # Exhaust all 81 signed binary-action zero-sum games against independent
  # line-envelope oracle (and LP enumeration), including degeneracies.
  for a,b,c,d in it.product([-1,0,1],repeat=4):run(0,dict(payoffs=[[a,b],[c,d]]))
  for _ in range(10):
   n,m=rng.randrange(1,4),rng.randrange(1,4)
   a=[[rng.randrange(-4,5) for _ in range(m)] for _ in range(n)];b=[[rng.randrange(-4,5) for _ in range(m)] for _ in range(n)]
   run(0,dict(payoffs=a));run(1,dict(row_payoffs=a,column_payoffs=b));run(2,dict(row_payoffs=a,column_payoffs=b))
   if n*m<=6:run(3,dict(row_payoffs=a,column_payoffs=b))
   p=[rng.randrange(0,5) for _ in range(n)];q=[rng.randrange(0,5) for _ in range(m)];p[0]+=1;q[0]+=1
   run(4,dict(row_payoffs=a,column_payoffs=b,row_weights=p,column_weights=q))
   v=[0]+[rng.randrange(-4,8) for _ in range(7)];s=run(5,dict(coalition_values=v));assert sum(map(F,s["allocation"]))==v[-1]
   run(6,dict(coalition_values=v,allocation=s["allocation"]));v[-1]=abs(v[-1]);r=run(7,dict(coalition_values=v));assert sum(map(F,r["allocation"]))==v[-1]
  M=2**63-1;N=-(2**63)
  run(0,dict(payoffs=[[M,N],[N,M]]));run(4,dict(row_payoffs=[[M,N]],column_payoffs=[[N,M]],row_weights=[M],column_weights=[M,M]))
  run(5,dict(coalition_values=[0,M,N,M]));run(6,dict(coalition_values=[0,M,N,M],allocation=["1/3","-1/3"]))
  run(7,dict(coalition_values=[0,3,3,4]));run(7,dict(coalition_values=[0,-1,-1,0]))
  # Four-player least-core vertex profile, additive game exact epsilon 0.
  values=[sum(((i+1) for i in range(4) if mask&(1<<i))) for mask in range(16)]
  run(7,dict(coalition_values=values))
  for i,x in [
   (0,dict(payoffs=[])),(0,dict(payoffs=[[1],[1,2]])),(0,dict(payoffs=[[0]]*7)),
   (1,dict(row_payoffs=[[1]],column_payoffs=[[1],[2]])),
   (2,dict(row_payoffs=[[1,2]],column_payoffs=[[1]])),
   (3,dict(row_payoffs=[[1]*3]*3,column_payoffs=[[1]*3]*3)),
   (4,dict(row_payoffs=[[1]],column_payoffs=[[1]],row_weights=[0],column_weights=[1])),
   (4,dict(row_payoffs=[[1]],column_payoffs=[[1]],row_weights=[-1],column_weights=[1])),
   (5,dict(coalition_values=[1,2,3,4])),(5,dict(coalition_values=[0,1,2])),
   (6,dict(coalition_values=[0,1,1,2],allocation=["2/2","1"])),
   (6,dict(coalition_values=[0,1,1,2],allocation=["1/0","1"])),
   (7,dict(coalition_values=[0,0,0,-1])),(7,dict(coalition_values=[0]*32))
  ]:run(i,x,True)
  here=Path(__file__).parent;j,t,d,e=bundle()
  strict(json.loads((here/"formula.json").read_text()),j);assert (here/"formula.loom").read_text()==t
  strict(json.loads((here/"input.json").read_text()),d);strict(json.loads((here/"expected.json").read_text()),e)
  if only:print(f"{good} planned positive reference cases; 81 independent 2x2 line-envelope checks; fixture exact; no native execution");return
  rs=[subprocess.run([cli,cmd,here/f,"--input",here/"input.json"],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,f in [("run","formula.json"),("run-text","formula.loom")]]
  assert all(x.returncode==0 and not x.stderr for x in rs) and rs[0].stdout==rs[1].stdout
  strict(json.loads(rs[0].stdout),e)
 print(f"{good} positive, {bad} whole refusals, both DSL; 11-step actual allocation audit dataflow")
if __name__=="__main__":main()
