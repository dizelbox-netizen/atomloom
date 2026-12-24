"""Independent finite hypothetical release/channel diagnostics; no real identities."""
import argparse,json,random,subprocess,tempfile
from collections import Counter
from fractions import Fraction as F
from itertools import product
from math import prod
from pathlib import Path
HERE=Path(__file__).resolve().parent
OPS=[
("k","privacy.audit_equivalence_class_sizes_int",dict(sizes="array",minimum_size="int64")),
("l","privacy.audit_distinct_class_diversity_int",dict(histograms="array",minimum_distinct="int64")),
("t","privacy.audit_ordered_class_closeness_int",dict(histograms="array",positions="array",maximum_distance="object")),
("general","privacy.minimum_cost_global_generalization_int",dict(rows="array",hierarchies="array",level_costs="array",minimum_size="int64")),
("partition","privacy.partition_numeric_minimum_group_int",dict(rows="array",minimum_size="int64")),
("sensitivity","privacy.finite_vector_query_sensitivity_int",dict(outputs="array",adjacency="records")),
("pure","privacy.finite_channel_maximum_likelihood_ratio_int",dict(weights="array",adjacency="records")),
("delta","privacy.finite_channel_hockey_stick_delta_int",dict(weights="array",adjacency="records",multiplier="object")),
("product","privacy.independent_product_channel_delta_int",dict(channels="array",adjacency="records",multiplier="object")),
("distribution","privacy.finite_two_row_ratio_distribution_int",dict(left="array",right="array")),
("bayes","privacy.finite_channel_bayes_vulnerability_int",dict(weights="array",prior_weights="array"))]
R=lambda n,d:dict(numerator=n,denominator=d)
frac=lambda x:F(x["numerator"],x["denominator"])
norm=lambda r:[F(v,sum(r)) for v in r]
edges=lambda a:((i,l,r) for i,e in enumerate(a) for l,r in ((e["left"],e["right"]),(e["right"],e["left"])))
def reference(k,x):
 if k=="k":
  a=x["sizes"];b=[i for i,v in enumerate(a) if v<x["minimum_size"]]
  return dict(population=str(sum(a)),smallest_class=min(a),below_class_ordinals=b,records_below=str(sum(a[i] for i in b)),satisfied=not b)
 if k=="l":
  a=[dict(ordinal=i,distinct=sum(v>0 for v in r),satisfied=sum(v>0 for v in r)>=x["minimum_distinct"]) for i,r in enumerate(x["histograms"])]
  return dict(classes=a,all_satisfied=all(r["satisfied"] for r in a))
 if k=="t":
  # Independent monotone transport, ship mass from leftmost remaining bin.
  a=x["histograms"];global_=norm([sum(r) for r in zip(*a)]);pos=x["positions"];out=[]
  for j,r in enumerate(a):
   left=norm(r);right=global_[:];i=q=0;cost=F(0)
   while i<len(left) and q<len(right):
    v=min(left[i],right[q]);cost+=v*abs(pos[i]-pos[q]);left[i]-=v;right[q]-=v
    if left[i]==0:i+=1
    if right[q]==0:q+=1
   out.append(dict(ordinal=j,distance=str(cost),satisfied=cost<=frac(x["maximum_distance"])))
  return dict(classes=out,all_satisfied=all(r["satisfied"] for r in out))
 if k=="general":
  h=x["hierarchies"];a=x["rows"];best=None;plan=None
  for l in product(*(range(len(v)) for v in h)):
   g=[[h[j][l[j]][v] for j,v in enumerate(row)] for row in a];sizes=sorted(Counter(map(tuple,g)).values())
   if min(sizes)<x["minimum_size"]:continue
   c=sum(r[j] for r,j in zip(x["level_costs"],l));key=(c,l)
   if best is None or key<best:best=key;plan=dict(levels=list(l),cost=str(c),generalized_rows=g,class_sizes=sizes)
  return dict(feasible=plan is not None,plan=plan)
 if k=="partition":
  a=x["rows"];k=x["minimum_size"];d=len(a[0]);gw=[max(r)-min(r) for r in zip(*a)];out=[]
  def walk(ids):
   cols=[[a[i][j] for i in ids] for j in range(d)];lo=list(map(min,cols));hi=list(map(max,cols));candidates=[]
   # Enumerate distinct coordinate threshold values directly.
   for j in range(d):
    if not gw[j]:continue
    for threshold in sorted(set(cols[j]))[:-1]:
     left=[i for i in ids if a[i][j]<=threshold];right=[i for i in ids if a[i][j]>threshold]
     if min(len(left),len(right))>=k:candidates.append((-F(hi[j]-lo[j],gw[j]),j,abs(len(left)-len(right)),len(left),left,right))
   if candidates:
    *_,l,r=min(candidates,key=lambda z:z[:4]);walk(l);walk(r)
   else:out.append(dict(ordinals=sorted(ids),minimum=lo,maximum=hi))
  walk(list(range(len(a))));assert sorted(i for r in out for i in r["ordinals"])==list(range(len(a))) and all(len(r["ordinals"])>=k for r in out);return dict(groups=out)
 if k=="sensitivity":
  a=x["outputs"];ds=[[abs(u-v) for u,v in zip(a[e["left"]],a[e["right"]])] for e in x["adjacency"]];l=[sum(v) for v in ds];i=[max(v) for v in ds]
  return dict(l1=str(max(l,default=0)),linfinity=str(max(i,default=0)),l1_edge=l.index(max(l)) if l else None,linfinity_edge=i.index(max(i)) if i else None)
 if k=="pure":
  a=list(map(norm,x["weights"]));best=F(1);w=None
  for i,l,r in edges(x["adjacency"]):
   for j,(u,v) in enumerate(zip(a[l],a[r])):
    if not u and not v:continue
    witness=dict(edge=i,from_=l,to=r,outcome=j);witness["from"]=witness.pop("from_")
    if not v:return dict(unbounded=True,maximum_ratio=None,witness=witness)
    if u/v>best or w is None and u/v==best:best=u/v;w=witness
  return dict(unbounded=False,maximum_ratio=str(best),witness=w)
 if k in ("delta","product"):
  if k=="delta":a=list(map(norm,x["weights"]));shape=None
  else:
   channels=[list(map(norm,m)) for m in x["channels"]];shape=[len(m[0]) for m in channels]
   a=[[prod(v) for v in product(*(m[i] for m in channels))] for i in range(len(channels[0]))]
  lam=frac(x["multiplier"]);best=F(0);w=None
  for i,l,r in edges(x["adjacency"]):
   diff=[u-lam*v for u,v in zip(a[l],a[r])];pos=[j for j,v in enumerate(diff) if v>0];d=sum((diff[j] for j in pos),F(0))
   # Independent explicit event-subset maximum for small channels.
   if len(diff)<=8:assert d==max(sum((diff[j] for j,b in enumerate(mask) if b),F(0)) for mask in product((0,1),repeat=len(diff)))
   if w is None or d>best:best=d;w=dict(edge=i,from_=l,to=r,outcomes=pos);w["from"]=w.pop("from_")
  out=dict(delta=str(best),witness=w)
  if shape is not None:out["outcome_shape"]=shape
  return out
 if k=="distribution":
  a,b=norm(x["left"]),norm(x["right"]);ratios={u/v if v else None for u,v in zip(a,b) if u or v};out=[]
  for r in sorted(ratios,key=lambda r:(r is None,r or F(0))):
   indices=[i for i,(u,v) in enumerate(zip(a,b)) if (u or v) and (u/v if v else None)==r]
   out.append(dict(ratio="infinite" if r is None else str(r),left_mass=str(sum((a[i] for i in indices),F(0))),right_mass=str(sum((b[i] for i in indices),F(0)))))
  return dict(distribution=out)
 if k=="bayes":
  a=list(map(norm,x["weights"]));p=norm(x["prior_weights"]);prior=max(p)
  # Enumerate every deterministic abstract decoder for tiny output alphabets.
  z=max(sum(p[i]*a[i][j] for j,i in enumerate(dec)) for dec in product(range(len(a)),repeat=len(a[0])))
  return dict(prior_vulnerability=str(prior),posterior_vulnerability=str(z),gain_ratio=str(z/prior))
 raise ValueError(k)
