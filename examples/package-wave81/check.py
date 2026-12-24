"""Independent finite package/version and build planning references."""
import hashlib,itertools as it,json,random,re,struct,subprocess,sys,tempfile
from functools import cmp_to_key
from pathlib import Path
OPS=["version.filter_saved_semver_constraints","package.resolve_saved_single_version_dependencies","package.audit_saved_dependency_lock","package.minimum_churn_saved_dependency_resolution","package.find_deletion_minimal_root_conflict","package.explain_locked_dependency_path","package.plan_prune_unreachable_locked_packages","package.compare_saved_dependency_locks","build.plan_saved_content_addressed_rebuild","package.audit_saved_file_ownership_conflicts","package.select_saved_platform_artifact_variant"]
PORTS=[dict(versions="array",constraint="object"),dict(repository="records",roots="records"),dict(repository="records",roots="records",lock="records"),dict(repository="records",roots="records",prior="records"),dict(repository="records",roots="records"),dict(repository="records",roots="records",lock="records",target="string"),dict(repository="records",roots="records",lock="records"),dict(before="records",after="records"),dict(tasks="records"),dict(entries="records"),dict(os="string",arch="string",features="array",variants="records")]
def D(c):return c*64
def C(*cs,pre=False):return dict(allow_prerelease=pre,any=[list(cs)])
def CMP(op,v):return dict(op=op,version=v)
def R(n,c):return dict(name=n,constraint=c)
def P(n,v,d,*req):return dict(name=n,version=v,digest=D(d),requires=list(req))
def L(n,v,d):return dict(name=n,version=v,digest=D(d))
def sem(v):
 s=v.split("+",1)[0];core,sep,pre=s.partition("-");return tuple(map(int,core.split("."))), None if not sep else tuple((0,int(x)) if x.isdigit() else (1,x) for x in pre.split("."))
def cmp(a,b):
 x,y=sem(a),sem(b)
 if x[0]!=y[0]:return (x[0]>y[0])-(x[0]<y[0])
 if x[1] is None:return int(y[1] is not None)
 if y[1] is None:return -1
 return (x[1]>y[1])-(x[1]<y[1])
def match(v,c):
 if not c["allow_prerelease"] and sem(v)[1] is not None:return False
 return any(all({"=":z==0,"!=":z!=0,"<":z<0,"<=":z<=0,">":z>0,">=":z>=0}[q["op"]] for q in group for z in [cmp(v,q["version"])]) for group in c["any"])
def vc(a,b):return -cmp(a,b) or (a>b)-(a<b)
def filter_(versions,constraint):
 ids=sorted([i for i,v in enumerate(versions) if match(v,constraint)],key=cmp_to_key(lambda i,j:vc(versions[i],versions[j]) or (i>j)-(i<j)))
 return dict(matches=[dict(ordinal=i,version=versions[i]) for i in ids])
def pin(p):return {k:p[k] for k in ("name","version","digest")}
def repo_map(repo):
 m={}
 for p in repo:m.setdefault(p["name"],[]).append(p)
 for a in m.values():a.sort(key=cmp_to_key(lambda a,b:vc(a["version"],b["version"])))
 return m
def feasible(repository,roots):
 # Independent full Cartesian choices incl omission; require exact reachable closure.
 m=repo_map(repository);names=sorted(m);out=[]
 for candidates in it.product(*[[None]+m[k] for k in names]):
  sel={k:p for k,p in zip(names,candidates) if p is not None};reached=set();todo=list(roots);ok=True
  for req in todo:
   k=req["name"];p=sel.get(k)
   if p is None or not match(p["version"],req["constraint"]):ok=False;break
   if k not in reached:reached.add(k);todo.extend(p["requires"])
  if ok and reached==set(sel):out.append(sel)
 return m,out
