"""Independent finite utility/accounting references. No real tariffs or devices."""
from pathlib import Path
from fractions import Fraction as F
from itertools import product
import argparse,json,random,subprocess,tempfile
HERE=Path(__file__).resolve().parent
OPS=[
("register","meter.audit_register_deltas_int",dict(readings="records",modulus="int64")),
("bill","energy.bill_piecewise_usage_int",dict(usage="records",rates="records")),
("tier","energy.progressive_tier_charge_int",dict(usage="int64",fixed="int64",tiers="records")),
("compare","energy.compare_progressive_tariff_regions_int",dict(left="object",right="object",maximum_usage="int64")),
("peak","energy.continuous_rolling_peak_int",dict(rates="records",window="int64")),
("coincident","energy.coincident_channel_peak_int",dict(intervals="records")),
("duration","energy.duration_weighted_load_curve_int",dict(intervals="records")),
("storage","energy.replay_lossy_storage_int",dict(initial="int64",capacity="int64",steps="records",charge_efficiency="object",discharge_efficiency="object",retention="object")),
("degree","energy.degree_time_linear_knots_int",dict(knots="records",threshold="int64")),
("curtail","energy.minimum_continuous_curtailment_peak_int",dict(intervals="records",remaining_energy="int64")),
("net","energy.net_contiguous_import_export_int",dict(imports="records",exports="records")),
]
def fraction(x):return F(x["numerator"],x["denominator"])
def ratio(n,d):return dict(numerator=n,denominator=d)
def segments(a):return list(zip(a,a[1:]))
def integral(rows,a,b,key="rate"):return sum(max(0,min(b,r["end"])-max(a,r["start"]))*r[key] for r in rows)
def tariff(t,x):
 # Independent marginal-charge hinge representation.
 tiers=t["tiers"];return F(t["fixed"])+x*tiers[0]["price"]+sum(max(F(0),x-F(a["limit"]))*(b["price"]-a["price"]) for a,b in segments(tiers))
