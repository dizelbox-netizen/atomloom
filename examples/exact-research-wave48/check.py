"""Independent exact breakpoint, completion, orthogonal span and pair oracles."""
from fractions import Fraction as F
from itertools import product,combinations
from pathlib import Path
import json,random,subprocess,sys,tempfile
names=["metrics.huber_location_interval_int","metrics.paired_brier_missing_outcome_bounds_int","design.audit_linear_contrast_estimability_int","metrics.adjusted_rand_index_exact"]
ports=[dict(samples="array",delta="int64"),dict(rows="records",scale="int64"),dict(matrix="array",contrasts="array"),dict(rows="records")]
ids=["huber","brier_bounds","estimability","rand"]
def rat(x):
 x=F(x);return dict(numerator=str(x.numerator),denominator=str(x.denominator))
def decode(x):return F(int(x["numerator"]),int(x["denominator"]))
def huber(samples,delta):
 bp=sorted({F(v+d) for v in samples for d in (-delta,delta)})
 score=lambda m:sum(max(-delta,min(delta,x-m)) for x in samples)
 roots=[x for x in bp if score(x)==0]
 for a,b in zip(bp,bp[1:]):
  sa,sb=score(a),score(b)
  if sa>0>sb:roots.append(a+F(sa,sa-sb)*(b-a))
 lo,hi=min(roots),max(roots);mid=(lo+hi)/2
 loss=sum(r*r if abs(r)<=delta else 2*delta*abs(r)-delta**2 for r in (F(v)-mid for v in samples))
 return dict(sample_count=len(samples),minimizer_lower=rat(lo),minimizer_upper=rat(hi),midpoint=rat(mid),doubled_loss=rat(loss))
def brier(rows,scale):
 choices=[]
 for r in rows:
  ys=(1,) if r["event"]=="positive" else (0,) if r["event"]=="negative" else (0,1)
  choices.append([(F(r["left_score"],scale)-y)**2 for y in ys])
 # Compute attainable per-case vectors directly; extrema of sum are separable.
 vec=[]
 for r in rows:
  ys=(1,) if r["event"]=="positive" else (0,) if r["event"]=="negative" else (0,1)
  pairs=[((F(r["left_score"],scale)-y)**2,(F(r["right_score"],scale)-y)**2) for y in ys]
  vec.append([(a,b,b-a) for a,b in pairs])
 n=len(rows);ext=[(sum(min(x[i] for x in v) for v in vec)/n,sum(max(x[i] for x in v) for v in vec)/n) for i in range(3)]
 # For small samples independently enumerate all joint completions, never subtract marginal bounds.
 if n<=10:
  totals=[tuple(sum(x[i] for x in completion)/n for i in range(3)) for completion in product(*vec)]
  assert ext==[(min(x[i] for x in totals),max(x[i] for x in totals)) for i in range(3)]
 lo,hi=ext[2];status="right_always_higher_loss" if lo>0 else "left_always_higher_loss" if hi<0 else "always_equal_loss" if lo==hi==0 else "sign_not_identified"
 bounds=lambda z:dict(lower=rat(z[0]),upper=rat(z[1]))
 return dict(sample_count=n,unknown_outcomes=sum(r["event"]=="unknown" for r in rows),left_mean_brier=bounds(ext[0]),right_mean_brier=bounds(ext[1]),paired_right_minus_left_mean_brier=bounds(ext[2]),paired_sign_evidence=status)
def dot(a,b):return sum(x*y for x,y in zip(a,b))
def gram(matrix):
 n=len(matrix);basis=[]
 for i,row in enumerate(matrix):
  v=list(map(F,row));w=[F(j==i) for j in range(n)]
  for u,c in basis:
   z=F(dot(v,u),dot(u,u));v=[x-z*y for x,y in zip(v,u)];w=[x-z*y for x,y in zip(w,c)]
  if any(v):basis.append((v,w))
 return basis
def span_oracle(matrix,contrasts):
 n,p=len(matrix),len(matrix[0]);basis=gram(matrix);out=[]
 for i,c in enumerate(contrasts):
  v=list(map(F,c));weights=[F()]*n
  for u,w in basis:
   z=F(dot(c,u),dot(u,u));v=[x-z*y for x,y in zip(v,u)];weights=[x+z*y for x,y in zip(weights,w)]
  estimable=not any(v)
  # Independent orthogonal decomposition, not implementation's RREF;
  # earliest independent rows give unique canonical support coefficients.
  out.append(dict(ordinal=i,estimable=estimable,row_weights=[rat(w) for w in weights] if estimable else None,null_witness=None if estimable else [rat(w/dot(c,v)) for w in v]))
 return dict(row_count=n,parameter_count=p,rank=len(basis),contrasts=out)
