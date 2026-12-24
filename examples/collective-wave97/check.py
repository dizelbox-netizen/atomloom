"""Independent small synthetic preference and allocation models; no real decisions."""
import argparse,json,random,subprocess,tempfile
from fractions import Fraction as F
from itertools import combinations,product
from math import prod
from pathlib import Path
HERE=Path(__file__).resolve().parent
OPS=[
("pairs","decision.ranked_pairs_lock_trace_int",dict(preferences="array")),
("peaked","decision.single_peaked_axis_audit_int",dict(axis="array",ballots="array")),
("delete","decision.minimum_conflicting_preference_row_removal_int",dict(candidate_count="int64",candidate="int64",ballots="records")),
("grade","decision.majority_grade_median_sequence_int",dict(grades="array")),
("pav","decision.maximum_proportional_approval_committee_int",dict(candidate_count="int64",committee_size="int64",ballots="records")),
("hamilton","decision.hamilton_largest_remainder_int",dict(weights="array",seats="int64")),
("divisor","decision.sainte_lague_divisor_allocation_int",dict(weights="array",seats="int64")),
("match","decision.many_to_one_deferred_acceptance_int",dict(applicant_preferences="array",recipient_preferences="array",capacities="array")),
("audit","decision.audit_many_to_one_blocking_pairs_int",dict(applicant_preferences="array",recipient_preferences="array",capacities="array",assignment="array")),
("envy","decision.audit_additive_envy_ef1_efx_int",dict(valuations="array",owners="array")),
("nash","decision.maximum_positive_nash_welfare_int",dict(valuations="array"))]
def audit(x,a):
 p=x["applicant_preferences"];q=x["recipient_preferences"];cap=x["capacities"];out=[]
 for i,j in product(range(len(p)),range(len(q))):
  if a[i]==j or j not in p[i] or i not in q[j] or a[i]>=0 and p[i].index(j)>=p[i].index(a[i]):continue
  held=[k for k,v in enumerate(a) if v==j]
  if len(held)<cap[j] or any(q[j].index(i)<q[j].index(k) for k in held):out.append(dict(applicant=i,recipient=j))
 return dict(stable=not out,blocking_pairs=out)