def reference(k,x):
 if k=="register":
  out=[];total=0;unknown=0
  for a,b in segments(x["readings"]):
   known=not b["break_before"];d=b["reading"]-a["reading"]+x["modulus"]*b["wraps"] if known else None
   if known:total+=d
   else:unknown+=1
   out.append(dict(start=a["tick"],end=b["tick"],delta=str(d) if known else None,known=known))
  return dict(intervals=out,known_total=str(total),unknown_count=unknown)
 if k=="bill":
  out=[];total=F(0)
  for i,a in enumerate(x["usage"]):
   covered=0
   for j,b in enumerate(x["rates"]):
    l,h=max(a["start"],b["start"]),min(a["end"],b["end"])
    if l>=h:continue
    covered+=h-l;part=F(a["amount"]*(h-l),a["end"]-a["start"]);charge=part*b["price"];total+=charge
    out.append(dict(usage_ordinal=i,rate_ordinal=j,start=l,end=h,amount=str(part),charge=str(charge)))
   assert covered==a["end"]-a["start"]
  return dict(segments=out,total_amount=str(sum(a["amount"] for a in x["usage"])),total_charge=str(total))
 if k=="tier":
  a=x["usage"];prev=0;out=[]
  for i,t in enumerate(x["tiers"]):
   end=a if t["limit"] is None else min(a,t["limit"]);n=max(0,end-prev);out.append(dict(ordinal=i,amount=n,charge=str(n*t["price"])))
   if t["limit"] is not None:prev=t["limit"]
  return dict(tiers=out,fixed=x["fixed"],total_charge=str(tariff(x,F(a))))
 if k=="compare":
  a,b=x["left"],x["right"];H=x["maximum_usage"];knots=sorted({F(0),F(H)}|{F(v["limit"]) for t in (a,b) for v in t["tiers"] if v["limit"] is not None and v["limit"]<H})
  D=lambda z:tariff(a,z)-tariff(b,z)
  def winner(z):return "left" if D(z)<0 else "right" if D(z)>0 else "equal"
  points=set(knots)
  for l,h in segments(knots):
   slope=(D(h)-D(l))/(h-l)
   if slope:
    z=l-D(l)/slope
    if l<z<h:points.add(z)
  P=sorted(points)
  return dict(boundaries=[dict(usage=str(z),winner=winner(z)) for z in P],regions=[dict(start=str(l),end=str(h),interior_winner=winner((l+h)/2)) for l,h in segments(P)])
 if k=="peak":
  r=x["rates"];w=x["window"];l,h=r[0]["start"],r[-1]["end"]-w
  # Independent brute every integer start for tiny fixtures; linear pieces have integer endpoints.
  if h-l<=2000:starts=range(l,h+1)
  else:starts=sorted({l,h}|{t for z in r for k in ("start","end") for t in (z[k],z[k]-w) if l<=t<=h})
  v,neg=max((integral(r,t,t+w),-t) for t in starts)
  return dict(start=-neg,end=-neg+w,energy=str(v),average_rate=str(F(v,w)))
 if k=="coincident":
  r=x["intervals"];loads=list(zip(*(v["loads"] for v in r)));peak=max(sum(v["loads"]) for v in r);at=next(i for i,v in enumerate(r) if sum(v["loads"])==peak);peaks=[max(v) for v in loads];den=sum(peaks)
  return dict(aggregate_peak=str(peak),peak_ordinal=at,channels=[dict(ordinal=i,individual_peak=peaks[i],at_coincident_peak=v[at],energy=str(sum(z["duration"]*j for z,j in zip(r,v)))) for i,v in enumerate(loads)],coincidence_factor=str(F(peak,den)) if den else None)
 if k=="duration":
  r=x["intervals"];rates=sorted({v["rate"] for v in r},reverse=True);tot=sum(v["duration"] for v in r);energy=sum(v["duration"]*v["rate"] for v in r)
  return dict(curve=[dict(rate=k,duration=str(sum(v["duration"] for v in r if v["rate"]==k)),cumulative_duration=str(sum(v["duration"] for v in r if v["rate"]>=k))) for k in rates],total_energy=str(energy),total_duration=str(tot),mean_rate=str(F(energy,tot)),load_factor=str(F(energy,tot*rates[0])) if rates[0] else None)
 if k=="storage":
  s=F(x["initial"]);ret=fraction(x["retention"]);ce=fraction(x["charge_efficiency"]);de=fraction(x["discharge_efficiency"]);out=[]
  for i,v in enumerate(x["steps"]):
   n=ret*s+ce*v["charge"]-v["discharge"]/de;standing=s*(1-ret);loss=s+v["charge"]-v["discharge"]-standing-n
   assert 0<=n<=x["capacity"];out.append(dict(ordinal=i,stored_before=str(s),standing_loss=str(standing),conversion_loss=str(loss),stored_after=str(n)));s=n
  return dict(steps=out,final_stored=str(s))
 if k=="degree":
  out=[];H=C=F(0);q=x["threshold"]
  for a,b in segments(x["knots"]):
   l,r=F(a["temperature"]-q),F(b["temperature"]-q);dur=b["tick"]-a["tick"];points=[F(0),F(1)]
   if l*r<0:points.insert(1,-l/(r-l))
   h=c=F(0)
   for s,t in segments(points):
    mean=(l+(r-l)*s+l+(r-l)*t)/2;v=mean*(t-s)*dur
    if v>=0:c+=v
    else:h-=v
   H+=h;C+=c;out.append(dict(start=a["tick"],end=b["tick"],heating_degree_time=str(h),cooling_degree_time=str(c)))
  return dict(segments=out,heating_degree_time=str(H),cooling_degree_time=str(C))
 if k=="curtail":
  r=x["intervals"];target=x["remaining_energy"];rates=sorted({0}|{v["rate"] for v in r});A=lambda h:sum(v["duration"]*min(h,v["rate"]) for v in r)
  total=A(rates[-1]);level=F(0)
  if target:
   for a,b in segments(rates):
    if A(a)<=target<=A(b):level=F(a)+F(target-A(a),A(b)-A(a))*(b-a);break
  return dict(minimum_peak=str(level),intervals=[dict(retained_rate=str(min(level,F(v["rate"]))),retained_energy=str(v["duration"]*min(level,F(v["rate"])))) for v in r],removed_energy=str(total-target))
 if k=="net":
  a,b=x["imports"],x["exports"];knots=sorted({v[k] for v in a+b for k in ("start","end")});out=[]
  for l,h in segments(knots):
   i,e=integral(a,l,h),integral(b,l,h);out.append(dict(start=l,end=h,gross_import=str(i),gross_export=str(e),net_import=str(max(0,i-e)),net_export=str(max(0,e-i))))
  values={k:str(sum(int(r[k]) for r in out)) for k in ("gross_import","gross_export","net_import","net_export")}
  return dict(segments=out,**values,offset_energy=str(int(values["gross_import"])-int(values["net_import"])))
 raise AssertionError(k)
