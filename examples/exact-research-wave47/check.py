"""Independent exact design estimators, pair counts, orthogonal contrasts and path enumeration."""
from fractions import Fraction as F
from itertools import product
from pathlib import Path
import json, random, subprocess, sys, tempfile

names=["metrics.horvitz_thompson_total_variance_int","metrics.gehan_wilcoxon_statistic_int","metrics.tukey_one_degree_nonadditivity_int","probability.markov_occupation_count_pmf_int"]
ports=[dict(values="array",joint_weights="array",scale="int64"),dict(left="records",right="records"),dict(table="array"),dict(initial_weights="array",transition_weights="array",target_state="int64",steps="int64")]
ids=["sampling","censored_order","nonadditivity","occupation"]
def rat(x):
 x=F(x);return dict(numerator=str(x.numerator),denominator=str(x.denominator))
def ht(values,joint_weights,scale):
 n=len(values);p=[F(joint_weights[i][i],scale) for i in range(n)];z=[F(v)/q for v,q in zip(values,p)]
 # Expanded symmetric sum: diagonal and unordered pairs.
 variance=sum((1-pi)*zi*zi for pi,zi in zip(p,z))+sum(2*(1-p[i]*p[j]/F(joint_weights[i][j],scale))*z[i]*z[j] for i in range(n) for j in range(i))
 return dict(sample_count=n,estimated_total=rat(sum(z)),estimated_variance=rat(variance),variance_nonnegative=variance>=0)
def gehan(left,right):
 pairs=list(product(left,right));lt=sum(a["event"] and a["time"]<b["time"] for a,b in pairs);rt=sum(b["event"] and b["time"]<a["time"] for a,b in pairs)
 ties=sum(a["time"]==b["time"] for a,b in pairs)
 return dict(left_count=len(left),right_count=len(right),left_earlier_event=lt,right_earlier_event=rt,tied_time=ties,unresolved_order=len(pairs)-lt-rt-ties,comparable_pairs=lt+rt,score_left_earlier=lt-rt)
def tukey(table):
 r,c=len(table),len(table[0]);row_tot=[sum(x) for x in table];col_tot=list(map(sum,zip(*table)));total=sum(row_tot)
 # Orthogonal additive decomposition by sums of squares, without fitting residuals.
 rss=sum(x*x for row in table for x in row)-sum(F(v*v,c) for v in row_tot)-sum(F(v*v,r) for v in col_tot)+F(total*total,r*c)
 # Integer-scaled product of centered row/column effects. Scale cancels.
 a=[r*v-total for v in row_tot];b=[c*v-total for v in col_tot]
 zss=sum(v*v for v in a)*sum(v*v for v in b)
 cross=sum(table[i][j]*a[i]*b[j] for i in range(r) for j in range(c))
 ss=F(cross*cross,zss);remain=rss-ss;df=(r-1)*(c-1)-1
 assert remain>=0
 return dict(row_count=r,column_count=c,additive_residual_ss=rat(rss),nonadditivity_ss=rat(ss),remaining_ss=rat(remain),remaining_df=df,f_statistic=rat(ss*df/remain) if remain else None)
def occupation(initial_weights,transition_weights,target_state,steps):
 n=len(initial_weights);dist=[F(0)]*(steps+2)
 # For deterministic large boundary fixture, only nonzero paths are explored.
 def walk(state,remaining,count,p):
  if not remaining:dist[count]+=p;return
  for j,w in enumerate(transition_weights[state]):
   if w:walk(j,remaining-1,count+(j==target_state),p*F(w,sum(transition_weights[state])))
 for i,w in enumerate(initial_weights):
  if w:walk(i,steps,int(i==target_state),F(w,sum(initial_weights)))
 assert sum(dist)==1
 return dict(state_count=n,target_state=target_state,transitions=steps,observed_positions=steps+1,distribution=[dict(count=i,probability=rat(p)) for i,p in enumerate(dist)],expected_count=rat(sum(i*p for i,p in enumerate(dist))))
