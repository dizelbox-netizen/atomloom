"""Independent finite relational query and constraint evidence references."""
import itertools,json,sys,tempfile,subprocess,random
from fractions import Fraction as F
from pathlib import Path
P=Path(__file__).parent
OPS=[
("core","logic.minimum_homomorphic_conjunctive_query_core_int",dict(model="object",query="object"),"q136Core"),
("counter","sql.minimum_bounded_bag_conjunctive_counterexample_int",dict(model="object",left="object",right="object",multiplicity_cap="int64",constraints="records"),"q136Counter"),
("determinacy","sql.finite_view_determinacy_counterexample_int",dict(model="object",views="array",target="object",constraints="records"),"q136Determinacy"),
("repair","records.minimum_cost_fd_inclusion_tuple_repair_int",dict(model="object",present="array",costs="array",constraints="records"),"q136Repair"),
("implication","schema.minimum_finite_dependency_implication_counterexample_int",dict(model="object",premises="records",conclusion="object"),"q136Implication"),
("chase","schema.bounded_restricted_inclusion_fd_chase_int",dict(arities="array",facts="records",constraints="records",max_steps="int64"),"q136Chase"),
("viewupdate","sql.minimum_finite_conjunctive_view_update_int",dict(model="object",present="array",costs="array",query="object",desired="array",constraints="records"),"q136ViewUpdate"),
("responsibility","records.finite_positive_query_tuple_contingency_int",dict(model="object",present="array",query="object",answer="array",target_tuple="int64"),"q136Responsibility"),
("whynot","records.minimal_missing_conjunctive_answer_tuple_supports_int",dict(model="object",present="array",query="object",answer="array"),"q136WhyNot"),
("mutation","design.minimum_finite_conjunctive_mutation_database_suite_int",dict(model="object",reference="object",mutants="array",constraints="records"),"q136Mutation"),
("certain","records.certain_possible_conjunctive_answers_maximal_fd_repairs_int",dict(model="object",present="array",query="object",constraints="records"),"q136Certain")]
def exact(a,b):
 assert type(a) is type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys(),(a,b)
  for k in a:exact(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b),(a,b)
  for x,y in zip(a,b):exact(x,y)
 else:assert a==b,(a,b)
def ids(mask,n):return [i for i in range(n) if mask>>i&1]
def bits(a):return sum(1<<i for i in a)
def facts(m):return [(a["relation"],tuple(a["values"])) for a in m["tuples"]]
def ev(m,q,counts,bag=False):
 f=facts(m);out={}
 for v in itertools.product(range(m["domain"]),repeat=q["variables"]):
  val=lambda x:v[x] if x>=0 else -x-1
  n=1
  for a in q["atoms"]:
   t=(a["relation"],tuple(val(x) for x in a["args"]))
   if t not in f:n=0;break
   n*=counts[f.index(t)]
  if n:
   h=tuple(val(x) for x in q["head"]);out[h]=out.get(h,0)+n if bag else 1
 return out
def rows(a):return [dict(values=list(k),count=v) for k,v in sorted(a.items())]
def csok(m,mask,cs):
 fs=[x for i,x in enumerate(facts(m)) if mask>>i&1]
 for q in cs:
  if q["kind"]=="fd":
   a=[v for r,v in fs if r==q["relation"]]
   groups={}
   for v in a:
    k=tuple(v[i] for i in q["lhs"]);z=tuple(v[i] for i in q["rhs"])
    if k in groups and groups[k]!=z:return False
    groups[k]=z
  else:
   l={tuple(v[i] for i in q["lhs"]) for r,v in fs if r==q["from"]};h={tuple(v[i] for i in q["rhs"]) for r,v in fs if r==q["to"]}
   if not l<=h:return False
 return True