def rr(a,b,c,k="rate"):return {"start":a,"end":b,k:c}
def reading(t,v,w=0,cut=False):return dict(tick=t,reading=v,wraps=w,break_before=cut)
def dur(d,r):return dict(duration=d,rate=r)
def tier(l,p):return dict(limit=l,price=p)
LEFT=dict(fixed=2,tiers=[tier(5,3),tier(None,1)])
RIGHT=dict(fixed=7,tiers=[tier(8,1),tier(None,3)])
FIX={
 "register":dict(modulus=100,readings=[reading(-3,98),reading(0,2,1),reading(5,20,0),reading(7,3,0,True),reading(10,7,0)]),
 "bill":dict(usage=[rr(0,5,7,"amount"),rr(6,8,4,"amount")],rates=[rr(0,2,3,"price"),rr(2,7,-1,"price"),rr(7,8,5,"price")]),
 "tier":dict(usage=12,**LEFT),
 "compare":dict(left=LEFT,right=RIGHT,maximum_usage=12),
 "peak":dict(rates=[rr(0,3,2),rr(3,6,7),rr(6,10,1)],window=4),
 "coincident":dict(intervals=[dict(duration=3,loads=[4,1,2]),dict(duration=1,loads=[1,6,1]),dict(duration=2,loads=[0,5,6])]),
 "duration":dict(intervals=[dur(3,2),dur(3,7),dur(4,1),dur(5,7)]),
 "storage":dict(initial=10,capacity=20,steps=[dict(charge=3,discharge=0),dict(charge=0,discharge=2),dict(charge=0,discharge=0)],charge_efficiency=ratio(3,4),discharge_efficiency=ratio(4,5),retention=ratio(9,10)),
 "degree":dict(knots=[dict(tick=0,temperature=-3),dict(tick=4,temperature=5),dict(tick=9,temperature=1)],threshold=2),
 "curtail":dict(intervals=[dur(3,2),dur(3,7),dur(4,1),dur(5,7)],remaining_energy=20),
 "net":dict(imports=[rr(0,3,6),rr(3,7,1)],exports=[rr(0,2,2),rr(2,4,4),rr(4,7,3)]),
}
def bundle():
 ins={};data={};steps=[];outputs={};code=["loom 1;","formula energy_lab;"]
 for k,op,ports in OPS:
  for p,t in ports.items():
   if k=="tier" and p=="usage":continue
   ins[k+"_"+p]=t;data[k+"_"+p]=FIX[k][p];code.append(f"input {k}_{p}: {t};")
  if k=="tier":
   # Actual transparent extraction and conversion: known meter total is decimal string.
   steps.append({"id":"meter_total_text","use":"object.get_string@1.0.0","with":{"object":{"ref":"steps.register"},"field":{"value":"known_total"}}})
   steps.append({"id":"meter_total","use":"integer.parse_decimal@1.0.0","with":{"text":{"ref":"steps.meter_total_text"}}})
  args={p:{"ref":"steps.meter_total" if k=="tier" and p=="usage" else "inputs."+k+"_"+p} for p in ports}
  steps.append({"id":k,"use":op+"@1.0.0","with":args});outputs[k]={"ref":"steps."+k}
 for s in steps:
  args=", ".join(k+" = "+("$"+v["ref"] if "ref" in v else json.dumps(v["value"])) for k,v in s["with"].items())
  code.append(f"let {s['id']} = {s['use']}({args});")
 for k,v in outputs.items():code.append(f"output {k} = ${v['ref']};")
 expected={k:reference(k,FIX[k]) for k,_,_ in OPS}
 # Explicit known subtotal is not a full invoice across an unknown break.
 expected["tier"]=reference("tier",dict(FIX["tier"],usage=int(expected["register"]["known_total"])))
 return dict(schema=1,name="energy_lab",inputs=ins,steps=steps,outputs=outputs),"\n".join(code)+"\n",data,expected
