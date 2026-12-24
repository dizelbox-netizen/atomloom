"""Independent exhaustive finite constraint references; dual-DSL native gate."""
import itertools as it,json,random,subprocess,sys,tempfile
from pathlib import Path
OPS=["logic.solve_two_sat","logic.infer_horn_least_model","logic.solve_boolean_xor_affine","optimization.maximum_weight_cnf_satisfaction_int","logic.audit_cnf_backbone","logic.find_deletion_minimal_cnf_unsat_core","logic.compile_ordered_reduced_cnf_decision_diagram","optimization.propagate_binary_arc_consistency_int","optimization.filter_all_different_support_int","optimization.filter_extensional_table_support_int"]
PORTS=[dict(variable_count="int64",clauses="array") for _ in range(10)]
PORTS[2]=dict(variable_count="int64",equations="records");PORTS[3]=dict(variable_count="int64",clauses="records");PORTS[7]=dict(domains="array",constraints="records");PORTS[8]=dict(domains="array");PORTS[9]=dict(domains="array",tuples="array")
def models(n):return list(it.product((False,True),repeat=n))
def clause(c,x):return any(x[abs(v)-1]==(v>0) for v in c)
def satisfying(n,cs):return [x for x in models(n) if all(clause(c,x) for c in cs)]
def twosat(variable_count,clauses):
 a=satisfying(variable_count,clauses);return dict(satisfiable=bool(a),assignment=list(a[0]) if a else [])
def horn(variable_count,clauses):
 a=satisfying(variable_count,clauses);return dict(satisfiable=bool(a),least_model=[all(x[i] for x in a) for i in range(variable_count)] if a else [])
def xor(variable_count,equations):
 # column independence by explicit span of vectors across equations, no row elimination.
 n=variable_count;cols=[tuple(i+1 in r["variables"] for r in equations) for i in range(n)]
 def add(a,b):return tuple(x!=y for x,y in zip(a,b))
 zero=(False,)*len(equations);span={zero:(False,)*n};free=[]
 for j,c in enumerate(cols):
  if c in span:free.append(j);continue
  for v,x in list(span.items()):
   x=list(x);x[j]=True;span[add(v,c)]=tuple(x)
 rhs=tuple(r["rhs"] for r in equations);rank=n-len(free)
 if rhs not in span:return dict(consistent=False,rank=rank,particular=[],free_variables=[],basis=[])
 base=[]
 for j in free:
  v=list(span[cols[j]]);v[j]=True;base.append(v)
 return dict(consistent=True,rank=rank,particular=list(span[rhs]),free_variables=[j+1 for j in free],basis=base)
def maxsat(variable_count,clauses):
 def score(x):return sum(c["weight"] for c in clauses if clause(c["literals"],x))
 a=max(models(variable_count),key=score);s=score(a)
 return dict(assignment=list(a),satisfied_clause_indices=[j for j,c in enumerate(clauses) if clause(c["literals"],a)],satisfied_weight=str(s),unsatisfied_weight=str(sum(c["weight"] for c in clauses)-s))
def backbone(variable_count,clauses):
 a=satisfying(variable_count,clauses)
 return dict(satisfiable=bool(a),forced=[dict(variable=i+1,value=a[0][i]) for i in range(variable_count) if a and len({x[i] for x in a})==1])
def core(variable_count,clauses):
 a=satisfying(variable_count,clauses)
 if a:return dict(unsatisfiable=False,clause_indices=[])
 ids=list(range(len(clauses)))
 for i in list(ids):
  trial=[j for j in ids if j!=i]
  if not satisfying(variable_count,[clauses[j] for j in trial]):ids=trial
 assert all(satisfying(variable_count,[clauses[j] for j in ids if j!=i]) for i in ids)
 return dict(unsatisfiable=True,clause_indices=ids)
def bdd(variable_count,clauses):
 # truth-table slices, structurally unique IDs in low-first postorder.
 truth=[int(all(clause(c,x) for c in clauses)) for x in models(variable_count)]
 nodes=[];keys={}
 def cut(seq,v):
  if len(set(seq))==1:return seq[0]
  mid=len(seq)//2;lo=cut(seq[:mid],v+1);hi=cut(seq[mid:],v+1)
  if lo==hi:return lo
  k=(v,lo,hi)
  if k not in keys:
   keys[k]=len(nodes)+2;nodes.append(dict(id=keys[k],variable=v,low=lo,high=hi))
  return keys[k]
 root=cut(truth,1)
 for x,t in zip(models(variable_count),truth):
  j=root
  while j>1:
   z=nodes[j-2];j=z["high" if x[z["variable"]-1] else "low"]
  assert j==t
 return dict(root=root,nodes=nodes)