def counts(mask,n):return [int(mask>>i&1) for i in range(n)]
def core(d):
 q=d["query"];a=q["atoms"];n=len(a);fixed={i for i in q["head"] if i>=0};v=q["variables"];opts=[]
 # Exhaustive variable substitutions over terms present in subset; choose witness
 # matching first successful ordered target-atom assignment from all mappings.
 for mask in range(1,1<<n):
  I=ids(mask,n);ts=[a[i] for i in I];terms=sorted({x for t in ts for x in t["args"]})
  for mp in itertools.product(*( [i] if i in fixed else terms for i in range(v))):
   target_indices=[]
   for t in a:
    z=dict(relation=t["relation"],args=[mp[x] if x>=0 else x for x in t["args"]])
    if z not in ts:break
    target_indices.append(ts.index(z))
   else:opts.append((len(I),mask,target_indices,mp))
 k,m,_,mp=min(opts);return dict(retained_atoms=ids(m,n),mapping=list(mp))
def counter(d):
 m=d["model"];n=len(m["tuples"]);opts=[]
 for co in itertools.product(range(d["multiplicity_cap"]+1),repeat=n):
  mask=bits([i for i,x in enumerate(co) if x])
  if not csok(m,mask,d["constraints"]):continue
  a,b=ev(m,d["left"],co,True),ev(m,d["right"],co,True)
  if a!=b:opts.append((sum(co),co,a,b))
 if not opts:return dict(found=False,multiplicities=None,total=None,left=None,right=None)
 n,co,a,b=min(opts,key=lambda x:x[:2]);return dict(found=True,multiplicities=list(co),total=n,left=rows(a),right=rows(b))
def determinacy(d):
 m=d["model"];n=len(m["tuples"]);seen=[]
 for k in range(1<<n):
  if not csok(m,k,d["constraints"]):continue
  v=[ev(m,q,counts(k,n)) for q in d["views"]];t=ev(m,d["target"],counts(k,n))
  for j,w,b in seen:
   if v==w and t!=b:return dict(found=True,left=ids(j,n),right=ids(k,n),views=[rows(x) for x in v],left_target=rows(b),right_target=rows(t))
  seen.append((k,v,t))
 return dict(found=False,left=None,right=None,views=None,left_target=None,right_target=None)
def repair_common(d,query=None):
 m=d["model"];n=len(m["tuples"]);p=bits(d["present"]);opts=[]
 for k in range(1<<n):
  if not csok(m,k,d["constraints"]):continue
  if query is not None and set(ev(m,query,counts(k,n)))!={tuple(x) for x in d["desired"]}:continue
  z=ids(k^p,n);opts.append((sum(d["costs"][i] for i in z),len(z),k))
 if not opts:return dict(found=False,cost=None,selected=None,inserted=None,deleted=None)
 co,_,k=min(opts);return dict(found=True,cost=co,selected=ids(k,n),inserted=ids(k&~p,n),deleted=ids(p&~k,n))
def repair(d):return repair_common(d)
def implication(d):
 m=d["model"];n=len(m["tuples"]);opts=[(len(ids(k,n)),k) for k in range(1<<n) if csok(m,k,d["premises"]) and not csok(m,k,[d["conclusion"]])]
 if not opts:return dict(found=False,tuples=None,count=None)
 s,k=min(opts);return dict(found=True,tuples=ids(k,n),count=s)