def cases():
 for k,_,_ in OPS:yield k,FIX[k]
 rng=random.Random(9101)
 for _ in range(12):
  values=[rng.randrange(100) for _ in range(4)]
  yield "register",dict(modulus=100,readings=[reading(i,v,int(i>0 and v<values[i-1])) for i,v in enumerate(values)])
  yield "bill",dict(usage=[rr(0,4,rng.randint(0,9),"amount")],rates=[rr(0,2,rng.randint(-4,5),"price"),rr(2,4,rng.randint(-4,5),"price")])
  def tariff_random():return dict(fixed=rng.randint(-4,8),tiers=[tier(3,rng.randint(-2,5)),tier(7,rng.randint(-2,5)),tier(None,rng.randint(-2,5))])
  a,b=tariff_random(),tariff_random();yield "tier",dict(usage=rng.randint(0,10),**a);yield "compare",dict(left=a,right=b,maximum_usage=rng.randint(0,12))
  r=[rr(0,3,rng.randint(0,9)),rr(3,5,rng.randint(0,9)),rr(5,8,rng.randint(0,9))];yield "peak",dict(rates=r,window=rng.randint(1,8))
  yield "coincident",dict(intervals=[dict(duration=rng.randint(1,4),loads=[rng.randint(0,5) for _ in range(3)]) for _ in range(4)])
  durrows=[dur(rng.randint(1,5),rng.randint(0,8)) for _ in range(5)];yield "duration",dict(intervals=durrows)
  yield "storage",dict(initial=10,capacity=30,steps=[dict(charge=rng.randint(0,3),discharge=0),dict(charge=0,discharge=1)],charge_efficiency=ratio(2,3),discharge_efficiency=ratio(3,4),retention=ratio(9,10))
  yield "degree",dict(knots=[dict(tick=i*2,temperature=rng.randint(-5,8)) for i in range(4)],threshold=rng.randint(-2,4))
  yield "curtail",dict(intervals=durrows,remaining_energy=rng.randint(0,sum(v["duration"]*v["rate"] for v in durrows)))
  yield "net",dict(imports=r,exports=[rr(0,2,rng.randint(0,9)),rr(2,8,rng.randint(0,9))])
 yield "register",dict(modulus=2**63-1,readings=[reading(-(2**63),2**63-2),reading(2**63-1,0,3)])
 yield "peak",dict(rates=[rr(-(2**63),2**63-1,2**63-1)],window=2**63-1)
 yield "duration",dict(intervals=[dur(2**63-1,2**63-1),dur(2**63-1,2**63-1)])
 yield "degree",dict(knots=[dict(tick=-(2**63),temperature=-(2**63)),dict(tick=2**63-1,temperature=2**63-1)],threshold=0)
def strict(a,b):
 assert type(a) is type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:strict(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):strict(x,y)
 else:assert a==b,(a,b)