oracles=[ht,gehan,tukey,occupation]
def obs(t,event):return dict(time=t,event=event)
samples=[
 dict(values=[4,-3],joint_weights=[[4,2],[2,6]],scale=8),
 dict(left=[obs(1,True),obs(3,False),obs(4,True)],right=[obs(2,False),obs(3,True),obs(4,False)]),
 dict(table=[[1,2,5],[4,8,9],[8,12,20]]),
 dict(initial_weights=[2,1],transition_weights=[[1,3],[2,1]],target_state=1,steps=3)]
bad=[
 (0,dict(values=[2],joint_weights=[[0]],scale=8)),(0,dict(values=[1,2],joint_weights=[[4,1],[2,4]],scale=8)),(0,dict(values=[1,2],joint_weights=[[7,1],[1,6]],scale=8)),(0,dict(values=[1,2],joint_weights=[[2,3],[3,4]],scale=8)),(0,dict(values=[1],joint_weights=[[1,2]],scale=8)),(0,dict(values=[1],joint_weights=[[1]],scale=1000001)),
 (1,dict(left=[obs(-1,True)],right=[obs(0,True)])),(1,dict(left=[obs(1,1)],right=[obs(0,True)])),(1,dict(left=[],right=[obs(0,True)])),(1,dict(left=[dict(time=0,event=True,extra=0)],right=[obs(0,True)])),
 (2,dict(table=[[1,2],[3,4]])),(2,dict(table=[[1,1,1],[1,1,1],[1,1,1]])),(2,dict(table=[[1,2,3],[1],[3,4,5]])),
 (3,dict(initial_weights=[0,0],transition_weights=[[1,1],[1,1]],target_state=0,steps=1)),(3,dict(initial_weights=[1,0],transition_weights=[[1,1],[0,0]],target_state=0,steps=1)),(3,dict(initial_weights=[1,0],transition_weights=[[1,1],[1,1]],target_state=2,steps=1)),(3,dict(initial_weights=[1,0],transition_weights=[[1,1],[1,1]],target_state=0,steps=25)),(3,dict(initial_weights=[1,0],transition_weights=[[1,1],[1,-1]],target_state=0,steps=1))]
def bundle():
 inputs={};data={};steps=[];outputs={};lines=["loom 1;","formula research_wave47;"]
 for i,(name,ps,inp) in enumerate(zip(names,ports,samples)):
  ident=ids[i]
  for k,v in ps.items():
   key=ident+"_"+k;inputs[key]=v;data[key]=inp[k];lines.append(f"input {key}: {v};")
 for name,ps,ident in zip(names,ports,ids):
  op=name+"@1.0.0";refs={k:{"ref":"inputs."+ident+"_"+k} for k in ps};steps.append({"id":ident,"use":op,"with":refs});outputs[ident]={"ref":"steps."+ident}
  lines.append(f"let {ident} = {op}("+", ".join(f"{k} = $inputs.{ident}_{k}" for k in ps)+");")
 for ident in ids:lines.append(f"output {ident} = $steps.{ident};")
 return dict(schema=1,name="research_wave47",inputs=inputs,steps=steps,outputs=outputs), "\n".join(lines)+"\n",data,{i:f(**s) for i,f,s in zip(ids,oracles,samples)}
