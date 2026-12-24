"""Independent finite relational model references. No SQL or DB access."""
import itertools,json,sys,tempfile,subprocess,random,math
from fractions import Fraction as F
from pathlib import Path
P=Path(__file__).parent
OPS=[
("gyo","schema.reduce_gyo_hypergraph_acyclicity",dict(edges="array"),"d124GYO"),
("semi","records.reduce_acyclic_join_tree_semijoins_int",dict(relations="array",parents="array"),"d124Semijoin"),
("cover","optimization.minimum_weighted_fractional_edge_cover_int",dict(edges="array",costs="array"),"d124Cover"),
("hist","storage.estimate_exact_equijoin_frequency_cardinality_int",dict(left="records",right="records"),"d124Hist"),
("merge","storage.model_merge_join_duplicate_buffer_cost_int",dict(left="records",right="records",memory_rows="int64"),"d124Merge"),
("hash","storage.model_hash_partition_join_spill_int",dict(partitions="records",memory_rows="int64"),"d124Hash"),
("index","sql.audit_declared_composite_index_prefix",dict(index_fields="array",predicates="records",projected="array"),"d124Index"),
("portfolio","optimization.minimum_budgeted_workload_index_cost_int",dict(sizes="array",baseline="array",costs="array",budget="int64"),"d124Portfolio"),
("predicate","sql.evaluate_saved_three_valued_predicate",dict(rows="records",predicate="object"),"d124Predicate"),
("anti","sql.compare_null_aware_anti_join_predicates_int",dict(left="array",right="array"),"d124Anti"),
("provenance","records.enumerate_minimal_positive_join_provenance_int",dict(relations="array",projected="array"),"d124Provenance")]
def exact(a,b):
 assert type(a) is type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:exact(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):exact(x,y)
 else:assert a==b,(a,b)
def join_tree_exists(edges):
 n=len(edges)
 if n==1:return True
 for g in itertools.combinations(itertools.combinations(range(n),2),n-1):
  seen={0}
  while True:
   nxt=seen|{v for a,b in g for u,v in [(a,b),(b,a)] if u in seen}
   if nxt==seen:break
   seen=nxt
  if len(seen)!=n:continue
  if all(sum(s in edges[a] and s in edges[b] for a,b in g)==sum(s in e for e in edges)-1 for s in set().union(*edges)):return True
 return False
def gyo(d):
 live={i:set(s) for i,s in enumerate(d["edges"])};steps=[]
 while live:
  pairs=[(i,j) for i,j in itertools.permutations(sorted(live),2) if live[i]<=live[j]]
  if pairs:i,j=min(pairs);del live[i];steps.append(dict(kind="edge",edge=i,contained_in=j));continue
  fields=set().union(*live.values());single=sorted(s for s in fields if sum(s in a for a in live.values())==1)
  if single:s=single[0];i=next(i for i,a in live.items() if s in a);live[i].remove(s);steps.append(dict(kind="vertex",edge=i,field=s));continue
  empty=[i for i,a in live.items() if not a]
  if empty:i=min(empty);del live[i];steps.append(dict(kind="empty",edge=i));continue
  break
 assert (not live)==join_tree_exists(list(map(set,d["edges"])))
 return dict(acyclic=not live,steps=steps,remaining=[dict(edge=i,fields=sorted(s)) for i,s in sorted(live.items())])
def joinrows(rel,values=lambda x:x):
 for ids in itertools.product(*(range(len(r["rows"])) for r in rel)):
  b={};ok=True
  for r,i in zip(rel,ids):
   for k,v in zip(r["fields"],values(r["rows"][i])):
    if k in b and b[k]!=v:ok=False
    b[k]=v
  if ok:yield ids,b
def semi(d):
 rel=d["relations"];active=[set() for _ in rel]
 for ids,b in joinrows(rel):
  for i,j in enumerate(ids):active[i].add(j)
 return dict(relations=[dict(relation=i,ordinals=sorted(s)) for i,s in enumerate(active)],join_empty=any(not s for s in active))
def det(a):
 return sum((-1)**sum(p[i]>p[j] for i in range(len(p)) for j in range(i+1,len(p)))*math.prod(a[i][j] for i,j in enumerate(p)) for p in itertools.permutations(range(len(a))))
def solve(a,b):
 z=det(a)
 return [F(det([[b[i] if j==k else a[i][j] for j in range(len(b))] for i in range(len(b))]),z) for k in range(len(b))] if z else None