def main():
 ap=argparse.ArgumentParser();ap.add_argument("--oracle-only",action="store_true");ap.add_argument("--binary",type=Path);ap.add_argument("--write-fixture",action="store_true");args=ap.parse_args()
 d,code,data,expected=bundle()
 if args.write_fixture:
  for n,v in (("formula.json",d),("input.json",data),("expected.json",expected)):(HERE/n).write_text(json.dumps(v,indent=2)+"\n")
  (HERE/"formula.loom").write_text(code);return
 assert args.oracle_only!=bool(args.binary);strict(json.loads((HERE/"formula.json").read_text()),d);strict(json.loads((HERE/"input.json").read_text()),data);strict(json.loads((HERE/"expected.json").read_text()),expected);assert (HERE/"formula.loom").read_text()==code
 checks=list(cases())
 for k,x in checks:
  y=reference(k,x)
  if k=="curtail":assert sum(F(v["retained_energy"]) for v in y["intervals"])==x["remaining_energy"]
  if k=="net":assert int(y["gross_import"])-int(y["net_import"])==int(y["gross_export"])-int(y["net_export"])
  if k=="storage":assert F(y["final_stored"])>=0
  if k=="bill":assert sum(F(v["amount"]) for v in y["segments"])==int(y["total_amount"])
 if args.oracle_only:print(f"PASS independent utility fixture and {len(checks)} case oracles; native not executed");return
 binary=str(args.binary.resolve(strict=True));spec={k:(op,ports) for k,op,ports in OPS}
 def case(k):
  op,ports=spec[k];f={"schema":1,"name":"utility_case","inputs":ports,"steps":[{"id":"r","use":op+"@1.0.0","with":{p:{"ref":"inputs."+p} for p in ports}}],"outputs":{"result":{"ref":"steps.r"}}}
  s="loom 1;\nformula utility_case;\n"+"".join(f"input {p}: {t};\n" for p,t in ports.items())+f"let r = {op}@1.0.0("+", ".join(f"{p} = $inputs.{p}" for p in ports)+");\noutput result = $steps.r;\n";return f,s
 bad=[
 ("register",dict(modulus=10,readings=[reading(0,9),reading(1,1)])),
 ("bill",dict(usage=[rr(0,4,1,"amount")],rates=[rr(0,2,1,"price")])),
 ("tier",dict(usage=2,fixed=0,tiers=[tier(2,1)])),
 ("compare",dict(left=LEFT,right=RIGHT,maximum_usage=-1)),
 ("peak",dict(rates=[rr(0,1,2)],window=2)),
 ("coincident",dict(intervals=[dict(duration=1,loads=[1]),dict(duration=1,loads=[1,2])])),
 ("duration",dict(intervals=[dur(0,1)])),
 ("storage",dict(initial=0,capacity=1,steps=[dict(charge=0,discharge=1)],charge_efficiency=ratio(1,1),discharge_efficiency=ratio(1,1),retention=ratio(1,1))),
 ("degree",dict(knots=[dict(tick=1,temperature=1),dict(tick=1,temperature=2)],threshold=0)),
 ("curtail",dict(intervals=[dur(1,1)],remaining_energy=2)),
 ("net",dict(imports=[rr(0,1,1)],exports=[rr(0,2,1)])),
 ]
 def execute(root,d,code,x,want,refuse=False):
  p=root/"formula.json";p.write_text(json.dumps(d));l=root/"formula.loom";l.write_text(code);i=root/"input.json";i.write_text(json.dumps(x))
  out=[subprocess.run([binary,cmd,str(f),"--input",str(i)],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for cmd,f in (("run",p),("run-text",l))]
  if refuse:assert all(r.returncode==1 and not r.stdout.strip() for r in out);return
  assert all(r.returncode==0 and not r.stderr for r in out),[(r.returncode,r.stderr) for r in out];assert out[0].stdout==out[1].stdout;strict(json.loads(out[0].stdout),want)
 with tempfile.TemporaryDirectory() as tmp:
  root=Path(tmp);execute(root,d,code,data,expected)
  for k,x in checks:p,s=case(k);execute(root,p,s,x,{"result":reference(k,x)})
  for k,x in bad:p,s=case(k);execute(root,p,s,x,None,True)
 print(f"PASS exact {len(d['steps'])}-step lab and {len(checks)} dual-DSL positives, {len(bad)} whole refusals")
if __name__=="__main__":main()
