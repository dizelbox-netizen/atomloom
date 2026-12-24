"""Independent finite test-design and Mealy conformance references."""
import itertools as it,json,random,subprocess,sys,tempfile
from collections import deque
from pathlib import Path
OPS=["design.audit_feasible_t_way_test_coverage_int","design.minimum_feasible_t_way_test_suite_int","design.audit_unique_cause_mcdc_int","design.minimum_unique_cause_mcdc_suite_int","logic.audit_saved_mealy_trace_int","logic.shortest_mealy_state_distinguishing_word_int","logic.build_mealy_characterizing_suffix_suite_int","logic.compare_mealy_output_languages_int","logic.shortest_mealy_transition_cover_walk_int","design.minimum_saved_mealy_transition_pair_suite_int","design.shrink_mealy_terminal_output_mismatch_word_int"]
P=dict(level_counts="array",feasible_rows="array",strength="int64")
PORTS=[dict(P,selected="array"),P,dict(variable_count="int64",outputs="array",selected="array"),dict(variable_count="int64",outputs="array"),dict(machine="object",word="array",observed="array"),dict(machine="object",left="int64",right="int64"),dict(machine="object"),dict(left="object",right="object"),dict(machine="object"),dict(machine="object",words="array"),dict(left="object",right="object",word="array")]
def project(row,strength):return {(f,tuple(row[i] for i in f)) for f in it.combinations(range(len(row)),strength)}
def cover(level_counts,feasible_rows,strength,selected):
 p=[project(r,strength) for r in feasible_rows];universe=set().union(*p);covered=set().union(*(p[i] for i in selected));missing=sorted(universe-covered)
 return dict(complete=not missing,feasible_interactions=len(universe),covered_interactions=len(covered),missing=[dict(factors=list(a),levels=list(b)) for a,b in missing])
def min_suite(sets):
 universe=set().union(*sets)
 for n in range(len(sets)+1):
  for ids in it.combinations(range(len(sets)),n):
   if set().union(*(sets[i] for i in ids))==universe:return list(ids),len(universe)
def mincover(level_counts,feasible_rows,strength):
 ids,n=min_suite([project(r,strength) for r in feasible_rows]);return dict(selected=ids,test_count=len(ids),feasible_interactions=n)
def mcdc(variable_count,outputs,selected):
 pairs=[];missing=[]
 for k in range(variable_count):
  witnesses=[(a,b) for a,b in it.combinations(sorted(selected),2) if a^b==1<<k and outputs[a]!=outputs[b]]
  if witnesses:
   a,b=min(witnesses);pairs.append(dict(variable=k,low=a,high=b))
  else:missing.append(k)
 return dict(complete=not missing,pairs=pairs,missing_variables=missing)
def minmcdc(variable_count,outputs):
 all_=list(range(len(outputs)));allr=mcdc(variable_count,outputs,all_)
 if not allr["complete"]:return dict(feasible=False,selected=[],pairs=[],missing_variables=allr["missing_variables"])
 for n in range(1,len(outputs)+1):
  for a in it.combinations(all_,n):
   r=mcdc(variable_count,outputs,a)
   if r["complete"]:return dict(feasible=True,selected=list(a),pairs=r["pairs"],missing_variables=[])
def M(s,t,o):return dict(start=s,transitions=t,outputs=o)
def execute(m,w,s=None):
 if s is None:s=m["start"]
 out=[];edges=[];n=len(m["transitions"][0])
 for a in w:
  out.append(m["outputs"][s][a]);edges.append(s*n+a);s=m["transitions"][s][a]
 return out,s,edges
def trace(machine,word,observed):
 out,s,edges=execute(machine,word);bad=[dict(position=i,expected=x,observed=y) for i,(x,y) in enumerate(zip(out,observed)) if x!=y]
 return dict(conforms=not bad,expected=out,end_state=s,transitions=edges,mismatches=bad)
def distinguish_word(a,b,x,y):
 # Direct exhaustive words up to product-state bound for small reference models.
 alpha=range(len(a["transitions"][0]));bound=len(a["transitions"])*len(b["transitions"])
 for n in range(1,bound+1):
  for w in it.product(alpha,repeat=n):
   if execute(a,w,x)[0]!=execute(b,w,y)[0]:return list(w)
 return []