def verify_span(report,inp):
 o=span_oracle(**inp);assert report.keys()==o.keys()
 for k in ("row_count","parameter_count","rank"):assert report[k]==o[k]
 assert len(report["contrasts"])==len(o["contrasts"])
 for r,w,c in zip(report["contrasts"],o["contrasts"],inp["contrasts"]):
  assert r.keys()==w.keys() and r["ordinal"]==w["ordinal"] and r["estimable"]==w["estimable"]
  assert r["row_weights"]==w["row_weights"]
  if r["estimable"]:assert r["null_witness"] is None
  else:
   # Certificate is not unique. Verify exact normalized nullspace condition,
   # rather than requiring orthogonal witness to match row-pivot witness.
   v=list(map(decode,r["null_witness"]));assert len(v)==len(c) and dot(c,v)==1
   assert all(dot(row,v)==0 for row in inp["matrix"])
def ari(rows):
 aa=ab=ba=bb=0
 for a,b in combinations(rows,2):
  l=a["left"]==b["left"];r=a["right"]==b["right"]
  if l and r:aa+=1
  elif l:ab+=1
  elif r:ba+=1
  else:bb+=1
 n=aa+ab+ba+bb;expected=F((aa+ab)*(aa+ba),n);den=F(2*aa+ab+ba,2)-expected
 return dict(sample_count=len(rows),pair_count=n,same_both=aa,same_left_only=ab,same_right_only=ba,different_both=bb,adjusted_rand_defined=bool(den),adjusted_rand_index=rat((aa-expected)/den) if den else None)
def pred(l,r,event):return dict(left_score=l,right_score=r,event=event)
def clusters(a,b):return [dict(id=str(i),left=x,right=y) for i,(x,y) in enumerate(zip(a,b))]
samples=[dict(samples=[0,10],delta=2),dict(rows=[pred(1,4,"positive"),pred(0,3,"negative"),pred(2,4,"unknown")],scale=4),dict(matrix=[[1,0,1],[0,1,1]],contrasts=[[1,1,2],[0,0,1],[0,0,0]]),dict(rows=clusters(["A","A","B","B"],["X","Y","Y","Y"]))]
oracles=[huber,brier,span_oracle,ari]
bad=[
 (0,dict(samples=[],delta=1)),(0,dict(samples=[1],delta=0)),(0,dict(samples=[True],delta=1)),(0,dict(samples=[0]*1025,delta=1)),
 (1,dict(rows=[pred(1,4,"missing")],scale=4)),(1,dict(rows=[pred(-1,1,"positive")],scale=4)),(1,dict(rows=[pred(1,5,"unknown")],scale=4)),(1,dict(rows=[dict(left_score=0,right_score=1,event="positive",extra=1)],scale=4)),(1,dict(rows=[],scale=4)),(1,dict(rows=[pred(0,0,"negative")]*513,scale=4)),
 (2,dict(matrix=[[1,0],[0]],contrasts=[[1,0]])),(2,dict(matrix=[[1,0]],contrasts=[[1]])),(2,dict(matrix=[[1]*17],contrasts=[[0]*17])),(2,dict(matrix=[[1]],contrasts=[[0]]*33)),(2,dict(matrix=[[True]],contrasts=[[1]])),
 (3,dict(rows=clusters(["A"],["B"]))),(3,dict(rows=[dict(id="x",left="A",right="B")]*2)),(3,dict(rows=[dict(id="0",left="",right="B"),dict(id="1",left="A",right="C")])),(3,dict(rows=clusters(["A"*257,"B"],["X","Y"]))),(3,dict(rows=clusters(["A"]*2049,["X"]*2049)))]
