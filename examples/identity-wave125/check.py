"""Independent finite registry evidence models; synthetic identities, no real data."""
import itertools,json,sys,tempfile,subprocess,random,math
from fractions import Fraction as F
from pathlib import Path
P=Path(__file__).parent
OPS=[
("matching","records.optimal_weighted_bipartite_link_support_int",dict(left_count="int64",right_count="int64",edges="records"),"i125Matching"),
("partition","records.maximum_weight_multisource_identity_partition_int",dict(sources="array",pairs="records",cannot_link="records"),"i125Partition"),
("repair","records.minimum_weight_identity_constraint_deletion_int",dict(node_count="int64",evidence="records"),"i125Repair"),
("track","records.minimum_cost_temporal_track_cover_int",dict(nodes="records",links="records"),"i125Track"),
("blocking","records.audit_labeled_blocking_pass_coverage",dict(truth="records",passes="array",left_count="int64",right_count="int64"),"i125Blocking"),
("transitions","metrics.discrete_unknown_state_transition_bounds_int",dict(states="array"),"i125Transitions"),
("duration","metrics.transition_budget_held_presence_duration_bounds_int",dict(ticks="array",states="array",end="int64",budget="int64"),"i125Duration"),
("price","metrics.matched_comparable_bilateral_price_indices_int",dict(before="records",after="records",before_tick="int64",after_tick="int64"),"i125Price"),
("rand","metrics.partial_label_rand_agreement_bounds_int",dict(predicted="array",known="array"),"i125Rand"),
("coverage","records.maximum_budgeted_source_family_evidence_coverage_int",dict(candidates="records",requirements="records",budget="int64"),"i125Coverage"),
("capture","metrics.finite_capture_overlap_population_compatibility_int",dict(first="int64",second="int64",overlap="int64",maximum_population="int64",alpha_numerator="int64",alpha_denominator="int64"),"i125Capture")]
def exact(a,b):
 assert type(a) is type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:exact(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):exact(x,y)
 else:assert a==b,(a,b)
def ratio(a,b):return str(F(a,b)) if b else None
def partitions(n):
 # Independent all label assignments normalized to restricted growth, deduplicated.
 def canon(x):
  p={};return tuple(p.setdefault(v,len(p)) for v in x)
 return sorted({canon(x) for x in itertools.product(range(n),repeat=n)})
def matching(d):
 l=d["left_count"];r=d["right_count"];w={(x["left"],x["right"]):x["weight"] for x in d["edges"]};xs=[]
 for a in itertools.product(range(-1,r),repeat=l):
  pairs=[(i,j) for i,j in enumerate(a) if j>=0]
  if len({j for i,j in pairs})!=len(pairs) or any(p not in w for p in pairs):continue
  xs.append((sum(w[p] for p in pairs),a))
 best=max(v for v,a in xs);opts=[a for v,a in xs if v==best];edges=[]
 for x in d["edges"]:
  i,j=x["left"],x["right"];n=sum(a[i]==j for a in opts);edges.append(dict(left=i,right=j,possible=n>0,necessary=n==len(opts),optimal_count=n))
 return dict(score=best,optimal_count=len(opts),edges=edges,left_unmatched_counts=[sum(a[i]<0 for a in opts) for i in range(l)])
def partition(d):
 src=d["sources"];n=len(src);opts=[]
 for p in partitions(n):
  if any(p[i]==p[j] and src[i]==src[j] for i,j in itertools.combinations(range(n),2)):continue
  if any(p[x["left"]]==p[x["right"]] for x in d["cannot_link"]):continue
  z=sum(x["weight"] for x in d["pairs"] if p[x["left"]]==p[x["right"]]);opts.append((z,p))
 best=max(z for z,p in opts);a=[p for z,p in opts if z==best]
 return dict(score=best,optimal_count=len(a),partition=list(a[0]),pairs=[dict(left=i,right=j,possible=any(p[i]==p[j] for p in a),necessary=all(p[i]==p[j] for p in a)) for i,j in itertools.combinations(range(n),2)])
def repair(d):
 a=[]
 for p in partitions(d["node_count"]):
  ids=[i for i,x in enumerate(d["evidence"]) if (p[x["left"]]==p[x["right"]])!=x["same"]];a.append((sum(d["evidence"][i]["cost"] for i in ids),p,ids))
 cost=min(z for z,p,i in a);q=[(p,i) for z,p,i in a if z==cost];p,i=q[0];return dict(minimum_deleted_cost=cost,optimal_count=len(q),partition=list(p),deleted_ordinals=i)
