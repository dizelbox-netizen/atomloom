"""Independent small ideal circuit matrices and finite Pauli enumerations."""
import argparse,json,random,subprocess,tempfile
from itertools import product,combinations
from fractions import Fraction as F
from pathlib import Path
HERE=Path(__file__).resolve().parent
OPS=[
("circuit","quantum.clifford_basis_statevector_int",dict(qubits="int64",basis="int64",gates="records")),
("marginal","quantum.basis_subset_marginals_int",dict(state="object",subset="array")),
("expectation","quantum.pauli_expectation_int",dict(state="object",pauli="string")),
("density","quantum.reduced_density_matrix_int",dict(state="object",subset="array")),
("schmidt","quantum.pure_bipartition_schmidt_rank_int",dict(state="object",subset="array")),
("stabilizer","quantum.stabilizer_commutation_rank_int",dict(qubits="int64",generators="records")),
("syndrome","quantum.pauli_error_syndrome_int",dict(qubits="int64",generators="records",error="string")),
("decode","quantum.minimum_weight_pauli_syndrome_int",dict(qubits="int64",generators="records",syndrome="array")),
("css","quantum.css_logical_distances_int",dict(qubits="int64",x_checks="array",z_checks="array")),
("conjugate","quantum.clifford_conjugate_pauli_int",dict(pauli="string",sign="int64",gates="records")),
("fidelity","quantum.pure_state_fidelity_int",dict(left="object",right="object"))]
def basis(n,i):return [complex(j==i) for j in range(2**n)]
LOCAL={"H":[[1,1],[1,-1]],"X":[[0,1],[1,0]],"Y":[[0,-1j],[1j,0]],"Z":[[1,0],[0,-1]],"S":[[1,0],[0,1j]]}
def proj(i,s):return sum(((i>>q)&1)<<j for j,q in enumerate(s))
def dense_gate(n,g):
 op=g["op"];s=g["targets"];rest=[q for q in range(n) if q not in s]
 if len(s)==1:M=LOCAL[op]
 elif op=="CNOT":M=[[int(j==(i^(2 if i&1 else 0))) for i in range(4)] for j in range(4)]
 elif op=="CZ":M=[[(-1 if j==3 else 1) if i==j else 0 for i in range(4)] for j in range(4)]
 else:M=[[int(j==((i&1)*2+(i>>1))) for i in range(4)] for j in range(4)]
 return [[M[proj(j,s)][proj(i,s)] if proj(i,rest)==proj(j,rest) else 0 for i in range(2**n)] for j in range(2**n)]
def apply(M,a):return [sum(x*y for x,y in zip(row,a)) for row in M]
def circuit(n,gates,a):
 for g in gates:a=apply(dense_gate(n,g),a)
 return a
def pauli(s,a):return circuit(len(s),[dict(op=v,targets=[i]) for i,v in enumerate(s) if v!="I"],a)
def unpack(s):return [complex(v["real"],v["imag"]) for v in s["amplitudes"]]
def pack(n,a):
 a=[dict(real=int(v.real),imag=int(v.imag)) for v in a];return dict(qubits=n,amplitudes=a,norm_squared=str(sum(v["real"]**2+v["imag"]**2 for v in a)))
def state(n,gates,at=0):return pack(n,circuit(n,gates,basis(n,at)))
def ns(v):return int(v["norm_squared"])
def anti(a,b):
 n=len(a);v=basis(n,0)
 return pauli(a,pauli(b,v))!=pauli(b,pauli(a,v))
def syndrome(g,p):return [int(anti(r["pauli"],p)) for r in g]
def dot(a,b):return sum(x.conjugate()*y for x,y in zip(a,b))
def exact_rank(A):
 # Independent rank on real embedding, two real dimensions per complex dimension.
 m=[list(map(F,[z.real for z in r]+[-z.imag for z in r])) for r in A]+[list(map(F,[z.imag for z in r]+[z.real for z in r])) for r in A]
 rank=0
 for j in range(len(m[0])):
  i=next((i for i in range(rank,len(m)) if m[i][j]),None)
  if i is None:continue
  m[rank],m[i]=m[i],m[rank];p=m[rank][j]
  for i in range(rank+1,len(m)):
   q=m[i][j]/p;m[i]=[x-q*y for x,y in zip(m[i],m[rank])]
  rank+=1
 return rank//2