def main():
 cli=Path(sys.argv[1]).resolve(strict=True);rng=random.Random(192847);lo,hi=-(1<<63),(1<<63)-1;count=refusals=0
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);j=p/"f.json";t=p/"f.loom";q=p/"in.json"
  def run(i,inp,reject=False):
   nonlocal count,refusals
   op=names[i]+"@1.0.0";ps=ports[i]
   j.write_text(json.dumps(dict(schema=1,name="probe",inputs=ps,steps=[{"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in ps}}],outputs={"report":{"ref":"steps.r"}})))
   t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ps.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ps)+");\noutput report=$steps.r;\n")
   q.write_text(json.dumps(inp))
   rs=[subprocess.run([cli,c,f,"--input",q],capture_output=True,timeout=20,stdin=subprocess.DEVNULL) for c,f in (("run",j),("run-text",t))]
   if reject:
    assert all(r.returncode==1 and not r.stdout.strip() for r in rs),(i,inp,[(r.returncode,r.stderr,r.stdout) for r in rs]);refusals+=1;return
   assert all(not r.returncode and not r.stderr for r in rs),(i,inp,[r.stderr for r in rs]);assert rs[0].stdout==rs[1].stdout
   assert json.loads(rs[0].stdout)["report"]==oracles[i](**inp),(i,inp,rs[0].stdout,oracles[i](**inp));count+=1
  for i,s in enumerate(samples):run(i,s)
  for _ in range(10):
   n=rng.randrange(1,6);p=[rng.randrange(1,9) for _ in range(n)];w=[[8*p[i] if i==j else p[i]*p[j] for j in range(n)] for i in range(n)]
   run(0,dict(values=[rng.choice([lo,hi,0,-3,7]) for _ in range(n)],joint_weights=w,scale=64))
   run(1,dict(left=[obs(rng.choice([0,1,hi]),rng.choice([True,False])) for _ in range(rng.randrange(1,7))],right=[obs(rng.choice([0,1,hi]),rng.choice([True,False])) for _ in range(rng.randrange(1,7))]))
   # Nonconstant row and column means by construction: large additive trend with bounded residual.
   r,c=rng.randrange(3,6),rng.randrange(3,6);run(2,dict(table=[[100*i+200*j+rng.randrange(-5,6) for j in range(c)] for i in range(r)]))
   n=rng.randrange(1,4);run(3,dict(initial_weights=[rng.randrange(1,8) for _ in range(n)],transition_weights=[[rng.randrange(1,8) for _ in range(n)] for _ in range(n)],target_state=rng.randrange(n),steps=rng.randrange(6)))
  ext=[dict(values=[lo,hi]*8,joint_weights=[[1000000]*16 for _ in range(16)],scale=1000000),dict(left=[obs(0,True)]*512,right=[obs(hi,False)]*512),dict(table=[[lo if i==j==0 else hi if i==j==31 else i+j for j in range(32)] for i in range(32)]),dict(initial_weights=[1]+[0]*7,transition_weights=[[int(j==(i+1)%8) for j in range(8)] for i in range(8)],target_state=0,steps=24)]
  for i,s in enumerate(ext):run(i,s)
  run(0,dict(values=[1,1],joint_weights=[[50,1],[1,50]],scale=100)) # valid pair bounds; variance estimate negative
  run(2,dict(table=[[10+2*i+3*j+4*i*j for j in (-1,0,1)] for i in (-1,0,1)])) # perfect product residual; F null
  run(3,dict(initial_weights=[1,0],transition_weights=[[0,1],[1,0]],target_state=0,steps=0))
  for i,s in bad:run(i,s,True)
  here=Path(__file__).parent;portable,text,inp,expected=bundle()
  assert json.loads((here/"formula.json").read_text())==portable and (here/"formula.loom").read_text()==text
  assert json.loads((here/"input.json").read_text())==inp and json.loads((here/"expected.json").read_text())==expected
  rs=[subprocess.run([cli,c,here/f,"--input",here/"input.json"],capture_output=True,timeout=25,stdin=subprocess.DEVNULL) for c,f in (("run","formula.json"),("run-text","formula.loom"))]
  assert all(r.returncode==0 and not r.stderr for r in rs) and rs[0].stdout==rs[1].stdout and json.loads(rs[0].stdout)==expected
 print(f"{count} exact, {refusals} whole refusals both DSL, bundled four-step fixture exact")
if __name__=="__main__":main()