def lock(sel):return [pin(sel[k]) for k in sorted(sel)]
def resolve(repository,roots):
 m,sol=feasible(repository,roots)
 def traversal(s):
  need={r["name"] for r in roots};done=set();rank=[]
  while need-done:
   k=min(need-done);p=s[k];rank.append(m[k].index(p));done.add(k);need.update(r["name"] for r in p["requires"])
  return tuple(rank)
 if not sol:return dict(satisfiable=False,lock=[])
 s=min(sol,key=traversal);return dict(satisfiable=True,lock=lock(s))
def check(repository,roots,lock_):
 m={p["name"]:p for p in lock_};pkgs={};pins=[]
 for k,p in sorted(m.items()):
  matches=[x for x in repository if x["name"]==k and x["version"]==p["version"]]
  if not matches:pins.append(dict(name=k,kind="version_missing"))
  elif matches[0]["digest"]!=p["digest"]:pins.append(dict(name=k,kind="digest_mismatch"))
  else:pkgs[k]=matches[0]
 reachable=set();issues=[];queue=list(enumerate(roots))
 for fr,r in queue:
  k=r["name"];p=m.get(k)
  if p is None:issues.append({"from":fr,"name":k,"kind":"missing"})
  elif not match(p["version"],r["constraint"]):issues.append({"from":fr,"name":k,"kind":"constraint_mismatch"})
  if k not in reachable:reachable.add(k);queue.extend((k,q) for q in pkgs.get(k,{}).get("requires",[]))
 return m,pkgs,reachable,pins,issues,sorted(set(m)-reachable)
def audit(repository,roots,lock):
 m,p,r,pi,ri,extra=check(repository,roots,lock)
 return dict(valid=not pi and not ri and not extra,pin_issues=pi,requirement_issues=ri,unreachable=extra)
def churn(repository,roots,prior):
 m,sol=feasible(repository,roots);p={a["name"]:a for a in prior}
 def cost(s):return sum(pin(s[k])!=p[k] if k in s and k in p else True for k in set(s)|set(p))
 if not sol:return dict(satisfiable=False,churn=None,lock=[])
 q=min(sol,key=lambda s:(cost(s),tuple((k,s[k]["version"],s[k]["digest"]) for k in sorted(s))));return dict(satisfiable=True,churn=cost(q),lock=lock(q))
def core(repository,roots):
 if feasible(repository,roots)[1]:return dict(unsatisfiable=False,root_indices=[])
 keep=list(range(len(roots)))
 for i in list(keep):
  trial=[j for j in keep if j!=i]
  if not feasible(repository,[roots[j] for j in trial])[1]:keep=trial
 assert all(feasible(repository,[roots[j] for j in keep if j!=i])[1] for i in keep)
 return dict(unsatisfiable=True,root_indices=keep)
def explain(repository,roots,lock,target):
 m,p,reachable,pi,ri,_=check(repository,roots,lock);assert not pi and not ri
 # shortest simple named paths with deterministic root/name order.
 candidates=[]
 def walk(path):
  fr,r=path[-1];k=r["name"]
  if k==target:candidates.append(path);return
  visited={r["name"] for _,r in path}
  for req in p[k]["requires"]:
   if req["name"] not in visited:walk(path+[(k,req)])
 for i,r in enumerate(roots):walk([(i,r)])
 if not candidates:return dict(found=False,path=[])
 def key(path):return len(path),tuple(r["name"] for _,r in path),path[0][0]
 path=min(candidates,key=key);return dict(found=True,path=[dict({"from":fr},name=r["name"],constraint=r["constraint"],version=m[r["name"]]["version"],digest=m[r["name"]]["digest"]) for fr,r in path])
def prune(repository,roots,lock):
 m,p,reachable,pi,ri,_=check(repository,roots,lock);assert not pi and not ri
 return dict(retained=[p for k,p in sorted(m.items()) if k in reachable],removed=[p for k,p in sorted(m.items()) if k not in reachable])
def diff(before,after):
 a={p["name"]:p for p in before};b={p["name"]:p for p in after};out=[]
 for k in sorted(set(a)|set(b)):
  x,y=a.get(k),b.get(k)
  if x==y:continue
  if x is None:kind="added"
  elif y is None:kind="removed"
  elif cmp(y["version"],x["version"])>0:kind="upgrade"
  elif cmp(y["version"],x["version"])<0:kind="downgrade"
  elif x["version"]!=y["version"]:kind="equal_precedence_version_changed"
  else:kind="digest_changed"
  out.append(dict(name=k,kind=kind,before=x,after=y))
 return dict(changes=out)