def cover(d):
 e=d["edges"];c=d["costs"];n=len(e);fields=sorted(set().union(*map(set,e)));a=[[int(s in t) for t in e] for s in fields];constraints=[(r,1) for r in a]
 for i in range(n):
  z=[int(i==j) for j in range(n)];constraints.extend([(z,0),(z,1)])
 cand=[]
 for rows in itertools.combinations(constraints,n):
  x=solve([r for r,v in rows],[v for r,v in rows])
  if x is not None and all(0<=v<=1 for v in x) and all(sum(v*w for v,w in zip(r,x))>=1 for r in a):cand.append((sum(v*w for v,w in zip(x,c)),tuple(x)))
 z,x=min(cand)
 return dict(weights=list(map(str,x)),cost=str(z),coverage=[dict(field=s,coverage=str(sum(v*w for v,w in zip(r,x)))) for s,r in zip(fields,a)])
def hist(d):
 a=d["left"];b=d["right"];pairs=[(x,y) for x in a for y in b if x["key"] is not None and x["key"]==y["key"]];l=sum(x["count"] for x,y in pairs);r=sum(y["count"] for x,y in pairs)
 return dict(inner_rows=str(sum(x["count"]*y["count"] for x,y in pairs)),matched_left=l,matched_right=r,unmatched_left=sum(x["count"] for x in a)-l,unmatched_right=sum(x["count"] for x in b)-r)
def merge(d):
 a={x["key"]:x["count"] for x in d["left"] if x["key"] is not None};b={x["key"]:x["count"] for x in d["right"] if x["key"] is not None};rows=[]
 for k in sorted(a.keys()&b.keys()):
  x,y=a[k],b[k];small=min(x,y);w=max(0,small-d["memory_rows"]);rows.append(dict(key=k,buffer_side="left" if x<=y else "right",buffer_rows=small,spill_writes=w,spill_reads=str(w*max(x,y))))
 return dict(groups=rows,spill_writes=sum(x["spill_writes"] for x in rows),spill_reads=str(sum(int(x["spill_reads"]) for x in rows)))
def hashmodel(d):
 rows=[]
 for i,x in enumerate(d["partitions"]):
  l,r=x["left"],x["right"];s="empty" if not l*r else "resident" if min(l,r)<=d["memory_rows"] else "needs_repartition";rows.append(dict(partition=i,build_side="none" if s=="empty" else "left" if l<=r else "right",status=s,modeled_extra_io_rows=2*(l+r) if s=="needs_repartition" else 0))
 return dict(partitions=rows,modeled_extra_io_rows=sum(x["modeled_extra_io_rows"] for x in rows))
def index(d):
 f=d["index_fields"];p=d["predicates"];by={x["field"]:i for i,x in enumerate(p)};prefix=[]
 for k in range(1,len(f)+1):
  if all(s in by and p[by[s]]["op"]=="eq" for s in f[:k-1]) and f[k-1] in by:prefix=[by[s] for s in f[:k]]
  else:break
 return dict(prefix_predicates=prefix,residual_predicates=[i for i in range(len(p)) if i not in prefix],covering=set(d["projected"]+[x["field"] for x in p])<=set(f),seek_prefix_length=len(prefix))
def portfolio(d):
 sizes=d["sizes"];base=d["baseline"];rows=d["costs"];cand=[]
 for k in range(len(sizes)+1):
  for ids in itertools.combinations(range(len(sizes)),k):
   b=sum(sizes[i] for i in ids)
   if b>d["budget"]:continue
   v=[min([x]+[r[i] for i in ids]) for x,r in zip(base,rows)];cand.append((sum(v),b,sum(1<<i for i in ids),ids,v))
 total,b,_,ids,v=min(cand);return dict(selected=list(ids),bytes=b,cost=total,savings=sum(base)-total,query_costs=v)
def pred(z,m):
 op=z["op"];value=lambda a:m[a["field"]] if "field" in a else a["value"]
 if op in ("and","or"):
  a=[pred(x,m) for x in z["args"]]
  if op=="and":return False if False in a else None if None in a else True
  return True if True in a else None if None in a else False
 if op=="not":
  a=pred(z["arg"],m);return None if a is None else not a
 if op in ("is_null","is_not_null"):return (value(z["arg"]) is None)==(op=="is_null")
 a,b=value(z["left"]),value(z["right"])
 if a is None or b is None:return None
 return {"eq":lambda:a==b,"ne":lambda:a!=b,"lt":lambda:a<b,"le":lambda:a<=b,"gt":lambda:a>b,"ge":lambda:a>=b}[op]()
def predicate(d):
 vals=[pred(d["predicate"],m) for m in d["rows"]];return dict(truth=["unknown" if x is None else "true" if x else "false" for x in vals],selected=[i for i,x in enumerate(vals) if x is True])
