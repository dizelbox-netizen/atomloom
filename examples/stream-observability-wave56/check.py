"""Independent saved-event replay, exact rolling ratio and sketch oracles."""
from collections import Counter
from fractions import Fraction
from itertools import product
from pathlib import Path
import hashlib
import json
import random
import struct
import subprocess
import sys
import tempfile

ids=["windows","sessions","burn","multi_burn","top","cm_a","cm_merge","cm_query","mg_a","mg_merge"]
ops=["records.replay_event_time_tumbling_windows_int","records.replay_event_time_session_merges_int",
 "metrics.rolling_slo_burn_exact_int","metrics.audit_multiwindow_slo_burn_int","metrics.rolling_weighted_top_categories_int",
 "metrics.build_count_min_sketch_int","metrics.merge_count_min_sketches_int","metrics.query_count_min_sketch_int",
 "metrics.summarize_weighted_misra_gries_int","metrics.merge_weighted_misra_gries_int"]
ports=[dict(events="records",origin="int64",width="int64",allowed_lateness="int64"),
 dict(events="records",gap="int64",allowed_lateness="int64"),
 dict(rows="records",evaluations="array",width="int64",allowed_num="int64",allowed_den="int64"),
 dict(rows="records",evaluations="array",rules="records",allowed_num="int64",allowed_den="int64"),
 dict(rows="records",evaluations="array",width="int64",k="int64"),
 dict(rows="records",width="int64",depth="int64",seed="string"),dict(left="object",right="object"),dict(sketch="object",keys="array"),
 dict(rows="records",capacity="int64"),dict(left="object",right="object")]
outputs=["object","object","records","records","records","object","object","records","object","object"]
def rat(v):
 r=Fraction(v);return dict(numerator=str(r.numerator),denominator=str(r.denominator))