def chase(d):
 fs=[(r["relation"],tuple(r["values"])) for r in d["facts"]];fresh=-1;steps=0
 while True:
  action=None
  for k,q in enumerate(d["constraints"]):
   for i,(r,a) in enumerate(fs):
    if q["kind"]=="fd" and r==q["relation"]:
     for j,(s,b) in enumerate(fs):
      if j<=i or s!=r or any(a[t]!=b[t] for t in q["lhs"]):continue
      for t in q["rhs"]:
       if a[t]!=b[t]:action=("merge",k,i,j,t,a[t],b[t]);break
      if action:break
    elif q["kind"]=="ind" and r==q["from"]:
     key=tuple(a[t] for t in q["lhs"])
     if not any(s==q["to"] and tuple(b[t] for t in q["rhs"])==key for s,b in fs):action=("insert",q,key)
    if action:break
   if action:break
  def result(status,conflict=None):return dict(status=status,steps=steps,facts=[dict(relation=r,values=list(v)) for r,v in fs],conflict=conflict)
  if action is None:return result("fixed_point")
  if action[0]=="merge":
   _,k,i,j,t,x,y=action
   if x>=0 and y>=0:return result("constant_conflict",dict(constraint=k,left=i,right=j,field=t,left_value=x,right_value=y))
   if steps==d["max_steps"]:return result("unknown_limit")
   x,y=max(x,y),min(x,y);fs=list(dict.fromkeys((r,tuple(x if z==y else z for z in v)) for r,v in fs))
  else:
   if steps==d["max_steps"] or len(fs)>=128:return result("unknown_limit")
   _,q,key=action;v=dict(zip(q["rhs"],key));a=[]
   for i in range(d["arities"][q["to"]]):
    if i in v:a.append(v[i])
    else:a.append(fresh);fresh-=1
   fs.append((q["to"],tuple(a)))
  steps+=1
def viewupdate(d):return repair_common(d,d["query"])
def responsibility(d):
 m=d["model"];n=len(m["tuples"]);p=bits(d["present"]);bit=1<<d["target_tuple"];q=d["query"];a=tuple(d["answer"]);opts=[]
 for z in range(1<<n):
  if z&~p or z&bit:continue
  v=p&~z
  if a in ev(m,q,counts(v,n)) and a not in ev(m,q,counts(v&~bit,n)):opts.append((len(ids(z,n)),z))
 if not opts:return dict(found=False,contingency=None,responsibility="0")
 k,z=min(opts);return dict(found=True,contingency=ids(z,n),responsibility=str(F(1,k+1)))
def whynot(d):
 m=d["model"];n=len(m["tuples"]);p=bits(d["present"]);q=d["query"];a=tuple(d["answer"]);opts=[]
 for z in range(1<<n):
  if z&p:continue
  if a in ev(m,q,counts(p|z,n)) and not any(t&z==t for t in opts):opts.append(z)
 return dict(minimal_missing_sets=[ids(z,n) for z in opts],answer_present=bool(opts and opts[0]==0))
def mutation(d):
 m=d["model"];n=len(m["tuples"]);tests={};target=0;k=len(d["mutants"])
 for z in range(1<<n):
  if not csok(m,z,d["constraints"]):continue
  co=counts(z,n);q=ev(m,d["reference"],co);cov=bits([i for i,v in enumerate(d["mutants"]) if q!=ev(m,v,co)])
  if cov:tests.setdefault(cov,z);target|=cov
 if not target:return dict(tests=[],distinguishable=[],indistinguishable_in_domain=list(range(k)))
 options=[]
 pairs=sorted((p,c) for c,p in tests.items())
 for size in range(1,k+1):
  for z in itertools.combinations(pairs,size):
   v=0
   for _,c in z:v|=c
   if v==target:options.append(z)
  if options:break
 z=min(options);return dict(tests=[dict(tuples=ids(p,n),kills=ids(c,k)) for p,c in z],distinguishable=ids(target,k),indistinguishable_in_domain=ids(((1<<k)-1)&~target,k))
def certain(d):
 m=d["model"];n=len(m["tuples"]);p=bits(d["present"]);q=d["query"];ok=[z for z in range(1<<n) if z&~p==0 and csok(m,z,d["constraints"])];rs=[z for z in ok if not any(z!=v and z&v==z for v in ok)]
 ans=[set(ev(m,q,counts(z,n))) for z in rs];certain=set.intersection(*ans);possible=set.union(*ans)
 return dict(repairs=[ids(z,n) for z in rs],certain=rows({x:1 for x in certain}),possible=rows({x:1 for x in possible}))
REF=[core,counter,determinacy,repair,implication,chase,viewupdate,responsibility,whynot,mutation,certain]
def model():
 return dict(domain=2,arities=[2,1],tuples=[dict(relation=0,values=list(x)) for x in itertools.product(range(2),repeat=2)]+[dict(relation=1,values=[i]) for i in range(2)])
