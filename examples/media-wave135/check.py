"""Independent finite silent timeline metadata reference; no audio/video generation."""
import itertools,json,sys,tempfile,subprocess,random
from fractions import Fraction as F
from pathlib import Path
P=Path(__file__).parent
OPS=[
("decode","media.decode_supported_smpte_timecode",dict(profile="string",timecode="string"),"m135TCDecode"),
("encode","media.encode_supported_smpte_timecode",dict(profile="string",frame="int64"),"m135TCEncode"),
("rescale","media.rescale_cumulative_frame_durations_int",dict(durations="array",numerator="int64",denominator="int64"),"m135Rescale"),
("project","media.project_source_cue_intervals_through_edits_int",dict(edits="records",cues="records"),"m135Project"),
("compose","media.compose_affine_edit_lists_int",dict(first="records",second="records",intermediate_id="string"),"m135Compose"),
("transitions","media.minimum_loss_adjacent_transition_overlaps_int",dict(durations="array",protected="array",targets="array",weights="array"),"m135Transitions"),
("caption","media.minimum_cost_timed_caption_line_segmentation_int",dict(tokens="records",line_width="int64",max_lines="int64",min_duration="int64",max_duration="int64",ticks_per_second="int64",max_chars_per_second="int64",cue_cost="int64"),"m135Caption"),
("retime","media.minimum_weighted_cue_retiming_int",dict(cues="records",min_gap="int64"),"m135Retime"),
("packet","media.audit_saved_packet_reorder_evidence_int",dict(packets="records"),"m135Packet"),
("seek","media.minimum_gop_seek_decode_cache_plan_int",dict(frame_count="int64",keyframes="array",requests="array",cache_capacity="int64"),"m135Seek"),
("cadence","media.sample_declared_rational_frame_cadence_int",dict(boundaries="array",origin="int64",step_numerator="int64",step_denominator="int64",count="int64"),"m135Cadence")]
def exact(a,b):
 assert type(a) is type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys(),(a,b)
  for k in a:exact(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b),(a,b)
  for x,y in zip(a,b):exact(x,y)
 else:assert a==b,(a,b)
def profile(s):return (30,2) if s=="29.97df" else (60,4) if s=="59.94df" else (int(s),0)
def decode(d):
 f,k=profile(d["profile"]);h,m,s,n=map(int,d["timecode"].replace(";",":").split(":"));mins=h*60+m
 # Count each valid prior minute and label offsets.
 x=sum(f*60-(k if i%10 else 0) for i in range(mins))+s*f+n-(k if mins%10 else 0)
 return dict(frame=x,frames_per_day=86400*f-1296*k)
def encode(d):
 f,k=profile(d["profile"]);x=d["frame"];ten=600*f-9*k;q,x=divmod(x,ten);minute=10*q
 if x<60*f:skip=0
 else:
  x-=60*f;j,x=divmod(x,60*f-k);minute+=1+j;skip=k
 x+=skip;s,n=divmod(x,f);h,m=divmod(minute,60);sep=";" if k else ":"
 return dict(timecode=f"{h:02d}:{m:02d}:{s:02d}{sep}{n:02d}",frames_per_day=86400*f-1296*k)
def rescale(d):
 q=F(d["numerator"],d["denominator"]);s=last=0;rows=[]
 for x in d["durations"]:
  s+=x;t=s*q;r=(t+F(1,2))//1;rows.append(dict(end=r,duration=r-last,rounding_error=str(r-t)));last=r
 return dict(frames=rows,total_source=s,total_target=last)
def mt(e,x):
 l,h=e["source_start"],e["source_end"];a,b=e["destination_start"],e["destination_end"];a,b=(b,a) if e["reverse"] else (a,b)
 return F(h-x,h-l)*a+F(x-l,h-l)*b
def inv(e,x):
 a,b=e["destination_start"],e["destination_end"];l,h=e["source_start"],e["source_end"];l,h=(h,l) if e["reverse"] else (l,h)
 return F(b-x,b-a)*l+F(x-a,b-a)*h