def anti(d):
 a=d["left"];b=d["right"];rows=[];ni=[];ne=[]
 for i,x in enumerate(a):
  cmp=[None if x is None or y is None else x==y for y in b];ex=any(v is True for v in cmp);v="false" if ex else "unknown" if None in cmp else "true";w="false" if ex else "true"
  if v=="true":ni.append(i)
  if w=="true":ne.append(i)
  rows.append(dict(not_in=v,not_exists=w))
 return dict(truth=rows,not_in_selected=ni,not_exists_selected=ne)
def provenance(d):
 a=d["relations"];proj=d["projected"];data={}
 for ids,b in joinrows(a,lambda r:r["values"]):
  key=tuple(b[s] for s in proj);tokens=frozenset(r["rows"][i]["token"] for r,i in zip(a,ids));data.setdefault(key,set()).add(tokens)
 return dict(rows=[dict(values=list(k),minimal_supports=sorted(sorted(s) for s in sets if not any(t<s for t in sets))) for k,sets in sorted(data.items())])
REF=[gyo,semi,cover,hist,merge,hashmodel,index,portfolio,predicate,anti,provenance]
def fixture():
 rel=[dict(fields=["a","b"],rows=[[1,2],[2,3],[1,4]]),dict(fields=["b","c"],rows=[[2,8],[3,9],[5,10]]),dict(fields=["c"],rows=[[8],[10]])]
 l=[dict(key=1,count=4),dict(key=2,count=2),dict(key=None,count=3)];r=[dict(key=1,count=5),dict(key=3,count=2),dict(key=None,count=1)]
 return [
 dict(edges=[["a","b"],["b","c"],["c","d"]]),
 dict(relations=rel,parents=[-1,0,1]),
 dict(edges=[["a","b"],["b","c"],["a","c"]],costs=[1,1,1]),
 dict(left=l,right=r),dict(left=l,right=r,memory_rows=2),
 dict(partitions=[dict(left=4,right=2),dict(left=5,right=6),dict(left=0,right=10)],memory_rows=3),
 dict(index_fields=["a","b","c"],predicates=[dict(field="c",op="eq"),dict(field="a",op="eq"),dict(field="b",op="range")],projected=["c"]),
 dict(sizes=[3,2,4],baseline=[10,9],costs=[[2,5,0],[7,2,4]],budget=5),
 dict(rows=[dict(a=1,b=None),dict(a=2,b=3),dict(a=None,b=4),dict(a=3,b=1)],predicate=dict(op="and",args=[dict(op="ge",left=dict(field="a"),right=dict(value=2)),dict(op="not",arg=dict(op="eq",left=dict(field="b"),right=dict(value=1)))])),
 dict(left=[None,1,2,3],right=[None,1,3]),
 dict(relations=[dict(fields=["a","b"],rows=[dict(values=[1,2],token="x"),dict(values=[1,2],token="y")]),dict(fields=["b"],rows=[dict(values=[2],token="x"),dict(values=[2],token="z")])],projected=["a"])]
def examples():
 inputs={};ports={};steps=[];out={};source="loom 1;\nformula relational_wave124;\n"
 for (name,op,ps,_),d,f in zip(OPS,fixture(),REF):
  for k,t in ps.items():key=name+"_"+k;inputs[key]=d[k];ports[key]=t;source+=f"input {key}: {t};\n"
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+name+"_"+k) for k in ps}}));out[name]=f(d)
 for name,op,ps,_ in OPS:source+=f"let {name} = {op}@1.0.0("+", ".join(k+"=$inputs."+name+"_"+k for k in ps)+");\n"
 for name,*_ in OPS:source+=f"output {name} = $steps.{name};\n"
 return inputs,dict(schema=1,name="relational_wave124",inputs=ports,steps=steps,outputs={name:dict(ref="steps."+name) for name,*_ in OPS}),source,out