def reference(k,x):
 if k=="circuit":return state(x["qubits"],x["gates"],x["basis"])
 if k in ("marginal","density","schmidt"):
  s=x["state"];n=s["qubits"];a=unpack(s);sub=x["subset"];rest=[q for q in range(n) if q not in sub];M=[[0j]*2**len(rest) for _ in range(2**len(sub))]
  for i,v in enumerate(a):M[proj(i,sub)][proj(i,rest)]=v
  if k=="marginal":return dict(distribution=[dict(basis=i,probability=str(F(int(dot(r,r).real),ns(s)))) for i,r in enumerate(M)])
  if k=="density":
   def rho(a,b):
    z=dot(b,a);return dict(real=str(F(int(z.real),ns(s))),imag=str(F(int(z.imag),ns(s))))
   return dict(matrix=[[rho(a,b) for b in M] for a in M],dimension=len(M))
  r=exact_rank(M);return dict(rank=r,product_state=r==1)
 if k=="expectation":
  s=x["state"];a=unpack(s);z=dot(a,pauli(x["pauli"],a));assert z.imag==0;return dict(expectation=str(F(int(z.real),ns(s))))
 if k=="stabilizer":
  n=x["qubits"];g=x["generators"];conflicts=[dict(left=i,right=j) for i,j in combinations(range(len(g)),2) if anti(g[i]["pauli"],g[j]["pauli"])]
  if conflicts:return dict(commutation_conflicts=conflicts,consistent=False,rank=None,logical_qubits=None)
  distinct=set();bad=False
  for mask in product((0,1),repeat=len(g)):
   # Track signed action on every computational basis vector.
   cols=[]
   for j in range(2**n):
    a=basis(n,j)
    for r,include in zip(g,mask):
     if include:a=[r["sign"]*v for v in pauli(r["pauli"],a)]
    cols.append(tuple(a))
   col0=next(v for v in cols[0] if v);norm=tuple(tuple(v/col0 for v in c) for c in cols);distinct.add(norm)
   if all(c==tuple(-v for v in basis(n,j)) for j,c in enumerate(cols)):bad=True
  rank=len(distinct).bit_length()-1;assert len(distinct)==2**rank
  return dict(commutation_conflicts=[],consistent=not bad,rank=rank,logical_qubits=None if bad else n-rank)
 if k=="syndrome":return dict(syndrome=syndrome(x["generators"],x["error"]))
 if k=="decode":
  a=["".join(p) for p in product("IXYZ",repeat=x["qubits"]) if syndrome(x["generators"],"".join(p))==x["syndrome"]]
  if not a:return dict(feasible=False,weight=None,pauli=None,minimum_weight_count=0)
  w=min(sum(c!="I" for c in s) for s in a);a=[s for s in a if sum(c!="I" for c in s)==w]
  return dict(feasible=True,weight=w,pauli=a[0],minimum_weight_count=len(a))
 if k=="css":
  def span(a):
   out={0}
   for v in a:out|={v^s for s in out}
   return out
  sx,sz=span(x["x_checks"]),span(x["z_checks"]);rx,rz=len(sx).bit_length()-1,len(sz).bit_length()-1
  def dist(s,t):
   a=[v for v in range(1,2**x["qubits"]) if v not in s and all((v&z).bit_count()%2==0 for z in t)]
   if not a:return None
   v=min(a,key=lambda q:(q.bit_count(),q));return dict(weight=v.bit_count(),mask=v)
  return dict(x_rank=rx,z_rank=rz,logical_qubits=x["qubits"]-rx-rz,x_distance=dist(sx,sz),z_distance=dist(sz,sx))
 if k=="conjugate":
  n=len(x["pauli"]);g=x["gates"];cols=[circuit(n,g,[x["sign"]*z for z in pauli(x["pauli"],basis(n,j))]) for j in range(2**n)];u=[circuit(n,g,basis(n,j)) for j in range(2**n)]
  for p in product("IXYZ",repeat=n):
   s="".join(p);v=[pauli(s,a) for a in u]
   for sign in (1,-1):
    if [[sign*z for z in a] for a in v]==cols:return dict(pauli=s,sign=sign)
  raise AssertionError("no Pauli image")
 if k=="fidelity":
  a,b=x["left"],x["right"];v=dot(unpack(a),unpack(b));return dict(fidelity=str(F(int(v.real)**2+int(v.imag)**2,ns(a)*ns(b))))
 raise ValueError(k)