def project(d):
 rows=[];missing=[]
 for i,x in enumerate(d["cues"]):
  r=[]
  for j,e in enumerate(d["edits"]):
   l,h=max(x["start"],e["source_start"]),min(x["end"],e["source_end"])
   if x["source"]==e["source"] and l<h:
    a,b=sorted((mt(e,l),mt(e,h)));r.append(dict(cue=i,edit=j,source_start=l,source_end=h,destination_start=str(a),destination_end=str(b),reverse=e["reverse"]))
  if not r:missing.append(i)
  rows+=r
 return dict(fragments=rows,unmapped_cues=missing)
def compose(d):
 rows=[];gaps=[]
 for j,y in enumerate(d["second"]):
  l,h=y["source_start"],y["source_end"];ts={l,h}
  for i,x in enumerate(d["first"]):
   a,b=max(l,x["destination_start"]),min(h,x["destination_end"])
   if a>=b:continue
   ts.update((a,b));s,t=sorted((inv(x,a),inv(x,b)));u,v=sorted((mt(y,a),mt(y,b)));rows.append(dict(first_edit=i,second_edit=j,source=x["source"],source_start=str(s),source_end=str(t),destination_start=str(u),destination_end=str(v),reverse=x["reverse"]!=y["reverse"]))
  ts=sorted(ts);z=[]
  for a,b in zip(ts,ts[1:]):
   if not any(x["destination_start"]<=a and b<=x["destination_end"] for x in d["first"]):
    if z and z[-1][1]==a:z[-1]=(z[-1][0],b)
    else:z.append((a,b))
  for a,b in z:
   u,v=sorted((mt(y,a),mt(y,b)));gaps.append(dict(second_edit=j,intermediate_start=a,intermediate_end=b,destination_start=str(u),destination_end=str(v)))
 return dict(fragments=rows,unmapped_fragments=gaps)
def transitions(d):
 dur=d["durations"];avail=[a-b for a,b in zip(dur,d["protected"])];n=len(dur)
 opts=[]
 for a in itertools.product(*(range(min(avail[i],avail[i+1])+1) for i in range(n-1))):
  z=(0,)+a+(0,)
  if any(z[i]+z[i+1]>v for i,v in enumerate(avail)):continue
  opts.append((sum(w*abs(x-y) for w,x,y in zip(d["weights"],a,d["targets"])),a))
 co,a=min(opts);starts=[0]
 for i,x in enumerate(a):starts.append(starts[-1]+dur[i]-x)
 return dict(loss=co,overlaps=list(a),starts=starts,duration=starts[-1]+dur[-1])
def caption(d):
 t=d["tokens"];n=len(t);W=d["line_width"];L=d["max_lines"]
 def cues(i):
  if i==n:yield 0,[];return
  for j in range(i+1,n+1):
   dur=t[j-1]["end"]-t[i]["start"];chars=sum(x["length"] for x in t[i:j])+j-i-1
   if not d["min_duration"]<=dur<=d["max_duration"] or chars*d["ticks_per_second"]>d["max_chars_per_second"]*dur:continue
   opts=[]
   for k in range(min(L,j-i)):
    for br in itertools.combinations(range(i+1,j),k):
     b=[i,*br,j];ls=[sum(x["length"] for x in t[s:f])+f-s-1 for s,f in zip(b,b[1:])]
     if max(ls)<=W:opts.append((sum((W-x)**2 for x in ls),tuple(b[1:])))
   if not opts:continue
   cost,br=min(opts)
   for co,tail in cues(j):yield co+d["cue_cost"]+cost,[dict(token_start=i,token_end=j,start=t[i]["start"],end=t[j-1]["end"],line_end_tokens=list(br))]+tail
 a=list(cues(0))
 if not a:return dict(found=False,cost=None,cues=[])
 co,q=min(a,key=lambda a:(a[0],tuple((x["token_end"],x["line_end_tokens"]) for x in a[1])));return dict(found=True,cost=co,cues=q)