def track(d):
 a=d["nodes"];n=len(a);links={(x["left"],x["right"]):x["weight"] for x in d["links"]};opts=[]
 for x in itertools.product(range(-1,n),repeat=n):
  pairs=[(i,j) for i,j in enumerate(x) if j>=0];incoming={j for i,j in pairs}
  if len(incoming)!=len(pairs) or any(p not in links for p in pairs):continue
  cost=sum(links[p] for p in pairs)+sum(v["start_cost"] for i,v in enumerate(a) if i not in incoming)+sum(v["end_cost"] for i,v in enumerate(a) if x[i]<0)
  opts.append((cost,x))
 cost,x=min(opts);seen={j for j in x if j>=0};tracks=[]
 for i in range(n):
  if i in seen:continue
  t=[]
  while i>=0:t.append(i);i=x[i]
  tracks.append(t)
 return dict(cost=cost,tracks=tracks)
def blocking(d):
 pair=lambda x:(x["left"],x["right"]);truth=set(map(pair,d["truth"]));union=set();rows=[]
 for i,p in enumerate(d["passes"]):
  s=set(map(pair,p));new=s-union;union|=s;rows.append(dict(pass_=i,candidates=len(s),truth_hits=len(s&truth),new_candidates=len(new),new_truth_hits=len(new&truth),cumulative_truth_recall=ratio(len(union&truth),len(truth))))
 for x in rows:x["pass"]=x.pop("pass_")
 return dict(passes=rows,union_candidates=len(union),truth_hits=len(union&truth),declared_truth_recall=ratio(len(union&truth),len(truth)),declared_truth_fraction=ratio(len(union&truth),len(union)))
def completions(a):return itertools.product(*[(0,1) if v is None else (v,) for v in a])
def change(a):return sum(x!=y for x,y in zip(a,a[1:]))
def transitions(d):
 a=list(completions(d["states"]));# Go tie: lowest final state, then lowest predecessors backwards.
 lo=min(a,key=lambda x:(change(x),x[::-1]));hi=min(a,key=lambda x:(-change(x),x[::-1]))
 return dict(minimum=change(lo),maximum=change(hi),minimum_completion=list(lo),maximum_completion=list(hi))
def duration(d):
 ticks=d["ticks"]+[d["end"]];values=[sum(s*(b-a) for s,a,b in zip(x,ticks,ticks[1:])) for x in completions(d["states"]) if change(x)<=d["budget"]]
 return dict(feasible=bool(values),minimum_present_ticks=min(values) if values else None,maximum_present_ticks=max(values) if values else None)
def price(d):
 a={x["id"]:x for x in d["before"]};b={x["id"]:x for x in d["after"]};bad={k for k in a.keys()&b.keys() if (a[k]["currency"],a[k]["unit"])!=(b[k]["currency"],b[k]["unit"])};keys=(a.keys()&b.keys())-bad;groups=[]
 for c in sorted({a[k]["currency"] for k in keys}):
  ids=sorted(k for k in keys if a[k]["currency"]==c)
  l=F(sum(b[k]["price"]*a[k]["quantity"] for k in ids),sum(a[k]["price"]*a[k]["quantity"] for k in ids));p=F(sum(b[k]["price"]*b[k]["quantity"] for k in ids),sum(a[k]["price"]*b[k]["quantity"] for k in ids));groups.append(dict(currency=c,matched_ids=ids,laspeyres=str(l),paasche=str(p),fisher_squared=str(l*p)))
 return dict(groups=groups,before_only=sorted(a.keys()-b.keys()),after_only=sorted(b.keys()-a.keys()),incompatible=sorted(bad))
def rand(d):
 p=d["predicted"];k=d["known"];pairs=list(itertools.combinations(range(len(p)),2));opts=[]
 for x in partitions(len(p)):
  if any(k[i] is not None and k[j] is not None and (k[i]==k[j])!=(x[i]==x[j]) for i,j in pairs):continue
  opts.append((sum((p[i]==p[j])==(x[i]==x[j]) for i,j in pairs),x))
 lo,a=min(opts);hi,b=min(opts,key=lambda q:(-q[0],q[1]))
 return dict(completion_count=len(opts),pair_count=len(pairs),minimum_agreement=lo,maximum_agreement=hi,minimum_rand=ratio(lo,len(pairs)),maximum_rand=ratio(hi,len(pairs)),minimum_partition=list(a),maximum_partition=list(b))
def coverage(d):
 a=d["candidates"];q=d["requirements"];opts=[]
 for n in range(len(a)+1):
  for ids in itertools.combinations(range(len(a)),n):
   cost=sum(a[i]["cost"] for i in ids)
   if cost>d["budget"]:continue
   counts=[len({a[i]["family"] for i in ids if x["field"] in a[i]["fields"]}) for x in q];score=sum(x["weight"] for x,c in zip(q,counts) if c>=x["min_families"]);opts.append((-score,cost,sum(1<<i for i in ids),ids,counts))
 score,cost,_,ids,counts=min(opts)
 return dict(score=-score,cost=cost,selected=list(ids),requirements=[dict(field=x["field"],families=c,covered=c>=x["min_families"]) for x,c in zip(q,counts)])