ADJ=[dict(left=0,right=1),dict(left=1,right=2)]
W=[[3,1,0],[1,2,1],[0,1,3]]
H=[[[0,1,2],[0,0,1],[0,0,0]],[[0,1],[0,0]]]
GENERAL=dict(rows=[[0,0],[1,0],[2,1],[2,1]],hierarchies=H,level_costs=[[0,1,4],[0,2]],minimum_size=2)
FIX={
"k":dict(sizes=[1,2,4],minimum_size=2),
"l":dict(histograms=[[1,0,0],[1,1,0],[1,1,2]],minimum_distinct=2),
"t":dict(histograms=[[1,0,0],[1,1,0],[1,1,2]],positions=[0,2,5],maximum_distance=R(2,1)),
"general":GENERAL,
"partition":dict(rows=[[-5,0],[-4,2],[0,3],[1,4],[9,10],[10,10]],minimum_size=2),
"sensitivity":dict(outputs=[[0,1],[2,-1],[3,5]],adjacency=ADJ),
"pure":dict(weights=W,adjacency=ADJ),
"delta":dict(weights=W,adjacency=ADJ,multiplier=R(2,1)),
"product":dict(channels=[W,[[1,2],[2,1],[1,1]]],adjacency=ADJ,multiplier=R(2,1)),
"distribution":dict(left=W[0],right=W[1]),
"bayes":dict(weights=W,prior_weights=[2,1,1])}
def bundle():
 ins={};data={};steps=[];outs={};want={}
 for k,op,ports in OPS:
  args={}
  if k=="k":continue
  for p,t in ports.items():key=k+"_"+p;ins[key]=t;data[key]=FIX[k][p];args[p]=dict(ref="inputs."+key)
  steps.append(dict(id=k,use=op+"@1.0.0",**{"with":args}));outs[k]=dict(ref="steps."+k);want[k]=reference(k,FIX[k])
 # Generalized class counts are in a plan object. Feed actual plan + counts via two getters to separate k audit.
 steps += [dict(id="general_plan",use="object.get_object@1.0.0",**{"with":dict(object=dict(ref="steps.general"),field=dict(value="plan"))}),dict(id="general_sizes",use="object.get_array@1.0.0",**{"with":dict(object=dict(ref="steps.general_plan"),field=dict(value="class_sizes"))}),dict(id="k",use=OPS[0][1]+"@1.0.0",**{"with":dict(sizes=dict(ref="steps.general_sizes"),minimum_size=dict(ref="inputs.general_minimum_size"))})]
 outs["k"]=dict(ref="steps.k");want["k"]=reference("k",dict(sizes=want["general"]["plan"]["class_sizes"],minimum_size=FIX["general"]["minimum_size"]))
 return dict(schema=1,name="privacy_lab",inputs=ins,steps=steps,outputs=outs),data,want