def retime(d):
 c=d["cues"];opts=[]
 pairs=[[(s,f) for s in range(r["start_min"],r["start_max"]+1) for f in range(r["end_min"],r["end_max"]+1) if r["min_duration"]<=f-s<=r["max_duration"]] for r in c]
 for a in itertools.product(*pairs):
  if any(s<f+d["min_gap"] for (_,f),(s,_) in zip(a,a[1:])):continue
  opts.append((sum(r["weight"]*(abs(s-r["start_anchor"])+abs(f-r["end_anchor"])) for r,(s,f) in zip(c,a)),a))
 if not opts:return dict(found=False,cost=None,cues=[])
 co,a=min(opts);return dict(found=True,cost=co,cues=[dict(start=s,end=f) for s,f in a])
def packet(d):
 ps=d["packets"];o=sorted(range(len(ps)),key=lambda i:(ps[i]["pts"],i));gaps=[];over=[];seen=[]
 for i in o:
  p=ps[i];a,b=p["pts"],p["pts"]+p["duration"]
  if seen:
   end=max(s[1] for s in seen)
   if a>end:gaps.append(dict(start=end,end=a))
   elif a<end:over.append(dict(packet=i,start=a,end=min(b,end)))
  seen.append((a,b))
 after=[]
 for i in range(len(ps)):
  emitted=0
  for j in o:
   if j>i:break
   emitted+=1
  after.append(i+1-emitted)
 return dict(presentation_order=o,dts_regressions=[i for i in range(1,len(ps)) if ps[i]["dts"]<ps[i-1]["dts"]],nonprior_dependencies=[dict(packet=i,dependency=j) for i,p in enumerate(ps) for j in p["deps"] if j>=i],presentation_gaps=gaps,presentation_overlap_fragments=over,peak_pending_before_emit=max([1]+[a+1 for a in after[:-1]]),peak_pending_after_emit=max(after))
def seek(d):
 r=d["requests"];cap=d["cache_capacity"];k=d["keyframes"]
 # Exhaustively enumerate every allowed restart and retained subset, no memo.
 def plans(i,cache):
  if i==len(r):yield 0,[];return
  t=r[i];key=max(x for x in k if x<=t);starts=sorted({key,*[z+1 for z in cache if key<=z<t],*([-1] if t in cache else [])})
  for s in starts:
   new=cache|(set(range(s,t+1)) if s>=0 else set());co=t-s+1 if s>=0 else 0
   opts=[set(v)|{t} for j in range(min(cap-1,len(new)-1)+1) for v in itertools.combinations(sorted(new-{t}),j)]
   opts.sort(key=lambda a:sum(1<<x for x in a))
   for a in opts:
    for c,p in plans(i+1,a):yield co+c,[dict(request=t,decode_start=s if s>=0 else None,decode_through=t,cache=sorted(a))]+p
 co,v=min(plans(0,set()),key=lambda x:x[0]);return dict(decoded_frames=co,steps=v)
def cadence(d):
 b=d["boundaries"];use=[0]*(len(b)-1);rows=[]
 for i in range(d["count"]):
  t=F(d["origin"])+i*F(d["step_numerator"],d["step_denominator"]);j=next((i for i,(a,z) in enumerate(zip(b,b[1:])) if a<=t<z),None)
  if j is not None:use[j]+=1
  rows.append(dict(target=i,time=str(t),source_frame=j))
 return dict(samples=rows,source_use_counts=use,reused_samples=sum(max(0,x-1) for x in use),unused_source_frames=use.count(0),out_of_range=sum(x["source_frame"] is None for x in rows))