G=lambda op,*q:dict(op=op,targets=list(q))
S=lambda p,sign=1:dict(pauli=p,sign=sign)
GATES=[G("H",0),G("CNOT",0,1)]
BELL=state(2,GATES)
STABS=[S("XX"),S("ZZ")]
FIX={
"circuit":dict(qubits=2,basis=0,gates=GATES),
"marginal":dict(state=BELL,subset=[1]),
"expectation":dict(state=BELL,pauli="YY"),
"density":dict(state=BELL,subset=[0]),
"schmidt":dict(state=BELL,subset=[0]),
"stabilizer":dict(qubits=2,generators=STABS),
"syndrome":dict(qubits=2,generators=STABS,error="XI"),
"decode":dict(qubits=2,generators=STABS,syndrome=[0,1]),
"css":dict(qubits=3,x_checks=[],z_checks=[3,6]),
"conjugate":dict(pauli="XI",sign=1,gates=GATES),
"fidelity":dict(left=BELL,right=state(2,[G("H",0),G("CNOT",0,1),G("Z",0)]))}
def bundle():
 ins={};data={};steps=[];outs={};want={}
 for k,op,ports in OPS:
  args={}
  if k=="decode":steps.append(dict(id="observed_syndrome",use="object.get_array@1.0.0",**{"with":dict(object=dict(ref="steps.syndrome"),field=dict(value="syndrome"))}))
  for p,t in ports.items():
   if p=="state" or k=="fidelity" and p=="left":args[p]=dict(ref="steps.circuit")
   elif k=="decode" and p=="syndrome":args[p]=dict(ref="steps.observed_syndrome")
   elif k=="conjugate" and p=="gates":args[p]=dict(ref="inputs.circuit_gates")
   else:key=k+"_"+p;ins[key]=t;data[key]=FIX[k][p];args[p]=dict(ref="inputs."+key)
  steps.append(dict(id=k,use=op+"@1.0.0",**{"with":args}));outs[k]=dict(ref="steps."+k);want[k]=reference(k,FIX[k])
 return dict(schema=1,name="quantum_lab",inputs=ins,steps=steps,outputs=outs),data,want
def loom(d):
 s="loom 1;\nformula "+d["name"]+";\n"
 for p,t in d["inputs"].items():s+=f"input {p}: {t};\n"
 for st in d["steps"]:
  a=", ".join(p+" = "+("$"+v["ref"] if "ref" in v else json.dumps(v["value"])) for p,v in st["with"].items());s+=f"let {st['id']} = {st['use']}({a});\n"
 return s+"".join(f"output {k} = ${v['ref']};\n" for k,v in d["outputs"].items())
def cases():
 yield from FIX.items();rng=random.Random(95)
 for _ in range(8):
  g=[G(rng.choice("HXYZS"),rng.randrange(2)),G(rng.choice(["CNOT","CZ","SWAP"]),0,1),G(rng.choice("HXYZS"),rng.randrange(2))]
  basis_=rng.randrange(4);s=state(2,g,basis_);yield "circuit",dict(qubits=2,basis=basis_,gates=g)
  sub=rng.choice([[],[0],[1],[1,0]])
  for k in ("marginal","density","schmidt"):yield k,dict(state=s,subset=sub)
  p="".join(rng.choices("IXYZ",k=2));yield "expectation",dict(state=s,pauli=p);yield "conjugate",dict(pauli=p,sign=rng.choice([-1,1]),gates=g)
  yield "fidelity",dict(left=s,right=state(2,g,rng.randrange(4)))
  g2=rng.choice([[],[S("XX")],[S("XX"),S("ZZ")],[S("ZZ"),S("ZZ")]])
  err="".join(rng.choices("IXYZ",k=2));syn=syndrome(g2,err)
  yield "stabilizer",dict(qubits=2,generators=g2);yield "syndrome",dict(qubits=2,generators=g2,error=err);yield "decode",dict(qubits=2,generators=g2,syndrome=syn)
  yield "css",dict(qubits=3,x_checks=rng.choice([[],[3],[7]]),z_checks=[])
 yield "stabilizer",dict(qubits=2,generators=[S("XX"),S("ZZ"),S("YY")])
 yield "stabilizer",dict(qubits=1,generators=[S("X"),S("Z")])
 yield "decode",dict(qubits=1,generators=[S("Z"),S("Z")],syndrome=[0,1])
 for n in (1,2):
  for p in product("IXYZ",repeat=n):
   for g in ([G("H",0)],[G("S",0)],[G("Y",0)]):yield "conjugate",dict(pauli="".join(p),sign=1,gates=g)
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
  if k=="marginal":assert sum(F(r["probability"]) for r in y["distribution"])==1
  if k=="density":assert sum(F(r[i]["real"]) for i,r in enumerate(y["matrix"]))==1
  if k=="fidelity":assert 0<=F(y["fidelity"])<=1
 if a.oracle_only:print("PASS independent fixture and",len(checks),"positive references; native not run");return
 ops={k:(op,p) for k,op,p in OPS};binary=str(a.binary.resolve(strict=True))
 bad=[("circuit","gates",[G("CNOT",0,0)]),("marginal","state",dict(BELL,norm_squared="3")),("expectation","pauli","Z"),("density","subset",[0,0]),("schmidt","subset",[2]),("stabilizer","generators",[S("ZZ",0)]),("syndrome","generators",[S("XX"),S("XX",-1)]),("decode","syndrome",[1,2]),("css","x_checks",[1]),("conjugate","sign",0),("fidelity","right",state(1,[]))]
 with tempfile.TemporaryDirectory() as td:
  root=Path(td)
  def one(k):
   op,p=ops[k];return dict(schema=1,name="quantum_case",inputs=p,steps=[dict(id="r",use=op+"@1.0.0",**{"with":{f:dict(ref="inputs."+f) for f in p}})],outputs=dict(result=dict(ref="steps.r")))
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