def ac(domains,constraints):
 # Simultaneous elimination, independent of production sequential edge order.
 d=[set(v) for v in domains]
 while True:
  new=[set(v) for v in d]
  for c in constraints:
   i,j=c["left"],c["right"];p=[(a,b) for a,b in c["pairs"] if a in d[i] and b in d[j]]
   new[i]&={a for a,b in p};new[j]&={b for a,b in p}
  if new==d:break
  d=new
 return dict(domains=[sorted(x) for x in d],empty_domain=any(not x for x in d))
def supports(domains,a):return [sorted({x[i] for x in a}) for i in range(len(domains))]
def alldiff(domains):
 a=[x for x in it.product(*domains) if len(set(x))==len(x)]
 return dict(feasible=bool(a),domains=supports(domains,a))
def table(domains,tuples):
 a=[x for x in tuples if all(v in d for v,d in zip(x,domains))]
 return dict(feasible=bool(a),domains=supports(domains,a),compatible_tuple_count=len(a))
REF=[twosat,horn,xor,maxsat,backbone,core,bdd,ac,alldiff,table]
D=[[1,2],[1,2],[1,2,3]]
C=[[1,2],[-1,2],[1,-2]]
S=[dict(variable_count=2,clauses=C),dict(variable_count=3,clauses=[[1],[-1,2]]),dict(variable_count=3,equations=[dict(variables=[1,2],rhs=True),dict(variables=[2,3],rhs=False)]),dict(variable_count=2,clauses=[dict(literals=[1],weight=5),dict(literals=[-1,2],weight=2)]),dict(variable_count=2,clauses=C),dict(variable_count=2,clauses=[[1],[-1],[2]]),dict(variable_count=2,clauses=C),dict(domains=D,constraints=[dict(left=0,right=2,pairs=[[1,1],[2,2],[1,3]])]),dict(domains=D),dict(domains=D,tuples=[[1,2,3],[2,1,3],[2,2,4]])]
def strict(a,b):
 assert type(a)==type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys(),(a,b)
  for k in a:strict(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b),(a,b)
  for x,y in zip(a,b):strict(x,y)
 else:assert a==b,(a,b)
def bundle():
 ports={};data={};steps=[];lines=[];out={};want={}
 for i,(op,p,d) in enumerate(zip(OPS,PORTS,S)):
  name="r"+str(i);args={}
  for k,kind in p.items():
   if i==8 and k=="domains":continue
   key=f"i{i}_{k}";ports[key]=kind;data[key]=d[k];args[k]=dict(ref="inputs."+key)
  if i==8:args["domains"]=dict(ref="steps.filtered")
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":args}));lines.append("let "+name+"="+op+"@1.0.0("+",".join(k+"=$"+v["ref"] for k,v in args.items())+");")
  out[name]=dict(ref="steps."+name)
  if i==7:
   steps.append(dict(id="filtered",use="object.get_array@1.0.0",**{"with":dict(object=dict(ref="steps.r7"),field=dict(value="domains"))}))
   lines.append('let filtered=object.get_array@1.0.0(object=$steps.r7,field="domains");')
  dd=dict(d)
  if i==8:dd["domains"]=want["r7"]["domains"]
  want[name]=REF[i](**dd)
 return dict(schema=1,name="constraint67",inputs=ports,steps=steps,outputs=out),"loom 1;\nformula constraint67;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+"\n".join(lines)+"\n"+"".join(f"output {k}=$steps.{k};\n" for k in out),data,want