REF=[decode,encode,rescale,project,compose,transitions,caption,retime,packet,seek,cadence]
def edit(src,s,e,d,f,rev=False):return dict(source=src,source_start=s,source_end=e,destination_start=d,destination_end=f,reverse=rev)
def cue(s,e,sl,sh,el,eh,w=1):return dict(start_anchor=s,end_anchor=e,start_min=sl,start_max=sh,end_min=el,end_max=eh,min_duration=1,max_duration=4,weight=w)
def fixture():
 first=[edit("a",0,10,0,6),edit("b",20,30,8,12,True),edit("a",0,4,13,17)]
 second=[edit("middle",2,13,0,11,True),edit("middle",0,4,12,16)]
 return [
 dict(profile="29.97df",timecode="00:01:00;02"),dict(profile="59.94df",frame=35964),
 dict(durations=[3,2,4,3],numerator=2,denominator=3),
 dict(edits=first,cues=[dict(source="a",start=2,end=9),dict(source="b",start=21,end=25),dict(source="c",start=1,end=4)]),
 dict(first=first,second=second,intermediate_id="middle"),
 dict(durations=[6,5,7],protected=[2,2,3],targets=[3,4],weights=[1,2]),
 dict(tokens=[dict(length=x,start=2*i,end=2*i+1) for i,x in enumerate([2,3,1,4])],line_width=6,max_lines=2,min_duration=1,max_duration=8,ticks_per_second=1,max_chars_per_second=4,cue_cost=4),
 dict(cues=[cue(1,3,0,2,2,4),cue(3,5,2,5,4,7,2)],min_gap=1),
 dict(packets=[dict(dts=0,pts=0,duration=2,deps=[]),dict(dts=1,pts=4,duration=2,deps=[0]),dict(dts=2,pts=2,duration=2,deps=[1]),dict(dts=1,pts=7,duration=1,deps=[3])]),
 dict(frame_count=5,keyframes=[0,3],requests=[2,4,1],cache_capacity=2),
 dict(boundaries=[0,2,5,7],origin=-1,step_numerator=3,step_denominator=2,count=7)]
def cases():
 for i,d in enumerate(fixture()):yield i,d
 r=random.Random(135)
 for _ in range(9):
  p=r.choice(["24","25","30","50","60","29.97df","59.94df"]);f,k=profile(p);x=r.randrange(86400*f-1296*k);d=dict(profile=p,frame=x);yield 1,d;yield 0,dict(profile=p,timecode=encode(d)["timecode"])
  yield 2,dict(durations=[r.randrange(2,7) for i in range(4)],numerator=2,denominator=3)
  d=fixture()[3];d["cues"][0]["start"]=r.randrange(5);yield 3,d
  d=fixture()[4];d["second"][0]["reverse"]=bool(r.randrange(2));yield 4,d
  d=fixture()[5];d["targets"]=[r.randrange(5),r.randrange(5)];yield 5,d
  d=fixture()[6];d["cue_cost"]=r.randrange(8);yield 6,d
  d=fixture()[7];d["min_gap"]=r.randrange(3);yield 7,d
  d=fixture()[8];d["packets"][1]["pts"]=r.randrange(6);yield 8,d
  d=fixture()[9];d["requests"]=[r.randrange(5) for i in range(3)];yield 9,d
  d=fixture()[10];d["origin"]=r.randrange(-2,3);yield 10,d
 yield 0,dict(profile="29.97df",timecode="00:10:00;00")
 yield 1,dict(profile="29.97df",frame=2589407)
 yield 1,dict(profile="59.94df",frame=5178815)
 yield 5,dict(durations=[4],protected=[3],targets=[],weights=[])
 yield 9,dict(frame_count=3,keyframes=[0],requests=[2,2,0],cache_capacity=1)
def refusals():
 for i,d in enumerate(fixture()):
  d[next(iter(d))]=False;yield i,d
 yield 0,dict(profile="29.97df",timecode="00:01:00;00")
 yield 0,dict(profile="59.94df",timecode="00:01:00;03")
 yield 0,dict(profile="24",timecode="24:00:00:00")
 yield 1,dict(profile="29.97df",frame=2589408)
 yield 2,dict(durations=[1],numerator=1,denominator=3)
 d=fixture()[3];d["edits"][1]["destination_start"]=5;yield 3,d
 d=fixture()[5];d["protected"][0]=7;yield 5,d
 d=fixture()[9];d["keyframes"]=[1];yield 9,d
 d=fixture()[10];d["boundaries"]=[0,2,2];yield 10,d
 d=fixture()[5];d["durations"][0]=257;yield 5,d
 d=fixture()[9];d["frame_count"]=17;yield 9,d