def distinguish(machine,left,right):
 w=distinguish_word(machine,machine,left,right)
 return dict(distinguishable=bool(w),word=w,left_outputs=execute(machine,w,left)[0],right_outputs=execute(machine,w,right)[0])
def characterize(machine):
 words=set();same=[]
 for a,b in it.combinations(range(len(machine["transitions"])),2):
  w=distinguish_word(machine,machine,a,b)
  if w:words.add(tuple(w))
  else:same.append([a,b])
 return dict(words=[list(w) for w in sorted(words,key=lambda w:(len(w),w))],indistinguishable_pairs=same)
def compare(left,right):
 w=distinguish_word(left,right,left["start"],right["start"])
 return dict(equivalent=not w,word=w,left_outputs=execute(left,w)[0],right_outputs=execute(right,w)[0])
def transition_cover(machine):
 # Independent reach closure, then breadth paths represented by frozenset edge IDs.
 n=len(machine["transitions"]);a=len(machine["transitions"][0]);reach={machine["start"]}
 while True:
  nxt=reach|{v for s in reach for v in machine["transitions"][s]}
  if nxt==reach:break
  reach=nxt
 required={s*a+i for s in reach for i in range(a)};q=deque([((),machine["start"],frozenset())]);seen={(machine["start"],frozenset())}
 while q:
  w,s,edges=q.popleft()
  if edges==required:return dict(feasible=True,word=list(w),transitions=execute(machine,w)[2],end_state=s,required_count=len(required))
  for i in range(a):
   v=machine["transitions"][s][i];e=edges|{s*a+i}
   if (v,e) not in seen:seen.add((v,e));q.append((w+(i,),v,e))
 return dict(feasible=False,word=[],transitions=[],end_state=None,required_count=len(required))
def pair_suite(machine,words):
 s=[]
 for w in words:
  e=execute(machine,w)[2];s.append(set(zip(e,e[1:])))
 ids,n=min_suite(s);return dict(selected=ids,test_count=len(ids),observed_transition_pairs=n)
def shrink(left,right,word):
 for n in range(1,len(word)+1):
  for a in it.combinations(range(len(word)),n):
   w=[word[i] for i in a];x=execute(left,w)[0];y=execute(right,w)[0]
   if x[-1]!=y[-1]:return dict(shrunk=n<len(word),selected=list(a),word=w,left_outputs=x,right_outputs=y)
 raise AssertionError("input is not failing")
REF=[cover,mincover,mcdc,minmcdc,trace,distinguish,characterize,compare,transition_cover,pair_suite,shrink]
ROWS=[[0,0],[0,1],[1,0],[1,1]]
M1=M(0,[[0,1],[0,1]],[[0,0],[1,1]]);M2=M(0,[[0,0]],[[0,0]])
S=[dict(level_counts=[2,2],feasible_rows=ROWS,strength=2,selected=[0,3]),dict(level_counts=[2,2],feasible_rows=ROWS,strength=1),dict(variable_count=2,outputs=[False,False,False,True],selected=[1,2,3]),dict(variable_count=2,outputs=[False,False,False,True]),dict(machine=M1,word=[1,0],observed=[0,0]),dict(machine=M1,left=0,right=1),dict(machine=M1),dict(left=M1,right=M2),dict(machine=M1),dict(machine=M1,words=[[1,0],[1,0],[0,1]]),dict(left=M1,right=M2,word=[0,1,0])]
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
   key=f"i{i}_{k}";ports[key]=kind;data[key]=d[k];args[k]=dict(ref="inputs."+key)
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":args}));lines.append("let "+name+"="+op+"@1.0.0("+",".join(k+"=$"+v["ref"] for k,v in args.items())+");");outputs[name]=dict(ref="steps."+name);want[name]=REF[i](**d)
  if i==1:
   steps.extend([dict(id="selected",use="object.get_array@1.0.0",**{"with":dict(object=dict(ref="steps.r1"),field=dict(value="selected"))}),dict(id="verified_coverage",use=OPS[0]+"@1.0.0",**{"with":dict(level_counts=dict(ref="inputs.i1_level_counts"),feasible_rows=dict(ref="inputs.i1_feasible_rows"),strength=dict(ref="inputs.i1_strength"),selected=dict(ref="steps.selected"))})]);lines.extend(['let selected=object.get_array@1.0.0(object=$steps.r1,field="selected");',f'let verified_coverage={OPS[0]}@1.0.0(level_counts=$inputs.i1_level_counts,feasible_rows=$inputs.i1_feasible_rows,strength=$inputs.i1_strength,selected=$steps.selected);']);outputs["verified_coverage"]=dict(ref="steps.verified_coverage");want["verified_coverage"]=cover(**dict(d,selected=want[name]["selected"]))
 return dict(schema=1,name="test_engineering83",inputs=ports,steps=steps,outputs=outputs),"loom 1;\nformula test_engineering83;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+"\n".join(lines)+"\n"+"".join(f"output {k}=$steps.{k};\n" for k in outputs),data,want