def Task(n,r,ins,ds,cache=None):return dict(name=n,recipe_sha256=D(r),input_digests=ins,dependencies=ds,cached_key=cache)
def build(tasks):
 todo={t["name"]:t for t in tasks};keys={};out=[]
 def frame(s):a=s.encode();return struct.pack(">I",len(a))+a
 while todo:
  k=min(k for k,t in todo.items() if set(t["dependencies"])<=set(keys));t=todo.pop(k)
  fields=["atomloom-build-key-v1",k,t["recipe_sha256"],"inputs",*t["input_digests"],"dependencies"]
  for d in sorted(t["dependencies"]):fields.extend([d,keys[d]])
  h=hashlib.sha256(b"".join(map(frame,fields))).hexdigest();keys[k]=h;out.append(dict(name=k,key=h,cached_key_matches=h==t["cached_key"]))
 return dict(tasks=out,rebuild=[t["name"] for t in out if not t["cached_key_matches"]])
def File(p,path,d):return dict(package=p,path=path,kind="file",digest=D(d))
def Dir(p,path):return dict(package=p,path=path,kind="directory")
def files(entries):
 conflicts=[];groups={}
 for i,x in enumerate(entries):groups.setdefault(x["path"],[]).append(x)
 for i,j in it.combinations(range(len(entries)),2):
  a,b=entries[i],entries[j];kind=None
  if a["path"]==b["path"]:
   if a["kind"]!=b["kind"]:kind="kind_mismatch"
   elif a["kind"]=="file" and a["digest"]!=b["digest"]:kind="content_mismatch"
  else:
   for x,y in [(a,b),(b,a)]:
    if x["kind"]=="file" and y["path"].split("/")[:len(x["path"].split("/"))]==x["path"].split("/"):kind="file_ancestor"
  if kind:conflicts.append(dict(left=i,right=j,kind=kind))
 shared=[]
 for path,a in sorted(groups.items()):
  if len(a)>1 and all(x["kind"]=="file" for x in a) and len({x["digest"] for x in a})==1:shared.append(dict(path=path,digest=a[0]["digest"],packages=sorted(x["package"] for x in a)))
 return dict(conflict_free=not conflicts,conflicts=conflicts,identical_shared_files=shared)
def Var(id,o,a,f,p,d):return dict(id=id,os=o,arch=a,features=f,priority=p,digest=D(d))
def variant(os,arch,features,variants):
 a=[r for r in variants if r["os"] in (os,"*") and r["arch"] in (arch,"*") and set(r["features"])<=set(features)]
 def score(r):return (-r["priority"],-sum(r[k]!="*" for k in ("os","arch")),-len(r["features"]))
 a.sort(key=lambda r:(score(r),r["id"]));ties=[r for r in a if score(r)==score(a[0])] if a else [];selected=dict(id=ties[0]["id"],digest=ties[0]["digest"]) if len(ties)==1 else None
 return dict(status="selected" if selected else "ambiguous" if ties else "no_match",eligible=[r["id"] for r in a],top_ties=[r["id"] for r in ties],selected=selected)