def examples():
 inputs={};ports={};steps=[];out={};source="loom 1;\nformula media_wave135;\n"
 for (name,op,ps,_),d,f in zip(OPS,fixture(),REF):
  for k,t in ps.items():key=name+"_"+k;inputs[key]=d[k];ports[key]=t;source+=f"input {key}: {t};\n"
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+name+"_"+k) for k in ps}}));out[name]=f(d)
 for name,op,ps,_ in OPS:source+=f"let {name} = {op}@1.0.0("+", ".join(k+"=$inputs."+name+"_"+k for k in ps)+");\n"
 for name,*_ in OPS:source+=f"output {name} = $steps.{name};\n"
 return inputs,dict(schema=1,name="media_wave135",inputs=ports,steps=steps,outputs={name:dict(ref="steps."+name) for name,*_ in OPS}),source,out
def main():
 inputs,formula,source,out=examples()
 if sys.argv[1:]==["--write-fixtures"]:
  for k,v in (("input.json",inputs),("formula.json",formula),("expected.json",out)):(P/k).write_text(json.dumps(v,indent=2)+"\n")
  (P/"formula.loom").write_text(source);return
 exact(inputs,json.loads((P/"input.json").read_text()));exact(formula,json.loads((P/"formula.json").read_text()));exact(out,json.loads((P/"expected.json").read_text()));assert source==(P/"formula.loom").read_text()
 tests=[(i,d,REF[i](d)) for i,d in cases()];assert len(tests)==115
 for p in ("29.97df","59.94df","24","25","50"):
  f,k=profile(p);N=86400*f-1296*k
  for minute in range(1440):
   x=minute*60*f-k*(minute-minute//10)
   for y in (x-1,x,x+1):
    if 0<=y<N:assert decode(dict(profile=p,timecode=encode(dict(profile=p,frame=y))["timecode"]))["frame"]==y
 for cap in (1,2):
  for req in itertools.product(range(3),repeat=3):
   z=seek(dict(frame_count=3,keyframes=[0],requests=list(req),cache_capacity=cap));assert [x["request"] for x in z["steps"]]==list(req)
 print(f"oracle-only {len(tests)} finite positives + full fixture + supported minute-boundary roundtrips +54 exhaustive seek scenarios; native {len(tests)}/{len(list(refusals()))} planned")
 if sys.argv[1:]==["--oracle-only"]:return
 if len(sys.argv)!=2:raise SystemExit("provide exact native binary")
 exe=str(Path(sys.argv[1]).resolve(strict=True))
 def call(*args):return subprocess.run([exe,*map(str,args)],capture_output=True,timeout=60)
 a=call("run-text",P/"formula.loom","--input",P/"input.json");b=call("run",P/"formula.json","--input",P/"input.json")
 assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout;exact(json.loads(a.stdout),out)
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);i=p/"input.json";j=p/"formula.json";l=p/"formula.loom"
  for ix,d,w,bad in [(x,y,z,False) for x,y,z in tests]+[(x,y,None,True) for x,y in refusals()]:
   name,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name="media135_"+name,inputs=ports,steps=[dict(id="result",use=op+"@1.0.0",**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.result")))))
   l.write_text("loom 1; formula media135_"+name+"; "+"".join("input "+k+": "+v+"; " for k,v in ports.items())+"let result = "+op+"@1.0.0("+", ".join(k+"=$inputs."+k for k in ports)+"); output result=$steps.result;\n");i.write_text(json.dumps(d))
   a=call("run-text",l,"--input",i);b=call("run",j,"--input",i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print("native dual DSL PASS")
if __name__=="__main__":main()