def main():
 only=sys.argv[1]=="--oracle-only";cli=sys.argv[1];rng=random.Random(67);good=bad=0
 with tempfile.TemporaryDirectory() as tmp:
  p=Path(tmp);fj=p/"probe.json";ft=p/"probe.loom";fi=p/"input.json"
  def run(i,d,reject=False):
   nonlocal good,bad
   if only:
    if reject:return
    good+=1;return REF[i](**d)
   op=OPS[i]+"@1.0.0";ports=PORTS[i]
   fj.write_text(json.dumps(dict(schema=1,name="probe",inputs=ports,steps=[dict(id="r",use=op,**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.r")))))
   ft.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+"let r="+op+"("+",".join(k+"=$inputs."+k for k in ports)+");\noutput result=$steps.r;\n")
   fi.write_text(json.dumps(d));rs=[subprocess.run([cli,cmd,fp,"--input",fi],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,fp in [("run",fj),("run-text",ft)]]
   if reject:
    assert all(x.returncode==1 and not x.stdout.strip() for x in rs),(i,[(x.returncode,x.stderr) for x in rs]);bad+=1;return
   assert all(x.returncode==0 and not x.stderr for x in rs),(i,[(x.returncode,x.stderr) for x in rs]);assert rs[0].stdout==rs[1].stdout
   strict(json.loads(rs[0].stdout)["result"],REF[i](**d));good+=1
  for i,s in enumerate(S):run(i,s)
  literals=[[1],[-1],[2],[-2],[1,2],[1,-2],[-1,2],[-1,-2]]
  for m in range(256):
   cs=[c for j,c in enumerate(literals) if m>>j&1];w=twosat(2,cs);assert w["satisfiable"]==bool(satisfying(2,cs))
   if m%8==0:
    for i in [0,4,5,6]:run(i,dict(variable_count=2,clauses=cs))
  for m in range(512):
   ds=[[v for v in range(3) if m>>(3*j+v)&1] for j in range(3)];a=alldiff(ds)
   if a["feasible"]:assert all(a["domains"])
   if m%16==0:run(8,dict(domains=ds))
  for _ in range(20):
   n=rng.randint(1,5);cs=[[rng.choice([-1,1])*rng.randint(1,n) for _ in range(rng.randrange(4))] for _ in range(rng.randrange(6))]
   for i in [4,5,6]:run(i,dict(variable_count=n,clauses=cs))
   hc=[[-j for j in rng.sample(range(1,n+1),rng.randrange(n+1))]+([rng.randint(1,n)] if rng.randrange(2) else []) for _ in range(5)]
   run(1,dict(variable_count=n,clauses=hc))
   eq=[dict(variables=sorted(rng.sample(range(1,n+1),rng.randrange(n+1))),rhs=rng.choice([False,True])) for _ in range(5)]
   x=xor(n,eq);sol=[v for v in models(n) if all((sum(v[i-1] for i in r["variables"])%2==1)==r["rhs"] for r in eq)]
   generated=set()
   if x["consistent"]:
    for bits_ in it.product([False,True],repeat=len(x["basis"])):
     generated.add(tuple((a+sum(b[j] for b,k in zip(x["basis"],bits_) if k))%2==1 for j,a in enumerate(x["particular"])))
   assert generated==set(sol)
   run(2,dict(variable_count=n,equations=eq));run(3,dict(variable_count=n,clauses=[dict(literals=c,weight=rng.randrange(7)) for c in cs]))
   ds=[sorted(rng.sample([-2,0,3],rng.randrange(4))) for _ in range(3)];pairs=list(it.product([-2,0,3],repeat=2));arcs=[dict(left=i,right=j,pairs=[list(p) for p in pairs if rng.randrange(2)]) for i,j in [(0,1),(1,2),(0,2)]]
   run(7,dict(domains=ds,constraints=arcs));run(8,dict(domains=ds));run(9,dict(domains=ds,tuples=[list(x) for x in it.product([-2,0,3],repeat=3) if rng.randrange(2)]))
  run(3,dict(variable_count=1,clauses=[dict(literals=[1],weight=2**63-1)]*2))
  run(8,dict(domains=[[-2**63,2**63-1],[-2**63]]));run(9,dict(domains=[[-2**63,2**63-1]],tuples=[[2**63-1]]))
  for i,d in [(0,dict(variable_count=2,clauses=[[1,2,-1]])),(1,dict(variable_count=2,clauses=[[1,2]])),(2,dict(variable_count=2,equations=[dict(variables=[1,1],rhs=True)])),(3,dict(variable_count=2,clauses=[dict(literals=[1],weight=-1)])),(4,dict(variable_count=2,clauses=[[0]])),(5,dict(variable_count=15,clauses=[])),(6,dict(variable_count=15,clauses=[])),(7,dict(domains=[[1],[2]],constraints=[dict(left=1,right=0,pairs=[])])),(8,dict(domains=[[1,1]])),(9,dict(domains=[[1]],tuples=[[1],[1]]))]:run(i,d,True)
  here=Path(__file__).parent;j,t,d,e=bundle();strict(json.loads((here/"formula.json").read_text()),j);assert (here/"formula.loom").read_text()==t;strict(json.loads((here/"input.json").read_text()),d);strict(json.loads((here/"expected.json").read_text()),e)
  if only:print(f"{good} planned positive references; 256 Boolean and 512 Hall support checks; 20 XOR span checks; fixture exact; no native");return
  rs=[subprocess.run([cli,cmd,here/f,"--input",here/"input.json"],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,f in [("run","formula.json"),("run-text","formula.loom")]]
  assert all(x.returncode==0 and not x.stderr for x in rs) and rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout),e)
 print(f"{good} positive, {bad} refusals both DSL; 11-step constraint lab")
if __name__=="__main__":main()