def reference(k,x):
 if k=="pairs":
  p=x["preferences"];n=len(p);edges=sorted(((i,j,p[i][j]-p[j][i],p[i][j]) for i,j in product(range(n),repeat=2) if p[i][j]>p[j][i]),key=lambda e:(-e[2],-e[3],e[0],e[1]));locked=set();trace=[]
  def reach(i,j):
   seen={i};todo=[i]
   while todo:
    v=todo.pop()
    for a,b in locked:
     if a==v and b not in seen:seen.add(b);todo.append(b)
   return j in seen
  for i,j,m,s in edges:
   lock=not reach(j,i)
   if lock:locked.add((i,j))
   trace.append(dict(winner=i,loser=j,margin=m,support=s,locked=lock))
  return dict(trace=trace,undominated=[i for i in range(n) if not any(b==i for a,b in locked)])
 if k=="peaked":
  axis=x["axis"];out=[]
  for i,b in enumerate(x["ballots"]):
   pos=axis.index(b[0]);w=None
   for side in (axis[:pos+1][::-1],axis[pos:]):
    for a,c in zip(side,side[1:]):
     if b.index(c)<b.index(a):w=dict(peak=b[0],closer=a,farther=c);break
    if w:break
   out.append(dict(ordinal=i,single_peaked=w is None,witness=w))
  return dict(all_single_peaked=all(r["single_peaked"] for r in out),rows=out)
 if k=="delete":
  b=x["ballots"];c=x["candidate"];others=[j for j in range(x["candidate_count"]) if j!=c];best=None;res=None
  for mask in product((0,1),repeat=len(b)):
   removed=[i for i,v in enumerate(mask) if v];remaining=[r for i,r in enumerate(b) if not mask[i]]
   m=[sum(r["weight"]*(1 if r["ranking"].index(c)<r["ranking"].index(j) else -1) for r in remaining) for j in others]
   if any(v<=0 for v in m):continue
   w=sum(b[i]["weight"] for i in removed);a=(w,len(removed),removed)
   if best is None or a<best:best=a;res=dict(removed_weight=str(w),removed_ordinals=removed,remaining_margins=[dict(opponent=j,margin=str(v)) for j,v in zip(others,m)])
  return dict(feasible=res is not None,plan=res)
 if k=="grade":
  a=[]
  for i,g in enumerate(zip(*x["grades"])):
   s=sorted(g);seq=[]
   while s:seq.append(s.pop(len(s)//2))
   a.append((seq,i))
  a.sort(key=lambda z:([-v for v in z[0]],z[1]));out=[];rank=1
  for i,(s,j) in enumerate(a):
   if i and s!=a[i-1][0]:rank=i+1
   out.append(dict(candidate=j,rank=rank,median_sequence=s))
  return dict(ranking=out)
 if k=="pav":
  best=None;path=None
  for a in combinations(range(x["candidate_count"]),x["committee_size"]):
   score=sum((r["weight"]*sum((F(1,j) for j in range(1,1+len(set(a)&set(r["approved"])))),F(0)) for r in x["ballots"]),F(0))
   if best is None or score>best:best=score;path=a
  return dict(committee=list(path),score=str(best))
 if k=="hamilton":
  q=[F(w*x["seats"],sum(x["weights"])) for w in x["weights"]];a=[v.numerator//v.denominator for v in q];awards=sorted(range(len(a)),key=lambda i:(a[i]-q[i],i))[:x["seats"]-sum(a)]
  for i in awards:a[i]+=1
  return dict(allocation=a,remainder_awards=awards)
 if k=="divisor":
  # Sort all possible marginal seat priorities, not iterative allocation.
  n=x["seats"];q=[(F(w,2*j+1),i,j) for i,w in enumerate(x["weights"]) if w for j in range(n)];q.sort(key=lambda z:(-z[0],z[1],z[2]));awards=[i for v,i,j in q[:n]]
  return dict(allocation=[awards.count(i) for i in range(len(x["weights"]))],awards=awards)
 if k=="match":
  p=x["applicant_preferences"];q=x["recipient_preferences"];cap=x["capacities"];a=[-1]*len(p);todo=[list(r) for r in p];trace=[]
  while any(a[i]<0 and todo[i] for i in range(len(a))):
   i=next(i for i in range(len(a)) if a[i]<0 and todo[i]);j=todo[i].pop(0);held=[z for z,v in enumerate(a) if v==j]
   choice=sorted(held+([i] if i in q[j] else []),key=lambda v:q[j].index(v))[:cap[j]]
   dropped=next((v for v in held if v not in choice),None)
   if dropped is not None:a[dropped]=-1
   if i in choice:a[i]=j
   trace.append(dict(applicant=i,recipient=j,accepted=i in choice,displaced=dropped))
  # Independent exhaustive stability and applicant-optimality check on small fixtures.
  assert audit(x,a)["stable"]
  for b in product(range(-1,len(q)),repeat=len(p)):
   if any(j>=0 and (j not in p[i] or i not in q[j]) for i,j in enumerate(b)) or any(b.count(j)>cap[j] for j in range(len(q))):continue
   if audit(x,b)["stable"]:
    for i,(u,v) in enumerate(zip(a,b)):assert (p[i].index(u) if u>=0 else len(p[i]))<=(p[i].index(v) if v>=0 else len(p[i]))
  return dict(assignment=a,trace=trace)
 if k=="audit":return audit(x,x["assignment"])
 if k=="envy":
  val=x["valuations"];own=x["owners"];out=[]
  for i,j in product(range(len(val)),repeat=2):
   if i==j:continue
   a=sum(v for v,z in zip(val[i],own) if z==i);b=[v for v,z in zip(val[i],own) if z==j];s=sum(b)
   ef1=a>=s or any(a>=s-v for v in b);efx=a>=s or all(a>=s-v for v in b if v>0)
   out.append(dict(agent=i,other=j,own_value=str(a),other_value=str(s),envy=a<s,ef1=ef1,efx_positive_items=efx))
  return dict(pairs=out,all_ef1=all(r["ef1"] for r in out),all_efx_positive_items=all(r["efx_positive_items"] for r in out))
 if k=="nash":
  v=x["valuations"];n=len(v);best=None;out=None
  for a in product(range(n),repeat=len(v[0])):
   u=[sum(v[i][j] for j,o in enumerate(a) if o==i) for i in range(n)];p=[z for z in u if z>0];score=(len(p),prod(p))
   if best is None or score>best:best=score;out=dict(owners=list(a),utilities=list(map(str,u)),positive_count=len(p),positive_product=str(prod(p)))
  return out
 raise ValueError(k)
MARKET=dict(applicant_preferences=[[0,1],[0],[1,0]],recipient_preferences=[[1,0,2],[0,2]],capacities=[1,1])
FIX={
"pairs":dict(preferences=[[0,6,3],[4,0,7],[7,3,0]]),
"peaked":dict(axis=[0,1,2,3],ballots=[[1,0,2,3],[1,3,2,0]]),
"delete":dict(candidate_count=3,candidate=0,ballots=[dict(ranking=[0,1,2],weight=3),dict(ranking=[1,2,0],weight=2),dict(ranking=[2,0,1],weight=2)]),
"grade":dict(grades=[[4,1,4],[3,5,3],[2,2,2],[3,3,5]]),
"pav":dict(candidate_count=4,committee_size=2,ballots=[dict(approved=[0,1],weight=4),dict(approved=[2],weight=3),dict(approved=[3,0],weight=1)]),
"hamilton":dict(weights=[10,10,3],seats=7),
"divisor":dict(weights=[10,10,3],seats=7),
"match":MARKET,
"audit":dict(**MARKET,assignment=reference("match",MARKET)["assignment"]),
"envy":dict(valuations=[[5,1,3],[2,6,1]],owners=[0,1,1]),
"nash":dict(valuations=[[5,1,3],[2,6,1]])}
def bundle():
 ins={};data={};steps=[];outs={};want={}
 for k,op,ports in OPS:
  args={}
  if k=="audit":steps.append(dict(id="match_assignment",use="object.get_array@1.0.0",**{"with":dict(object=dict(ref="steps.match"),field=dict(value="assignment"))}))
  for p,t in ports.items():
   if k=="audit" and p=="assignment":args[p]=dict(ref="steps.match_assignment")
   elif k=="audit":args[p]=dict(ref="inputs.match_"+p)
   else:key=k+"_"+p;ins[key]=t;data[key]=FIX[k][p];args[p]=dict(ref="inputs."+key)
  steps.append(dict(id=k,use=op+"@1.0.0",**{"with":args}));outs[k]=dict(ref="steps."+k);want[k]=reference(k,FIX[k])
 return dict(schema=1,name="collective_lab",inputs=ins,steps=steps,outputs=outs),data,want
def loom(d):
 s="loom 1;\nformula "+d["name"]+";\n"
 for p,t in d["inputs"].items():s+=f"input {p}: {t};\n"
 for st in d["steps"]:
  a=", ".join(p+" = "+("$"+v["ref"] if "ref" in v else json.dumps(v["value"])) for p,v in st["with"].items());s+=f"let {st['id']} = {st['use']}({a});\n"
 return s+"".join(f"output {k} = ${v['ref']};\n" for k,v in d["outputs"].items())
def cases():
 yield from FIX.items();rng=random.Random(97)
 for _ in range(8):
  def perm(n):return rng.sample(range(n),n)
  yield "pairs",dict(preferences=[[0 if i==j else rng.randrange(7) for j in range(4)] for i in range(4)])
  yield "peaked",dict(axis=perm(4),ballots=[perm(4) for _ in range(3)])
  yield "delete",dict(candidate_count=3,candidate=rng.randrange(3),ballots=[dict(ranking=perm(3),weight=rng.randrange(1,8)) for _ in range(5)])
  yield "grade",dict(grades=[[rng.randrange(6) for _ in range(4)] for _ in range(5)])
  yield "pav",dict(candidate_count=5,committee_size=3,ballots=[dict(approved=perm(5)[:rng.randrange(6)],weight=rng.randint(1,7)) for _ in range(4)])
  w=[rng.randint(1,20) for _ in range(4)];s=rng.randrange(20);yield "hamilton",dict(weights=w,seats=s);yield "divisor",dict(weights=w,seats=s)
  m=dict(applicant_preferences=[perm(2)[:rng.randrange(3)] for _ in range(3)],recipient_preferences=[perm(3)[:rng.randrange(4)] for _ in range(2)],capacities=[rng.randrange(3),rng.randrange(3)])
  yield "match",m;yield "audit",dict(m,assignment=reference("match",m)["assignment"])
  v=[[rng.randrange(10) for _ in range(5)] for _ in range(3)];yield "envy",dict(valuations=v,owners=[rng.randrange(3) for _ in range(5)]);yield "nash",dict(valuations=v)
 yield "delete",dict(candidate_count=2,candidate=0,ballots=[dict(ranking=[1,0],weight=1)])
 yield "audit",dict(MARKET,assignment=[0,-1,1])
 yield "nash",dict(valuations=[[0,0],[0,0]])
 yield "hamilton",dict(weights=[2**63-1,2**63-1,1],seats=7)
 yield "divisor",dict(weights=[2**63-1,2**63-1,1],seats=7)
def strict(a,b):
 assert type(a)is type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:strict(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):strict(x,y)
 else:assert a==b,(a,b)
def main():
 p=argparse.ArgumentParser();p.add_argument("--oracle-only",action="store_true");p.add_argument("--binary",type=Path);p.add_argument("--write-fixture",action="store_true");a=p.parse_args();d,x,y=bundle()
 if a.write_fixture:
  for n,v in (("formula.json",d),("input.json",x),("expected.json",y)):(HERE/n).write_text(json.dumps(v,indent=2)+"\n")
  (HERE/"formula.loom").write_text(loom(d));return
 for n,v in (("formula.json",d),("input.json",x),("expected.json",y)):strict(json.loads((HERE/n).read_text()),v)
 assert (HERE/"formula.loom").read_text()==loom(d)
 checks=list(cases())
 for k,x in checks:
  y=reference(k,x)
  if k in ("hamilton","divisor"):assert sum(y["allocation"])==x["seats"]
 if a.oracle_only:print("PASS independent fixture and",len(checks),"positive references; native not run");return
 ops={k:(op,p) for k,op,p in OPS};binary=str(a.binary.resolve(strict=True))
 bad=[("pairs","preferences",[[1]]),("peaked","ballots",[[0,0,2,3]]),("delete","candidate",3),("grade","grades",[[1],[1,2]]),("pav","committee_size",5),("hamilton","weights",[0,0]),("divisor","seats",-1),("match","capacities",[1]),("audit","assignment",[0,0,-1]),("envy","owners",[0]),("nash","valuations",[[-1]])]
 with tempfile.TemporaryDirectory() as td:
  root=Path(td)
  def one(k):
   op,p=ops[k];return dict(schema=1,name="collective_case",inputs=p,steps=[dict(id="r",use=op+"@1.0.0",**{"with":{f:dict(ref="inputs."+f) for f in p}})],outputs=dict(result=dict(ref="steps.r")))
  def run(d,x,y,refuse=False):
   p=root/"formula.json";l=root/"formula.loom";i=root/"input.json";p.write_text(json.dumps(d));l.write_text(loom(d));i.write_text(json.dumps(x))
   rs=[subprocess.run([binary,cmd,str(f),"--input",str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30) for cmd,f in (("run",p),("run-text",l))]
   if refuse:assert all(r.returncode==1 and not r.stdout.strip() for r in rs);return
   assert all(r.returncode==0 and not r.stderr for r in rs),[(r.returncode,r.stderr) for r in rs];assert rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout),y)
  d,x,y=bundle();run(d,x,y)
  for k,x in checks:run(one(k),x,dict(result=reference(k,x)))
  for k,p,v in bad:run(one(k),dict(FIX[k],**{p:v}),None,True)
 print("PASS",len(checks),"dual positives",len(bad),"whole refusals and 12-step fixture")
if __name__=="__main__":main()