REF=[filter_,resolve,audit,churn,core,explain,prune,diff,build,files,variant]
ANY=C();ONE=C(CMP("=","1.0.0"));TWO=C(CMP("=","2.0.0"))
REPO=[P("a","2.0.0","a",R("b",TWO)),P("a","1.0.0","b",R("b",ONE)),P("b","1.0.0","c"),P("b","2.0.0","d")]
ROOTS=[R("a",ANY)];LOCK=[L("a","1.0.0","b"),L("b","1.0.0","c")]
S=[dict(versions=["1.0.0-beta","1.0.0+z","1.0.0+a","2.0.0"],constraint=ONE),dict(repository=REPO,roots=ROOTS),dict(repository=REPO,roots=ROOTS,lock=LOCK),dict(repository=REPO,roots=ROOTS,prior=LOCK),dict(repository=REPO,roots=[R("a",ONE),R("a",TWO)]),dict(repository=REPO,roots=ROOTS,lock=LOCK,target="b"),dict(repository=REPO,roots=[R("b",ONE)],lock=LOCK),dict(before=LOCK,after=[L("a","2.0.0","a"),L("b","2.0.0","d")]),dict(tasks=[Task("b","a",[],["a"]),Task("a","b",[D("c")],[])]),dict(entries=[File("a","x","a"),Dir("b","x/y"),File("a","z","c"),File("b","z","c")]),dict(os="linux",arch="arm64",features=["fast"],variants=[Var("a","linux","arm64",["fast"],0,"a"),Var("b","*","arm64",[],0,"b")])]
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
 ports={};data={};steps=[];lines=[];outputs={};want={}
 for i,(op,p,d) in enumerate(zip(OPS,PORTS,S)):
  name="r"+str(i);args={}
  for k,kind in p.items():
   if i==2 and k=="lock":continue
   key=f"i{i}_{k}";ports[key]=kind;data[key]=d[k];args[k]=dict(ref="inputs."+key)
  if i==2:args["lock"]=dict(ref="steps.resolved_lock")
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":args}));lines.append("let "+name+"="+op+"@1.0.0("+",".join(k+"=$"+v["ref"] for k,v in args.items())+");");outputs[name]=dict(ref="steps."+name)
  if i==1:
   steps.append(dict(id="resolved_lock",use="object.get_records@1.0.0",**{"with":dict(object=dict(ref="steps.r1"),field=dict(value="lock"))}));lines.append('let resolved_lock=object.get_records@1.0.0(object=$steps.r1,field="lock");')
  dd=dict(d)
  if i==2:dd["lock"]=want["r1"]["lock"]
  want[name]=REF[i](**dd)
 return dict(schema=1,name="package81",inputs=ports,steps=steps,outputs=outputs),"loom 1;\nformula package81;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+"\n".join(lines)+"\n"+"".join(f"output {k}=$steps.{k};\n" for k in outputs),data,want