def atom(r,*x):return dict(relation=r,args=list(x))
def Q(n,a,h):return dict(variables=n,atoms=a,head=h)
def fd(r,l,h):return dict(kind="fd",relation=r,lhs=l,rhs=h)
def ind(f,t,l,h):return {"kind":"ind","from":f,"to":t,"lhs":l,"rhs":h}
def fixture():
 m=model();R=Q(2,[atom(0,0,1)],[0]);U=Q(1,[atom(1,0)],[0]);join=Q(2,[atom(0,0,1),atom(1,1)],[0]);F=fd(0,[0],[1]);I=ind(0,1,[1],[0]);present=[0,1,2,4]
 return [
 dict(model=m,query=Q(3,[atom(0,0,1),atom(0,0,2)],[0])),
 dict(model=m,left=R,right=join,multiplicity_cap=2,constraints=[]),
 dict(model=m,views=[U],target=R,constraints=[]),
 dict(model=m,present=present,costs=[2,1,3,4,1,2],constraints=[F,I]),
 dict(model=m,premises=[F],conclusion=I),
 dict(arities=[2,2],facts=[dict(relation=0,values=[0,1]),dict(relation=1,values=[0,2])],constraints=[ind(0,1,[0,1],[0,1]),fd(1,[0],[1])],max_steps=8),
 dict(model=m,present=[0,4],costs=[1,2,2,2,1,1],query=join,desired=[[1]],constraints=[I]),
 dict(model=m,present=[0,1,4,5],query=join,answer=[0],target_tuple=0),
 dict(model=m,present=[0],query=join,answer=[1]),
 dict(model=m,reference=R,mutants=[join,U,Q(2,[atom(0,0,1),atom(0,0,1)],[0])],constraints=[]),
 dict(model=m,present=present,query=R,constraints=[F])]
def cases():
 for i,d in enumerate(fixture()):yield i,d
 r=random.Random(136)
 for _ in range(9):
  d=fixture()[0];d["query"]["head"]=r.choice([[0],[0,1],[1],[0,2]]);yield 0,d
  d=fixture()[1];d["multiplicity_cap"]=r.randrange(1,3);d["constraints"]=r.choice([[],[ind(0,1,[1],[0])]]);yield 1,d
  d=fixture()[2];d["constraints"]=r.choice([[],[fd(0,[0],[1])]]);yield 2,d
  d=fixture()[3];d["costs"]=[r.randrange(5) for i in range(6)];yield 3,d
  d=fixture()[4];d["conclusion"]=r.choice([fd(0,[0],[1]),ind(0,1,[1],[0]),fd(0,[1],[0])]);yield 4,d
  d=fixture()[5];d["max_steps"]=r.randrange(4);yield 5,d
  d=fixture()[6];d["desired"]=r.choice([[],[[0]],[[1]],[[0],[1]]]);yield 6,d
  d=fixture()[7];d["target_tuple"]=r.choice(d["present"]);yield 7,d
  d=fixture()[8];d["present"]=[i for i in range(6) if r.randrange(2)];yield 8,d
  d=fixture()[9];d["constraints"]=r.choice([[],[ind(0,1,[1],[0])]]);yield 9,d
  d=fixture()[10];d["present"]=[i for i in range(6) if r.randrange(2)];yield 10,d
 yield 5,dict(arities=[1,2],facts=[dict(relation=0,values=[0])],constraints=[ind(0,1,[0],[0])],max_steps=1)
 yield 5,dict(arities=[2],facts=[dict(relation=0,values=[0,1])],constraints=[ind(0,0,[1],[0])],max_steps=2)
 d=fixture()[1];d["right"]=d["left"];yield 1,d
 d=fixture()[8];d["present"]=[2,4];yield 8,d