def capture(d):
 a,b,o=d["first"],d["second"],d["overlap"]
 if not o:return dict(status="abstain_zero_overlap",compatible_populations=[])
 out=[];threshold=F(d["alpha_numerator"],2*d["alpha_denominator"])
 for n in range(a+b-o,d["maximum_population"]+1):
  # independent combinatorial counting of sample-B subsets, overlap with known A.
  weights={k:math.comb(a,k)*math.comb(n-a,b-k) for k in range(max(0,a+b-n),min(a,b)+1)};total=sum(weights.values())
  if F(sum(v for k,v in weights.items() if k<=o),total)>=threshold and F(sum(v for k,v in weights.items() if k>=o),total)>=threshold:out.append(n)
 return dict(status="compatible_set" if out else "empty_compatible_set",compatible_populations=out)
REF=[matching,partition,repair,track,blocking,transitions,duration,price,rand,coverage,capture]
def fixture():
 def pair(i,j,w=None):return dict(left=i,right=j,**({"weight":w} if w is not None else {}))
 def q(id,t,c,u,p,n):return dict(id=id,tick=t,currency=c,unit=u,price=p,quantity=n)
 return [
 dict(left_count=3,right_count=2,edges=[pair(0,0,4),pair(0,1,4),pair(1,0,4),pair(1,1,4),pair(2,1,0)]),
 dict(sources=["a","b","c","a"],pairs=[pair(0,1,4),pair(1,2,3),pair(0,2,-2),pair(1,3,4)],cannot_link=[pair(2,3)]),
 dict(node_count=3,evidence=[dict(left=0,right=1,same=True,cost=3),dict(left=1,right=2,same=True,cost=2),dict(left=0,right=2,same=False,cost=4)]),
 dict(nodes=[dict(tick=t,start_cost=4,end_cost=3) for t in [1,2,2,3]],links=[pair(0,1,1),pair(0,2,1),pair(1,3,2),pair(2,3,1)]),
 dict(left_count=3,right_count=3,truth=[pair(0,0),pair(1,2)],passes=[[pair(0,0),pair(0,1)],[pair(0,0),pair(1,2)]]),
 dict(states=[0,None,None,1,None,0]),
 dict(ticks=[0,2,5,7],states=[0,None,1,None],end=10,budget=2),
 dict(before_tick=1,after_tick=2,before=[q("a",1,"RUB","m",10,2),q("b",1,"RUB","unit",5,4),q("c",1,"RUB","m",7,1),q("d",1,"USD","m",3,1)],after=[q("a",2,"RUB","m",12,3),q("b",2,"RUB","unit",7,2),q("d",2,"USD","kg",4,1),q("e",2,"RUB","m",9,1)]),
 dict(predicted=["a","a","b","c"],known=["x",None,"y",None]),
 dict(candidates=[dict(family="a",fields=["x","y"],cost=2),dict(family="a",fields=["x"],cost=1),dict(family="b",fields=["x"],cost=2),dict(family="c",fields=["y"],cost=3)],requirements=[dict(field="x",weight=5,min_families=2),dict(field="y",weight=2,min_families=1)],budget=4),
 dict(first=5,second=6,overlap=3,maximum_population=30,alpha_numerator=1,alpha_denominator=10)]
def examples():
 inputs={};ports={};steps=[];out={};source="loom 1;\nformula identity_wave125;\n"
 for (name,op,ps,_),d,f in zip(OPS,fixture(),REF):
  for k,t in ps.items():key=name+"_"+k;inputs[key]=d[k];ports[key]=t;source+=f"input {key}: {t};\n"
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+name+"_"+k) for k in ps}}));out[name]=f(d)
 for name,op,ps,_ in OPS:source+=f"let {name} = {op}@1.0.0("+", ".join(k+"=$inputs."+name+"_"+k for k in ps)+");\n"
 for name,*_ in OPS:source+=f"output {name} = $steps.{name};\n"
 return inputs,dict(schema=1,name="identity_wave125",inputs=ports,steps=steps,outputs={name:dict(ref="steps."+name) for name,*_ in OPS}),source,out