def main():
 only=sys.argv[1]=="--oracle-only";cli=sys.argv[1];rng=random.Random(81);good=bad=0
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
   assert all(x.returncode==0 and not x.stderr for x in rs),(i,[(x.returncode,x.stderr) for x in rs]);assert rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout)["result"],REF[i](**d));good+=1
  for i,s in enumerate(S):run(i,s)
  for mask in range(16):
   repo=[p for i,p in enumerate(REPO) if mask>>i&1]
   for roots in ([R("a",ONE)],[R("a",ANY)]):
    run(1,dict(repository=repo,roots=roots));run(3,dict(repository=repo,roots=roots,prior=LOCK));run(4,dict(repository=repo,roots=roots))
  versions=["1.0.0-alpha","1.0.0-alpha.1","1.0.0-alpha.beta","1.0.0-beta","1.0.0-beta.2","1.0.0-beta.11","1.0.0-rc.1","1.0.0","1.0.0+z","2.0.0","999999999999999999999999.0.0"]
  for op in ["=","!=","<","<=",">",">="]:
   for pre in [False,True]:run(0,dict(versions=versions,constraint=C(CMP(op,"1.0.0"),pre=pre)))
  run(0,dict(versions=versions,constraint=dict(allow_prerelease=True,any=[])));run(0,dict(versions=versions,constraint=dict(allow_prerelease=True,any=[[CMP("<","1.0.0-alpha.1")],[CMP(">","2.0.0")]])))
  for _ in range(16):
   repo=[]
   for k in "abc":
    for v in [1,2]:
     rs=[R(q,rng.choice([ANY,ONE,TWO])) for q in "abc" if q!=k and rng.randrange(3)==0];repo.append(P(k,f"{v}.0.0",rng.choice("abc"),*rs))
   roots=[R("a",rng.choice([ANY,ONE,TWO]))];d=dict(repository=repo,roots=roots);run(1,d);run(3,dict(d,prior=LOCK));run(4,dict(d,roots=roots+[R("b",TWO)]))
   q=resolve(**d)
   if q["satisfiable"]:
    run(2,dict(d,lock=q["lock"]));run(5,dict(d,lock=q["lock"],target=rng.choice(list("abc"))));run(6,dict(d,lock=q["lock"]))
   ts=[Task(k,rng.choice("abc"),[D(rng.choice("abc"))],rng.sample(list("abc"[:i]),rng.randrange(i+1))) for i,k in enumerate("abc")]
   old=build(ts);keys={t["name"]:t["key"] for t in old["tasks"]}
   for t in ts:t["cached_key"]=keys[t["name"]]
   if rng.randrange(2):ts[0]["input_digests"]=[D("d")]
   rng.shuffle(ts);run(8,dict(tasks=ts))
   run(10,dict(os="linux",arch="arm64",features=["x","y"],variants=[Var(str(i),rng.choice(["*","linux","win"]),rng.choice(["*","arm64","amd64"]),rng.sample(["x","y","z"],rng.randrange(4)),rng.randrange(-1,2),rng.choice("ab")) for i in range(5)]))
  run(2,dict(repository=REPO,roots=ROOTS,lock=[L("a","1.0.0","a")]));run(2,dict(repository=REPO,roots=ROOTS,lock=[L("a","2.0.0","a"),L("b","1.0.0","c")]))
  run(1,dict(repository=[P("a","1.0.0","a",R("b",ONE)),P("b","1.0.0","b",R("a",ONE))],roots=[R("a",ONE)]))
  run(7,dict(before=[L("a","1.0.0+x","a"),L("b","2.0.0","b"),L("c","1.0.0","c")],after=[L("a","1.0.0+y","a"),L("b","1.0.0","b"),L("d","1.0.0","d")]))
  run(9,dict(entries=[File("a","x","a"),File("b","x","b"),Dir("c","x"),File("d","x/y","a")]))
  run(10,dict(os="linux",arch="arm64",features=[],variants=[Var("a","*","*",[],0,"a"),Var("b","*","*",[],0,"b")]))
  for i,d in [(0,dict(versions=["1.0.0-01"],constraint=ANY)),(1,dict(repository=[P("a","1.0.0","a"),P("a","1.0.0","b")],roots=[])),(2,dict(repository=REPO,roots=[],lock=[L("a","1.0.0","b")]*2)),(3,dict(repository=REPO,roots=[],prior=[dict(name="a",version="bad",digest=D("a"))])),(4,dict(repository=REPO,roots=[R("a",dict(allow_prerelease=False,any=[[CMP("^","1.0.0")]]))])),(5,dict(repository=REPO,roots=ROOTS,lock=[],target="a")),(6,dict(repository=REPO,roots=ROOTS,lock=[])),(7,dict(before=[],after=[dict(name="a",version="1.0.0",digest="bad")])),(8,dict(tasks=[Task("a","a",[],["a"])])),(9,dict(entries=[Dir("a","../x")])),(10,dict(os="*",arch="arm64",features=[],variants=[]))]:run(i,d,True)
  here=Path(__file__).parent;j,t,d,e=bundle();strict(json.loads((here/"formula.json").read_text()),j);assert (here/"formula.loom").read_text()==t;strict(json.loads((here/"input.json").read_text()),d);strict(json.loads((here/"expected.json").read_text()),e)
  if only:print(f"{good} planned positive references;16 repository subsets, finite Cartesian lock choices, exact 12-step fixture; no native");return
  rs=[subprocess.run([cli,cmd,here/f,"--input",here/"input.json"],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,f in [("run","formula.json"),("run-text","formula.loom")]]
  assert all(x.returncode==0 and not x.stderr for x in rs) and rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout),e)
 print(f"{good} positive, {bad} whole refusals both DSL; 12-step package lab")
if __name__=="__main__":main()