def main():
 only=sys.argv[1]=="--oracle-only";cli=sys.argv[1];rng=random.Random(83);good=bad=0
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
  for t in range(16):
   outputs=[bool(t>>j&1) for j in range(4)];run(3,dict(variable_count=2,outputs=outputs))
   for m in range(16):
    d=dict(variable_count=2,outputs=outputs,selected=[j for j in range(4) if m>>j&1]);mcdc(**d)
    if m%4==0:run(2,d)
  universe=[list(v) for v in it.product(range(2),repeat=3)]
  for _ in range(24):
   rows=[r for r in universe if rng.randrange(2)];d=dict(level_counts=[2,2,2],feasible_rows=rows,strength=rng.randrange(1,4));run(1,d);run(0,dict(d,selected=[j for j in range(len(rows)) if rng.randrange(2)]))
  for _ in range(20):
   n=rng.randint(1,3);machine=M(rng.randrange(n),[[rng.randrange(n) for _ in range(2)] for _ in range(n)],[[rng.randrange(2) for _ in range(2)] for _ in range(n)])
   run(6,dict(machine=machine));run(8,dict(machine=machine));run(5,dict(machine=machine,left=0,right=n-1))
   word=[rng.randrange(2) for _ in range(5)];run(4,dict(machine=machine,word=word,observed=[rng.randrange(2) for _ in word]))
   words=[[rng.randrange(2) for _ in range(rng.randrange(1,6))] for _ in range(4)];run(9,dict(machine=machine,words=words));run(7,dict(left=machine,right=M2))
   if execute(machine,word)[0][-1]!=execute(M2,word)[0][-1]:run(10,dict(left=machine,right=M2,word=word))
  run(8,dict(machine=M(0,[[1,1],[1,1]],[[0,0],[0,0]])));run(7,dict(left=M1,right=M1));run(5,dict(machine=M1,left=0,right=0))
  run(1,dict(level_counts=[2,2],feasible_rows=[],strength=2));run(9,dict(machine=M1,words=[[],[0],[1]]))
  for i,d in [(0,dict(level_counts=[2],feasible_rows=[[0],[0]],strength=1,selected=[0])),(1,dict(level_counts=[2],feasible_rows=[[2]],strength=1)),(2,dict(variable_count=2,outputs=[False],selected=[])),(3,dict(variable_count=5,outputs=[False]*32)),(4,dict(machine=M1,word=[2],observed=[0])),(5,dict(machine=M1,left=0,right=2)),(6,dict(machine=M(0,[[3]],[[0]]))),(7,dict(left=M1,right=M(0,[[0]],[[0]]))),(8,dict(machine=M(0,[[0]*8]*3,[[0]*8]*3))),(9,dict(machine=M1,words=[[2]])),(10,dict(left=M1,right=M2,word=[0]))]:run(i,d,True)
  here=Path(__file__).parent;j,t,d,e=bundle();strict(json.loads((here/"formula.json").read_text()),j);assert (here/"formula.loom").read_text()==t;strict(json.loads((here/"input.json").read_text()),d);strict(json.loads((here/"expected.json").read_text()),e)
  if only:print(f"{good} planned positive references;256 exhaustive MC/DC audits, exact13-step fixture; no native");return
  rs=[subprocess.run([cli,cmd,here/f,"--input",here/"input.json"],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,f in [("run","formula.json"),("run-text","formula.loom")]]
  assert all(x.returncode==0 and not x.stderr for x in rs) and rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout),e)
 print(f"{good} positive, {bad} whole refusals both DSL; 13-step test-engineering lab")
if __name__=="__main__":main()