def event(key,at,value):return dict(kind="event",key=key,at=at,value=value)
def water(at):return dict(kind="watermark",at=at)
def slo(at,total,failed):return dict(at=at,total=total,failed=failed)
def f(key,count):return dict(key=key,count=count)
def cat(at,key,count):return dict(at=at,key=key,count=count)
def rule(id,short,long,n,d,minimum):return dict(id=id,short_width=short,long_width=long,threshold_num=n,threshold_den=d,minimum_total=minimum)
def windows(events,origin,width,allowed_lateness):
 # Rebuild all active buckets from individual accepted observations.
 active=[];obs=[];closed=[];w=None
 def start(r):return origin+((r["at"]-origin)//width)*width
 def groups():
  keys=sorted({(r["key"],start(r)) for i,r in active})
  return [(k,t,[(i,r) for i,r in active if r["key"]==k and start(r)==t]) for k,t in keys]
 def output(k,t,g):return dict(key=k,start=str(t),end=str(t+width),close_at=str(t+width+allowed_lateness),count=len(g),sum=str(sum(r["value"] for i,r in g)))
 for i,r in enumerate(events):
  if r["kind"]=="watermark":
   w=r["at"];remove=set()
   for k,t,g in groups():
    if t+width+allowed_lateness<=w:
     closed.append(dict(output(k,t,g),watermark_ordinal=i,watermark=w));remove|={j for j,_ in g}
   active=[(j,r) for j,r in active if j not in remove]
  else:
   t=start(r);s="too_late" if w is not None and w>=t+width+allowed_lateness else "late_accepted" if w is not None and w>=t+width else "on_time"
   obs.append(dict(ordinal=i,key=r["key"],start=str(t),end=str(t+width),state=s))
   if s!="too_late":active.append((i,r))
 return dict(observations=obs,finalized=closed,open=[output(k,t,g) for k,t,g in groups()],last_watermark=w)
def sessions(events,gap,allowed_lateness):
 # Recompute connected components from all individual active event times,
 # sorted by key/tick/ordinal (not a maintained interval merge algorithm).
 active=[];obs=[];closed=[];w=None
 def clusters(rows):
  groups=[]
  for i,r in sorted(rows,key=lambda pair:(pair[1]["key"],pair[1]["at"],pair[0])):
   if not groups or groups[-1][-1][1]["key"]!=r["key"] or r["at"]-groups[-1][-1][1]["at"]>gap:groups.append([])
   groups[-1].append((i,r))
  return groups
 def output(g):
  first,last=g[0][1]["at"],g[-1][1]["at"]
  return dict(key=g[0][1]["key"],session_id=min(i for i,r in g),first=first,last=last,close_at=str(last+gap+allowed_lateness),count=len(g),sum=str(sum(r["value"] for i,r in g)))
 for i,r in enumerate(events):
  if r["kind"]=="watermark":
   w=r["at"];remove=set()
   for g in clusters(active):
    v=output(g)
    if int(v["close_at"])<=w:closed.append(dict(v,watermark_ordinal=i,watermark=w));remove|={j for j,_ in g}
   active=[(j,r) for j,r in active if j not in remove]
  else:
   candidate=next(g for g in clusters(active+[(i,r)]) if any(j==i for j,_ in g))
   v=output(candidate);s="too_late" if w is not None and int(v["close_at"])<=w else "late_accepted" if w is not None and r["at"]<w else "on_time"
   members={j for j,_ in candidate}
   merged=sorted(output(g)["session_id"] for g in clusters(active) if members&{j for j,_ in g}) if s!="too_late" else []
   obs.append(dict(ordinal=i,key=r["key"],first=v["first"],last=v["last"],state=s,session_id=v["session_id"] if s!="too_late" else None,merged_session_ids=merged))
   if s!="too_late":active.append((i,r))
 return dict(observations=obs,finalized=closed,open=[output(g) for g in clusters(active)],last_watermark=w)
def stats(rows,at,width,n,d):
 selected=[r for r in rows if at-width<r["at"]<=at];total=sum(r["total"] for r in selected);failed=sum(r["failed"] for r in selected)
 ratio=Fraction(failed,total) if total else None
 return dict(start_exclusive=str(at-width),total=str(total),failed=str(failed),failure_ratio=None if ratio is None else rat(ratio),
             burn_ratio=None if ratio is None else rat(ratio/Fraction(n,d)),remaining_failure_budget=rat(Fraction(n,d)*total-failed))
def burn(rows,evaluations,width,allowed_num,allowed_den):
 return [dict(stats(rows,t,width,allowed_num,allowed_den),ordinal=i,evaluation=t) for i,t in enumerate(evaluations)]
def multi(rows,evaluations,rules,allowed_num,allowed_den):
 out=[]
 for i,t in enumerate(evaluations):
  for r in rules:
   s=stats(rows,t,r["short_width"],allowed_num,allowed_den);l=stats(rows,t,r["long_width"],allowed_num,allowed_den)
   if min(int(s["total"]),int(l["total"]))<r["minimum_total"]:active=None;state="insufficient"
   else:
    q=Fraction(r["threshold_num"],r["threshold_den"])
    active=all(Fraction(int(x["burn_ratio"]["numerator"]),int(x["burn_ratio"]["denominator"]))>=q for x in (s,l))
    state="active" if active else "inactive"
   out.append(dict(ordinal=i,evaluation=t,rule=r["id"],active=active,state=state,short=s,long=l))
 return out
def top(rows,evaluations,width,k):
 out=[]
 for i,t in enumerate(evaluations):
  c=Counter()
  for r in rows:
   if t-width<r["at"]<=t:c[r["key"]]+=r["count"]
  out.append(dict(ordinal=i,evaluation=t,start_exclusive=str(t-width),distinct=len(c),total=str(sum(c.values())),
                  top=[dict(key=key,count=str(c[key])) for key in sorted(c,key=lambda key:(-c[key],key))[:k]]))
 return out
def cm_index(seed,key,row,width):
 seed,key=seed.encode(),key.encode()
 frame=b"atomloom-count-min-v1\0"+struct.pack(">I",row)+struct.pack(">I",len(seed))+seed+struct.pack(">I",len(key))+key
 return int.from_bytes(hashlib.sha256(frame).digest()[:8],"big")%width
def cm_build(rows,width,depth,seed):
 # Exact dictionary of frequencies first, then project buckets independently.
 freq=Counter()
 for r in rows:freq[r["key"]]+=r["count"]
 counters=[[sum(v for k,v in freq.items() if cm_index(seed,k,i,width)==j) for j in range(width)] for i in range(depth)]
 return dict(width=width,depth=depth,seed=seed,total=str(sum(freq.values())),counters=[[str(v) for v in row] for row in counters])
def cm_merge(left,right):
 sketches=[left,right];s=left;w,d,seed=s["width"],s["depth"],s["seed"]
 return dict(width=w,depth=d,seed=seed,total=str(sum(int(x["total"]) for x in sketches)),
             counters=[[str(sum(int(x["counters"][i][j]) for x in sketches)) for j in range(w)] for i in range(d)])
def cm_query(sketch,keys):
 w,d,seed=sketch["width"],sketch["depth"],sketch["seed"]
 return [dict(ordinal=i,key=k,estimate=str(min(int(sketch["counters"][j][cm_index(seed,k,j,w)]) for j in range(d)))) for i,k in enumerate(keys)]
def mg_unit(rows,capacity):
 # Explicit unweighted stream expansion, independent of weighted decrement optimization.
 c=Counter();debt=0
 for r in rows:
  assert 0<r["count"]<=1024
  for _ in range(r["count"]):
   k=r["key"]
   if k in c or len(c)<capacity:c[k]+=1
   else:
    debt+=1;c=Counter({x:v-1 for x,v in c.items() if v>1})
 return c,debt
def mg_result(c,d,total,k):
 assert sum(c.values())+(k+1)*d==total
 return dict(capacity=k,total=str(total),decrements=str(d),counters=[dict(key=x,count=str(c[x])) for x in sorted(c)])
def mg_build(rows,capacity):
 c,d=mg_unit(rows,capacity);return mg_result(c,d,sum(r["count"] for r in rows),capacity)
def mg_merge(left,right):
 summaries=[left,right];k=left["capacity"];rows=[f(r["key"],int(r["count"])) for s in summaries for r in sorted(s["counters"],key=lambda x:x["key"])]
 c,d=mg_unit(rows,k);return mg_result(c,d+sum(int(s["decrements"]) for s in summaries),sum(int(s["total"]) for s in summaries),k)
def verify_counts(rows,cm,mg):
 exact=Counter()
 for r in rows:exact[r["key"]]+=r["count"]
 estimate=cm_query(cm,sorted(exact)+["unseen"])
 assert all(int(r["estimate"])>=exact[r["key"]] for r in estimate)
 lower={r["key"]:int(r["count"]) for r in mg["counters"]};d=int(mg["decrements"]);k=mg["capacity"]
 assert sum(lower.values())+(k+1)*d==sum(exact.values())
 assert all(lower.get(x,0)<=v<=lower.get(x,0)+d for x,v in exact.items())
oracles=[windows,sessions,burn,multi,top,cm_build,cm_merge,cm_query,mg_build,mg_merge]
events=[event("service-a",0,3),event("service-a",10,7),water(6),event("service-a",5,-2),event("service-b",11,1),water(18),event("service-a",5,99)]
slo_rows=[slo(0,10,2),slo(5,10,1),slo(11,5,0),slo(11,5,3)]
evals=[5,11,21]
rules=[rule("burn",5,12,2,1,10),rule("low-volume",5,12,1,1,11)]
cats=[cat(0,"timeouts",2),cat(5,"timeouts",3),cat(5,"invalid",3),cat(11,"invalid",2)]
a=[f("timeouts",3),f("invalid",2),f("other",1)]
b=[f("timeouts",2),f("quota",4)]
ca,cb=cm_build(a,4,3,"saved-seed"),cm_build(b,4,3,"saved-seed")
ma,mb=mg_build(a,2),mg_build(b,2)
sample=[dict(events=events,origin=0,width=10,allowed_lateness=3),dict(events=events,gap=5,allowed_lateness=3),
 dict(rows=slo_rows,evaluations=evals,width=5,allowed_num=1,allowed_den=20),
 dict(rows=slo_rows,evaluations=evals,rules=rules,allowed_num=1,allowed_den=20),
 dict(rows=cats,evaluations=evals,width=12,k=2),dict(rows=a,width=4,depth=3,seed="saved-seed"),
 dict(left=ca,right=cb),dict(sketch=cm_merge(ca,cb),keys=["timeouts","invalid","quota","missing"]),
 dict(rows=a,capacity=2),dict(left=ma,right=mb)]
def strict(a,b):
 assert type(a) is type(b),(a,b)
 if isinstance(b,dict):
  assert a.keys()==b.keys(),(a,b)
  for k in b:strict(a[k],b[k])
 elif isinstance(b,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):strict(x,y)
 else:assert a==b,(a,b)
def bundle():
 inputs={};data={};steps=[];lines=[];outs={};expected={}
 def inp(key,kind,value):inputs[key]=kind;data[key]=value;return "inputs."+key
 def add(id,op,bindings,value):
  steps.append(dict(id=id,use=op+"@1.0.0",**{"with":{k:dict(ref=v) if isinstance(v,str) and (v.startswith("steps.") or v.startswith("inputs.")) else dict(value=v) for k,v in bindings.items()}}))
  def arg(v):return "$"+v if isinstance(v,str) and (v.startswith("steps.") or v.startswith("inputs.")) else json.dumps(v,ensure_ascii=False)
  lines.append("let "+id+" = "+op+"@1.0.0("+", ".join(k+" = "+arg(v) for k,v in bindings.items())+");")
  outs[id]=dict(ref="steps."+id);expected[id]=value
 ev=inp("events","records",events);lateness=inp("lateness","int64",3)
 add("windows",ops[0],dict(events=ev,origin=inp("origin","int64",0),width=inp("window_width","int64",10),allowed_lateness=lateness),windows(**sample[0]))
 add("sessions",ops[1],dict(events=ev,gap=inp("gap","int64",5),allowed_lateness=lateness),sessions(**sample[1]))
 sr=inp("slo_rows","records",slo_rows);et=inp("evaluations","array",evals);an=inp("allowed_num","int64",1);ad=inp("allowed_den","int64",20)
 add("burn",ops[2],dict(rows=sr,evaluations=et,width=inp("burn_width","int64",5),allowed_num=an,allowed_den=ad),burn(**sample[2]))
 add("multi_burn",ops[3],dict(rows=sr,evaluations=et,rules=inp("rules","records",rules),allowed_num=an,allowed_den=ad),multi(**sample[3]))
 add("top",ops[4],dict(rows=inp("categories","records",cats),evaluations=et,width=inp("top_width","int64",12),k=inp("top_k","int64",2)),top(**sample[4]))
 raw_a=inp("counts_a","records",a);raw_b=inp("counts_b","records",b);w=inp("cm_width","int64",4);d=inp("cm_depth","int64",3);seed=inp("cm_seed","string","saved-seed")
 add("cm_a",ops[5],dict(rows=raw_a,width=w,depth=d,seed=seed),ca)
 add("cm_b",ops[5],dict(rows=raw_b,width=w,depth=d,seed=seed),cb)
 add("cm_merge",ops[6],dict(left="steps.cm_a",right="steps.cm_b"),cm_merge(ca,cb))
 add("cm_query",ops[7],dict(sketch="steps.cm_merge",keys=inp("query_keys","array",sample[7]["keys"])),cm_query(**sample[7]))
 cap=inp("mg_capacity","int64",2);add("mg_a",ops[8],dict(rows=raw_a,capacity=cap),ma);add("mg_b",ops[8],dict(rows=raw_b,capacity=cap),mb)
 add("mg_merge",ops[9],dict(left="steps.mg_a",right="steps.mg_b"),mg_merge(ma,mb))
 text="loom 1;\nformula stream_observability56;\n"+"".join(f"input {k}: {v};\n" for k,v in inputs.items())+"\n".join(lines)+"\n"+"\n".join(f"output {k} = $steps.{k};\n" for k in outs)+"\n"
 return dict(schema=1,name="stream_observability56",inputs=inputs,steps=steps,outputs=outs),text,data,expected
def main():
 cli=Path(sys.argv[1]).resolve(strict=True);rng=random.Random(562038);count=refused=0
 with tempfile.TemporaryDirectory() as td:
  directory=Path(td);formula_json=directory/"f.json";formula_text=directory/"f.loom";input_path=directory/"input.json"
  def run(i,inp,reject=False,expected=None):
   nonlocal count,refused
   op=ops[i]+"@1.0.0";ps=ports[i]
   formula_json.write_text(json.dumps(dict(schema=1,name="probe",inputs=ps,steps=[dict(id="r",use=op,**{"with":{k:dict(ref="inputs."+k) for k in ps}})],outputs=dict(report=dict(ref="steps.r")))))
   formula_text.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ps.items())+"let r = "+op+"("+",".join(k+"=$inputs."+k for k in ps)+");\noutput report=$steps.r;\n")
   input_path.write_text(json.dumps(inp,ensure_ascii=False))
   rs=[subprocess.run([cli,cmd,fpath,"--input",input_path],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for cmd,fpath in (("run",formula_json),("run-text",formula_text))]
   if reject:
    assert all(r.returncode==1 and not r.stdout.strip() for r in rs),(i,inp,[(r.returncode,r.stderr,r.stdout) for r in rs]);refused+=1;return
   assert all(r.returncode==0 and not r.stderr for r in rs),(i,inp,[r.stderr for r in rs]);assert rs[0].stdout==rs[1].stdout
   got=json.loads(rs[0].stdout)["report"];strict(got,oracles[i](**inp) if expected is None else expected);count+=1;return got
  for i,s in enumerate(sample):run(i,s)
  for trial in range(12):
   ev=[];wm=-8
   for j in range(10):
    if rng.randrange(4)==0:wm+=rng.randrange(0,7);ev.append(water(wm))
    else:ev.append(event(rng.choice(["a","b"]),rng.randrange(-8,15),rng.randrange(-7,8)))
   run(0,dict(events=ev,origin=rng.randrange(-3,4),width=rng.randrange(1,6),allowed_lateness=rng.randrange(0,6)))
   run(1,dict(events=ev,gap=rng.randrange(0,5),allowed_lateness=rng.randrange(0,6)))
   sr=[slo(rng.randrange(-8,15),t:=rng.randrange(0,8),rng.randrange(t+1)) for _ in range(8)];et=[rng.randrange(-8,15) for _ in range(5)]
   run(2,dict(rows=sr,evaluations=et,width=rng.randrange(1,8),allowed_num=1,allowed_den=rng.randrange(1,5)))
   run(3,dict(rows=sr,evaluations=et,rules=[rule("x",2,5,1,1,1),rule("y",3,8,3,2,5)],allowed_num=1,allowed_den=3))
   rows=[cat(rng.randrange(-8,15),rng.choice(["a","b","é","~"]),rng.randrange(1,5)) for _ in range(8)]
   run(4,dict(rows=rows,evaluations=et,width=5,k=2))
   ra=[f(rng.choice(["a","b","c","é"]),rng.randrange(1,5)) for _ in range(5)];rb=[f(rng.choice(["a","b","c","é"]),rng.randrange(1,5)) for _ in range(5)]
   w,d,seed=rng.randrange(2,7),rng.randrange(1,4),"s"+str(trial)
   sa=run(5,dict(rows=ra,width=w,depth=d,seed=seed));sb=run(5,dict(rows=rb,width=w,depth=d,seed=seed))
   cm=run(6,dict(left=sa,right=sb));strict(cm,cm_build(ra+rb,w,d,seed))
   run(7,dict(sketch=cm,keys=["a","b","c","é","unseen","a"]))
   k=rng.randrange(1,4);sa=run(8,dict(rows=ra,capacity=k));sb=run(8,dict(rows=rb,capacity=k))
   mg=run(9,dict(left=sa,right=sb));verify_counts(ra+rb,cm,mg)
  # Chain a third shard through the same binary merge contract; exact CM
  # equals a direct whole-stream sketch, MG retains honest count bounds.
  third=[f("timeouts",9),f("new",2)]
  c=run(5,dict(rows=third,width=4,depth=3,seed="saved-seed"))
  combined=run(6,dict(left=cm_merge(ca,cb),right=c));strict(combined,cm_build(a+b+third,4,3,"saved-seed"))
  m=run(8,dict(rows=third,capacity=2));merged=run(9,dict(left=mg_merge(ma,mb),right=m));verify_counts(a+b+third,combined,merged)
  # Widen signed boundaries and weighted counts beyond int64.
  lo,hi=-(2**63),2**63-1
  extreme=[event("x",lo,lo),event("x",hi,hi),water(hi)]
  run(0,dict(events=extreme,origin=hi,width=hi,allowed_lateness=hi));run(1,dict(events=extreme,gap=hi,allowed_lateness=hi))
  run(2,dict(rows=[slo(lo,hi,hi),slo(lo,hi,0)],evaluations=[lo,hi],width=1,allowed_num=1,allowed_den=2))
  run(3,dict(rows=[slo(lo,hi,hi),slo(lo,hi,0)],evaluations=[lo],rules=[rule("x",1,hi,1,1,hi)],allowed_num=1,allowed_den=2))
  run(4,dict(rows=[cat(lo,"x",hi),cat(lo,"x",hi)],evaluations=[lo],width=1,k=1))
  big=[f("x",hi),f("x",hi)];run(5,dict(rows=big,width=2,depth=2,seed="s"))
  expected=dict(capacity=1,total=str(2*hi),decrements="0",counters=[dict(key="x",count=str(2*hi))])
  s=run(8,dict(rows=big,capacity=1),expected=expected);run(9,dict(left=s,right=s),expected=dict(capacity=1,total=str(4*hi),decrements="0",counters=[dict(key="x",count=str(4*hi))]))
  # Exact boundaries: finalized windows/sessions never reopen and widened
  # upper boundaries beyond MaxInt64 remain open without an invented watermark.
  extreme=[event("x",lo,1),water(lo+1),event("x",lo,99),event("x",hi,2),water(hi)]
  result=run(0,dict(events=extreme,origin=lo,width=1,allowed_lateness=0))
  assert [r["state"] for r in result["observations"]]==["on_time","too_late","on_time"] and result["open"][0]["end"]==str(hi+1)
  extreme=[event("x",lo,1),water(lo),event("x",lo,99),event("x",hi,2),water(hi),event("x",hi,99)]
  result=run(1,dict(events=extreme,gap=0,allowed_lateness=0))
  assert [r["state"] for r in result["observations"]]==["on_time","too_late","on_time","too_late"] and [x["session_id"] for x in result["finalized"]]==[0,3] and not result["open"]
  # Full signed minimum-total equality and exact equal rational threshold.
  result=run(3,dict(rows=[slo(lo,hi,hi)],evaluations=[lo],
                    rules=[rule("equal",1,hi,2,1,hi),rule("above",1,hi,3,1,hi)],
                    allowed_num=1,allowed_den=2))
  assert [x["active"] for x in result]==[True,False]
  # Maximum declared 2048 rows × 128 evaluations × 8 rules; oracle direct
  # enumeration and native both-form check, not a throughput promise.
  max_rows=[slo(0,1,j%2) for j in range(2048)]
  max_rules=[rule("r"+str(j),1,2,j+1,1,2048) for j in range(8)]
  result=run(3,dict(rows=max_rows,evaluations=[0]*128,rules=max_rules,allowed_num=1,allowed_den=2))
  assert len(result)==1024 and all(x["state"]==("active" if x["rule"]=="r0" else "inactive") for x in result)
  # Explicit finite stream correctness, mass invariant and per-key bounds.
  for code in range(7776):
   x=code;rows=[]
   for j in range(5):
    v=x%6;x//=6;rows.append(f(["a","b","c"][v//2],v%2+1))
   c=cm_build(rows,2,2,"s");m=mg_merge(mg_build(rows[:2],2),mg_build(rows[2:],2));verify_counts(rows,c,m)
   if code in (0,1,13,31,127,255,512,7775):
    run(8,dict(rows=rows,capacity=2));run(9,dict(left=mg_build(rows[:2],2),right=mg_build(rows[2:],2)))
  bad=[
   (0,dict(events=[water(2),water(1)],origin=0,width=1,allowed_lateness=0)),
   (0,dict(events=[],origin=0,width=0,allowed_lateness=0)),(0,dict(events=[event("x",1,2)]*1025,origin=0,width=1,allowed_lateness=0)),
   (1,dict(events=[],gap=-1,allowed_lateness=0)),(1,dict(events=[dict(event("x",1,2),extra=0)],gap=1,allowed_lateness=0)),
   (2,dict(rows=[slo(0,1,2)],evaluations=[0],width=1,allowed_num=1,allowed_den=1)),
   (2,dict(rows=[],evaluations=[0],width=1,allowed_num=0,allowed_den=1)),
   (2,dict(rows=[],evaluations=[0]*129,width=1,allowed_num=1,allowed_den=1)),
   (3,dict(rows=[],evaluations=[],rules=[rule("x",2,1,1,1,1)],allowed_num=1,allowed_den=1)),
   (3,dict(rows=[],evaluations=[],rules=[rule("x",1,2,1,1,1)]*2,allowed_num=1,allowed_den=1)),
   (3,dict(rows=[],evaluations=[],rules=[rule("r"+str(j),1,2,1,1,1) for j in range(9)],allowed_num=1,allowed_den=1)),
   (4,dict(rows=[],evaluations=[],width=1,k=33)),(4,dict(rows=[cat(0,"x",0)],evaluations=[],width=1,k=1)),
   (5,dict(rows=[f("x",-1)],width=2,depth=2,seed="s")),(5,dict(rows=[],width=257,depth=1,seed="s")),
   (6,dict(left={},right={})),(6,dict(left=ca,right=dict(cb,seed="changed"))),
   (7,dict(sketch=dict(ca,total="0"),keys=["x"])),(7,dict(sketch=dict(ca,total="00"),keys=[])),
   (8,dict(rows=[],capacity=129)),(8,dict(rows=[f("x",0)],capacity=2)),
   (9,dict(left={},right={})),(9,dict(left=dict(ma,total="0"),right=mb)),(9,dict(left=ma,right=dict(mb,capacity=1))),
   (9,dict(left=dict(capacity=2,total="2",decrements="1",counters=[]),right=mb)),
  ]
  for i,s in bad:run(i,s,True)
  here=Path(__file__).parent;jj,tt,dd,ee=bundle()
  strict(json.loads((here/"formula.json").read_text()),jj);assert (here/"formula.loom").read_text()==tt
  strict(json.loads((here/"input.json").read_text()),dd);strict(json.loads((here/"expected.json").read_text()),ee)
  rs=[subprocess.run([cli,cmd,here/fpath,"--input",here/"input.json"],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for cmd,fpath in (("run","formula.json"),("run-text","formula.loom"))]
  assert all(r.returncode==0 and not r.stderr for r in rs) and rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout),ee)
 print(f"{count} positive oracle cases, {refused} whole refusals, both DSL; 7776 exhaustive small sketch bound cases; composed 12-step observability lab")
if __name__=="__main__":main()