def refusals():
 for i,d in enumerate(fixture()):d[next(iter(d))]=False;yield i,d
 d=fixture()[0];d["query"]["variables"]=4;yield 0,d
 d=fixture()[3];d["present"]=[0,0];yield 3,d
 d=fixture()[5];d["facts"][0]["values"]=[0,-1];yield 5,d
 d=fixture()[6];d["desired"]=[[1],[1]];yield 6,d
 d=fixture()[7];d["target_tuple"]=3;yield 7,d
 d=fixture()[10];d["constraints"]=[ind(0,1,[1],[0])];yield 10,d
 d=fixture()[1];d["multiplicity_cap"]=3;yield 1,d
 d=fixture()[5];d["max_steps"]=129;yield 5,d
def examples():
 inputs={};ports={};steps=[];out={};source="loom 1;\nformula relationaltesting_wave136;\n"
 for (name,op,ps,_),d,f in zip(OPS,fixture(),REF):
  for k,t in ps.items():key=name+"_"+k;inputs[key]=d[k];ports[key]=t;source+=f"input {key}: {t};\n"
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+name+"_"+k) for k in ps}}));out[name]=f(d)
 for name,op,ps,_ in OPS:source+=f"let {name} = {op}@1.0.0("+", ".join(k+"=$inputs."+name+"_"+k for k in ps)+");\n"
 for name,*_ in OPS:source+=f"output {name} = $steps.{name};\n"
 return inputs,dict(schema=1,name="relationaltesting_wave136",inputs=ports,steps=steps,outputs={name:dict(ref="steps."+name) for name,*_ in OPS}),source,out
def main():
 inputs,formula,source,out=examples()
 if sys.argv[1:]==["--write-fixtures"]:
  for k,v in (("input.json",inputs),("formula.json",formula),("expected.json",out)):(P/k).write_text(json.dumps(v,indent=2)+"\n")
  (P/"formula.loom").write_text(source);return
 exact(inputs,json.loads((P/"input.json").read_text()));exact(formula,json.loads((P/"formula.json").read_text()));exact(out,json.loads((P/"expected.json").read_text()));assert source==(P/"formula.loom").read_text()
 tests=[(i,d,REF[i](d)) for i,d in cases()];assert len(tests)==114
 # Exhaustive present-subset consistency and repair witnesses for the six-fact universe.
 for mask in range(64):
  d=fixture()[3];d["present"]=ids(mask,6);w=repair(d);assert w["found"] and csok(d["model"],bits(w["selected"]),d["constraints"])
  d=fixture()[10];d["present"]=ids(mask,6);w=certain(d);assert w["repairs"] and set(tuple(x["values"]) for x in w["certain"])<=set(tuple(x["values"]) for x in w["possible"])
  for z in w["repairs"]:assert csok(d["model"],bits(z),d["constraints"]) and set(z)<=set(d["present"])
 print(f"oracle-only {len(tests)} finite positives + full fixture +64 exhaustive present-subset repair/certain cases; native {len(tests)}/{len(list(refusals()))} planned")
 if sys.argv[1:]==["--oracle-only"]:return
 if len(sys.argv)!=2:raise SystemExit("provide exact native binary")
 exe=str(Path(sys.argv[1]).resolve(strict=True))
 def call(*args):return subprocess.run([exe,*map(str,args)],capture_output=True,timeout=60)
 a=call("run-text",P/"formula.loom","--input",P/"input.json");b=call("run",P/"formula.json","--input",P/"input.json")
 assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout;exact(json.loads(a.stdout),out)
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);i=p/"input.json";j=p/"formula.json";l=p/"formula.loom"
  for ix,d,w,bad in [(x,y,z,False) for x,y,z in tests]+[(x,y,None,True) for x,y in refusals()]:
   name,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name="relationaltesting136_"+name,inputs=ports,steps=[dict(id="result",use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.result")))))
   l.write_text("loom 1; formula relationaltesting136_"+name+"; "+"".join("input "+k+": "+v+"; " for k,v in ports.items())+"let result = "+op+"@1.0.0("+", ".join(k+"=$inputs."+k for k in ports)+"); output result=$steps.result;\n");i.write_text(json.dumps(d))
   a=call("run-text",l,"--input",i);b=call("run",j,"--input",i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print("native dual DSL PASS")
if __name__=="__main__":main()