def loom(d):
 s="loom 1;\nformula "+d["name"]+";\n"
 for p,t in d["inputs"].items():s+=f"input {p}: {t};\n"
 for st in d["steps"]:
  a=", ".join(p+" = "+("$"+v["ref"] if "ref" in v else json.dumps(v["value"])) for p,v in st["with"].items());s+=f"let {st['id']} = {st['use']}({a});\n"
 return s+"".join(f"output {k} = ${v['ref']};\n" for k,v in d["outputs"].items())
def cases():
 yield from FIX.items();rng=random.Random(101)
 for _ in range(8):
  yield "k",dict(sizes=[rng.randint(1,7) for _ in range(4)],minimum_size=rng.randint(1,7))
  h=[[rng.randrange(4),rng.randrange(4),rng.randint(1,4)] for _ in range(3)];yield "l",dict(histograms=h,minimum_distinct=rng.randint(1,3));yield "t",dict(histograms=h,positions=[-2,0,5],maximum_distance=R(rng.randrange(7),2))
  rows=[[rng.randrange(3),rng.randrange(2)] for _ in range(6)];yield "general",dict(GENERAL,rows=rows,minimum_size=rng.randint(1,6))
  yield "partition",dict(rows=[[rng.randrange(-4,5),rng.randrange(-4,5)] for _ in range(9)],minimum_size=rng.randint(1,4))
  yield "sensitivity",dict(outputs=[[rng.randrange(-7,8),rng.randrange(-7,8)] for _ in range(3)],adjacency=ADJ)
  w=[[rng.randrange(4),rng.randrange(4),rng.randint(1,4)] for _ in range(3)];yield "pure",dict(weights=w,adjacency=ADJ);yield "delta",dict(weights=w,adjacency=ADJ,multiplier=R(rng.randint(1,4),1))
  yield "product",dict(channels=[w,[[1,1],[1,0],[0,1]]],adjacency=ADJ,multiplier=R(2,1))
  yield "distribution",dict(left=w[0],right=w[1]);yield "bayes",dict(weights=w,prior_weights=[1,0,2])
 yield "sensitivity",dict(outputs=[[-2**63],[2**63-1]],adjacency=[dict(left=0,right=1)])
 yield "t",dict(histograms=[[1,0],[0,1]],positions=[-2**63,2**63-1],maximum_distance=R(1,1))
 yield "pure",dict(weights=[[1,1],[1,1]],adjacency=[dict(left=0,right=1)])
 yield "distribution",dict(left=[1,0,0],right=[0,1,0])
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
 for k,x in checks:reference(k,x)
 if a.oracle_only:print("PASS independent fixture and",len(checks),"positive references; native not run");return
 ops={k:(op,p) for k,op,p in OPS};binary=str(a.binary.resolve(strict=True))
 bad=[("k","sizes",[0]),("l","histograms",[[0,0]]),("t","positions",[0,0,1]),("general","hierarchies",[[[0,1,2],[0,0,0],[0,1,0]],H[1]]),("partition","minimum_size",7),("sensitivity","adjacency",[dict(left=0,right=1),dict(left=1,right=0)]),("pure","weights",[[0,0]]),("delta","multiplier",R(1,2)),("product","channels",[W]),("distribution","right",[0,0,0]),("bayes","prior_weights",[0,0,0])]
 with tempfile.TemporaryDirectory() as td:
  root=Path(td)
  def one(k):
   op,p=ops[k];return dict(schema=1,name="privacy_case",inputs=p,steps=[dict(id="r",use=op+"@1.0.0",**{"with":{f:dict(ref="inputs."+f) for f in p}})],outputs=dict(result=dict(ref="steps.r")))
  def run(d,x,y,refuse=False):
   p=root/"formula.json";l=root/"formula.loom";i=root/"input.json";p.write_text(json.dumps(d));l.write_text(loom(d));i.write_text(json.dumps(x))
   rs=[subprocess.run([binary,cmd,str(f),"--input",str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30) for cmd,f in (("run",p),("run-text",l))]
   if refuse:assert all(r.returncode==1 and not r.stdout.strip() for r in rs);return
   assert all(r.returncode==0 and not r.stderr for r in rs),[(r.returncode,r.stderr) for r in rs];assert rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout),y)
  d,x,y=bundle();run(d,x,y)
  for k,x in checks:run(one(k),x,dict(result=reference(k,x)))
  for k,p,v in bad:run(one(k),dict(FIX[k],**{p:v}),None,True)
 print("PASS",len(checks),"dual positives",len(bad),"whole refusals and 13-step fixture")
if __name__=="__main__":main()