def bundle():
 inputs={};data={};steps=[];outputs={};lines=["loom 1;","formula research_wave48;"]
 for ident,ps,inp in zip(ids,ports,samples):
  for k,v in ps.items():
   key=ident+"_"+k;inputs[key]=v;data[key]=inp[k];lines.append(f"input {key}: {v};")
 for ident,op,ps in zip(ids,names,ports):
  op+="@1.0.0";steps.append(dict(id=ident,use=op,with_={k:dict(ref="inputs."+ident+"_"+k) for k in ps}));steps[-1]["with"]=steps[-1].pop("with_");outputs[ident]=dict(ref="steps."+ident)
  lines.append(f"let {ident} = {op}("+", ".join(f"{k} = $inputs.{ident}_{k}" for k in ps)+");")
 for ident in ids:lines.append(f"output {ident} = $steps.{ident};")
 expected={ident:f(**s) for ident,f,s in zip(ids,oracles,samples)}
 # For the sample, the normalized null witness is unique because nullity=1,
 # so the independent orthogonal witness exactly matches the native pivot witness.
 return dict(schema=1,name="research_wave48",inputs=inputs,steps=steps,outputs=outputs),"\n".join(lines)+"\n",data,expected
def main():
 cli=Path(sys.argv[1]).resolve(strict=True);rng=random.Random(194848);lo,hi=-(1<<63),(1<<63)-1;count=refusals=0
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);j=p/"f.json";t=p/"f.loom";q=p/"input.json"
  def run(i,inp,reject=False):
   nonlocal count,refusals
   op=names[i]+"@1.0.0";ps=ports[i]
   step=dict(id="r",use=op);step["with"]={k:dict(ref="inputs."+k) for k in ps}
   j.write_text(json.dumps(dict(schema=1,name="probe",inputs=ps,steps=[step],outputs=dict(report=dict(ref="steps.r")))))
   t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ps.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ps)+");\noutput report=$steps.r;\n")
   q.write_text(json.dumps(inp))
   rs=[subprocess.run([cli,c,f,"--input",q],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for c,f in (("run",j),("run-text",t))]
   if reject:
    assert all(r.returncode==1 and not r.stdout.strip() for r in rs),(i,inp,[(r.returncode,r.stderr,r.stdout) for r in rs]);refusals+=1;return
   assert all(not r.returncode and not r.stderr for r in rs),(i,inp,[r.stderr for r in rs]);assert rs[0].stdout==rs[1].stdout
   observed=json.loads(rs[0].stdout)["report"]
   if i==2:verify_span(observed,inp)
   else:assert observed==oracles[i](**inp),(i,inp,observed,oracles[i](**inp))
   count+=1
  for i,s in enumerate(samples):run(i,s)
  for _ in range(10):
   run(0,dict(samples=[rng.choice([lo,hi,-9,0,7]) for _ in range(rng.randrange(1,10))],delta=rng.choice([1,3,hi])))
   scale=rng.choice([2,7,hi]);run(1,dict(rows=[pred(rng.choice([0,1,scale]),rng.choice([0,1,scale]),rng.choice(["positive","negative","unknown"])) for _ in range(rng.randrange(1,10))],scale=scale))
   n,p=rng.randrange(1,6),rng.randrange(1,6);mat=[[rng.randrange(-4,5) for _ in range(p)] for _ in range(n)];basis=[rng.choice(mat),[rng.randrange(-4,5) for _ in range(p)],[0]*p]
   run(2,dict(matrix=mat,contrasts=basis))
   n=rng.randrange(2,20);run(3,dict(rows=clusters([rng.choice("ABC") for _ in range(n)],[rng.choice("XY") for _ in range(n)])))
  ext=[dict(samples=[lo,hi]*512,delta=hi),dict(rows=[pred(0,hi,"unknown")]*512,scale=hi),dict(matrix=[[hi if i==j else 0 for j in range(16)] for i in range(16)]+[[0]*16 for _ in range(16)],contrasts=[[hi if i==j else 0 for j in range(16)] for i in range(16)]*2),dict(rows=clusters([str(i) for i in range(2048)],[str(i) for i in range(2048)]))]
  for i,s in enumerate(ext):run(i,s)
  for i,s in bad:run(i,s,True)
  here=Path(__file__).parent;portable,text,inp,expected=bundle()
  assert json.loads((here/"formula.json").read_text())==portable and (here/"formula.loom").read_text()==text
  assert json.loads((here/"input.json").read_text())==inp and json.loads((here/"expected.json").read_text())==expected
  rs=[subprocess.run([cli,c,here/f,"--input",here/"input.json"],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for c,f in (("run","formula.json"),("run-text","formula.loom"))]
  assert all(r.returncode==0 and not r.stderr for r in rs) and rs[0].stdout==rs[1].stdout and json.loads(rs[0].stdout)==expected
 print(f"{count} exact, {refusals} whole refusals both DSL and one four-atom bundle; span certificates checked independently")
if __name__=="__main__":main()