def cases():
 for i,d in enumerate(fixture()):yield i,d
 r=random.Random(125)
 for _ in range(10):
  yield 0,dict(left_count=3,right_count=3,edges=[dict(left=i,right=j,weight=r.randrange(-3,4)) for i,j in itertools.product(range(3),repeat=2) if r.randrange(2)])
  yield 1,dict(sources=[r.choice(["a","b","c"]) for j in range(4)],pairs=[dict(left=i,right=j,weight=r.randrange(-3,4)) for i,j in itertools.combinations(range(4),2)],cannot_link=[])
  yield 2,dict(node_count=4,evidence=[dict(left=i,right=j,same=bool(r.randrange(2)),cost=r.randrange(1,5)) for i,j in itertools.combinations(range(4),2)])
  yield 3,dict(nodes=[dict(tick=i,start_cost=r.randrange(5),end_cost=r.randrange(5)) for i in range(4)],links=[dict(left=i,right=j,weight=r.randrange(5)) for i,j in itertools.combinations(range(4),2) if r.randrange(2)])
  pairs=[dict(left=i,right=j) for i,j in itertools.product(range(3),repeat=2)]
  yield 4,dict(left_count=3,right_count=3,truth=r.sample(pairs,r.randrange(5)),passes=[r.sample(pairs,r.randrange(5)) for j in range(3)])
  states=[r.choice([0,1,None]) for i in range(5)];yield 5,dict(states=states);yield 6,dict(ticks=[0,1,3,6,9],states=states,end=10,budget=r.randrange(5))
  d=fixture()[7]
  for x in d["before"]+d["after"]:x["price"]=r.randrange(1,20);x["quantity"]=r.randrange(1,20)
  yield 7,d
  yield 8,dict(predicted=[r.choice(["a","b"]) for j in range(5)],known=[r.choice(["x","y",None]) for j in range(5)])
  d=fixture()[9];d["budget"]=r.randrange(8);yield 9,d
  a,b=r.randrange(1,8),r.randrange(1,8);yield 10,dict(first=a,second=b,overlap=r.randrange(min(a,b)+1),maximum_population=20,alpha_numerator=1,alpha_denominator=5)
def refusals():
 for i,d in enumerate(fixture()):
  q=json.loads(json.dumps(d));q[next(iter(q))]=False;yield i,q
 yield 0,dict(left_count=9,right_count=1,edges=[])
 yield 3,dict(nodes=[dict(tick=1,start_cost=1,end_cost=1)]*2,links=[dict(left=0,right=1,weight=1)])
 yield 6,dict(ticks=[1,1],states=[0,1],end=2,budget=1)
 yield 7,dict(before=[],after=[],before_tick=2,after_tick=1)
 yield 10,dict(first=5,second=5,overlap=2,maximum_population=7,alpha_numerator=1,alpha_denominator=10)
def main():
 inputs,formula,source,out=examples()
 if sys.argv[1:]==["--write-fixtures"]:
  for k,v in (("input.json",inputs),("formula.json",formula),("expected.json",out)):(P/k).write_text(json.dumps(v,indent=2)+"\n")
  (P/"formula.loom").write_text(source);return
 exact(inputs,json.loads((P/"input.json").read_text()));exact(formula,json.loads((P/"formula.json").read_text()));exact(out,json.loads((P/"expected.json").read_text()));assert source==(P/"formula.loom").read_text()
 tests=[(i,d,REF[i](d)) for i,d in cases()];assert len(tests)==121
 # all ternary length-5 state vectors and finite transition budgets, direct exhaustive completion.
 for s in itertools.product([0,1,None],repeat=5):
  q=transitions(dict(states=list(s)));assert q["minimum"]<=q["maximum"]
  for b in range(5):
   z=duration(dict(ticks=[0,1,3,6,9],states=list(s),end=10,budget=b));assert z["feasible"]==(b>=q["minimum"])
 print(f"oracle-only {len(tests)} finite positives + bundle +243 state vectors/1215 budgets; native {len(tests)}/{len(list(refusals()))} planned")
 if sys.argv[1:]==["--oracle-only"]:return
 if len(sys.argv)!=2:raise SystemExit("provide exact native binary")
 exe=str(Path(sys.argv[1]).resolve(strict=True))
 def call(*args):return subprocess.run([exe,*map(str,args)],capture_output=True,timeout=60)
 a=call("run-text",P/"formula.loom","--input",P/"input.json");b=call("run",P/"formula.json","--input",P/"input.json")
 assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout;exact(json.loads(a.stdout),out)
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);i=p/"input.json";j=p/"formula.json";l=p/"formula.loom"
  for ix,d,w,bad in [(x,y,z,False) for x,y,z in tests]+[(x,y,None,True) for x,y in refusals()]:
   name,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name="identity125_"+name,inputs=ports,steps=[dict(id="result",use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.result")))))
   l.write_text("loom 1; formula identity125_"+name+"; "+"".join("input "+k+": "+v+"; " for k,v in ports.items())+"let result = "+op+"@1.0.0("+", ".join(k+"=$inputs."+k for k in ports)+"); output result=$steps.result;\n");i.write_text(json.dumps(d))
   a=call("run-text",l,"--input",i);b=call("run",j,"--input",i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print("native dual DSL PASS")
if __name__=="__main__":main()