def cases():
 for i,d in enumerate(fixture()):yield i,d
 r=random.Random(124)
 for _ in range(10):
  edges=[sorted(r.sample(["a","b","c","d"],r.randrange(1,4))) for i in range(3)]
  yield 0,dict(edges=edges);yield 2,dict(edges=edges,costs=[r.randrange(1,4) for j in edges])
  rel=fixture()[1]["relations"]
  for a in rel:a["rows"]=[[r.randrange(3) for f in a["fields"]] for j in range(4)]
  yield 1,dict(relations=rel,parents=[-1,0,1])
  l=[dict(key=k,count=r.randrange(1,7)) for k in r.sample([None,0,1,2],3)];rr=[dict(key=k,count=r.randrange(1,7)) for k in r.sample([None,0,1,2],3)]
  yield 3,dict(left=l,right=rr);yield 4,dict(left=l,right=rr,memory_rows=r.randrange(5))
  yield 5,dict(partitions=[dict(left=r.randrange(6),right=r.randrange(6)) for j in range(4)],memory_rows=r.randrange(5))
  yield 6,dict(index_fields=["a","b","c"],predicates=[dict(field=k,op=r.choice(["eq","range"])) for k in r.sample(["a","b","c","d"],3)],projected=r.sample(["a","b","c","d"],2))
  yield 7,dict(sizes=[1,2,3],baseline=[5,5,5],costs=[[r.randrange(7) for j in range(3)] for k in range(3)],budget=r.randrange(7))
  yield 8,dict(rows=[dict(a=r.choice([None,0,1,2]),b=r.choice([None,0,1,2])) for j in range(5)],predicate=fixture()[8]["predicate"])
  yield 9,dict(left=[r.choice([None,0,1]) for j in range(4)],right=[r.choice([None,0,1]) for j in range(r.randrange(5))])
  rel=fixture()[10]["relations"]
  for a in rel:a["rows"]=[dict(values=[r.randrange(2) for k in a["fields"]],token=r.choice(["a","b","c"])) for j in range(4)]
  yield 10,dict(relations=rel,projected=["a"])
def refusals():
 for i,d in enumerate(fixture()):
  q=json.loads(json.dumps(d));q[next(iter(q))]=False;yield i,q
 yield 1,dict(relations=[dict(fields=["a"],rows=[[1]]),dict(fields=["b"],rows=[[1]]),dict(fields=["a"],rows=[[1]])],parents=[-1,0,1])
 yield 2,dict(edges=[["a"]]*6,costs=[1]*6)
 yield 3,dict(left=[dict(key=None,count=1)]*2,right=[])
 yield 8,dict(rows=[dict(a=None)],predicate=dict(op="eq",left=dict(field="a"),right=dict(field="b")))
 yield 10,dict(relations=[dict(fields=["x"],rows=[dict(values=[0],token="a")])],projected=["y"])
def main():
 inputs,formula,source,out=examples()
 if sys.argv[1:]==["--write-fixtures"]:
  for k,v in (("input.json",inputs),("formula.json",formula),("expected.json",out)):(P/k).write_text(json.dumps(v,indent=2)+"\n")
  (P/"formula.loom").write_text(source);return
 exact(inputs,json.loads((P/"input.json").read_text()));exact(formula,json.loads((P/"formula.json").read_text()));exact(out,json.loads((P/"expected.json").read_text()));assert source==(P/"formula.loom").read_text()
 tests=[(i,d,REF[i](d)) for i,d in cases()];assert len(tests)==121
 # Exhaustively cross-check GYO vs join-tree existence for three nonempty edges on 3 fields.
 subsets=[list(x) for n in range(1,4) for x in itertools.combinations("abc",n)]
 for e in itertools.product(subsets,repeat=3):gyo(dict(edges=list(e)))
 print(f"oracle-only {len(tests)} finite positives + bundle +343 GYO/join-tree cases; native {len(tests)}/{len(list(refusals()))} planned")
 if sys.argv[1:]==["--oracle-only"]:return
 if len(sys.argv)!=2:raise SystemExit("provide exact native binary")
 exe=str(Path(sys.argv[1]).resolve(strict=True))
 def call(*args):return subprocess.run([exe,*map(str,args)],capture_output=True,timeout=60)
 a=call("run-text",P/"formula.loom","--input",P/"input.json");b=call("run",P/"formula.json","--input",P/"input.json")
 assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout;exact(json.loads(a.stdout),out)
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);i=p/"input.json";j=p/"formula.json";l=p/"formula.loom"
  for ix,d,w,bad in [(x,y,z,False) for x,y,z in tests]+[(x,y,None,True) for x,y in refusals()]:
   name,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name="relational124_"+name,inputs=ports,steps=[dict(id="result",use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.result")))))
   l.write_text("loom 1; formula relational124_"+name+"; "+"".join("input "+k+": "+v+"; " for k,v in ports.items())+"let result = "+op+"@1.0.0("+", ".join(k+"=$inputs."+k for k in ports)+"); output result=$steps.result;\n");i.write_text(json.dumps(d))
   a=call("run-text",l,"--input",i);b=call("run",j,"--input",i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print("native dual DSL PASS")
if __name__=="__main__":main()
