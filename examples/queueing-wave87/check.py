"""Independent finite queueing references; native CLI gate optional."""
from pathlib import Path
from fractions import Fraction as F
from itertools import product
import argparse,copy,json,math,random,subprocess,tempfile
HERE=Path(__file__).resolve().parent
OPS=[
 ("stationary","queue.birth_death_stationary_int",{"birth_rates":"array","death_rates":"array"}),
 ("absorb","queue.birth_death_endpoint_absorption_int",{"birth_rates":"array","death_rates":"array"}),
 ("engset","queue.engset_finite_source_blocking_int",{"sources":"int64","servers":"int64","arrival_rate":"int64","service_rate":"int64"}),
 ("mg1","queue.mg1_pollaczek_khinchin_int",{"service":"records","arrival_numerator":"int64","arrival_denominator":"int64"}),
 ("fcfs","queue.replay_fcfs_patience_int",{"jobs":"records","servers":"int64","waiting_capacity":"int64"}),
 ("ps","queue.replay_processor_sharing_int",{"jobs":"records"}),
 ("envelope","network.empirical_arrival_envelope_int",{"cumulative":"array"}),
 ("conv","network.finite_min_plus_convolution_int",{"left":"array","right":"array"}),
 ("deconv","network.finite_min_plus_deconvolution_int",{"left":"array","right":"array"}),
 ("deviation","network.finite_curve_deviations_int",{"arrival":"array","service":"array"}),
 ("drr","queue.replay_deficit_round_robin_packets_int",{"queues":"array","quanta":"array"}),
]
def wires(xs):return [str(x) for x in xs]
def det(a):
 n=len(a)
 if n==0:return F(1)
 return sum(((-1)**j*a[0][j]*det([r[:j]+r[j+1:] for r in a[1:]]) for j in range(n)),F(0))
def solve(a,b):
 den=det(a);assert den
 return [det([r[:j]+[b[i]]+r[j+1:] for i,r in enumerate(a)])/den for j in range(len(a))]
def reference(k,x):
 if k=="stationary":
  a,b=x["birth_rates"],x["death_rates"];n=len(a)+1
  # Independent balance equation solve (not ratio recursion).
  Q=[[F(0) for _ in range(n)] for _ in range(n)]
  for i in range(n-1):Q[i][i+1]=F(a[i]);Q[i+1][i]=F(b[i])
  for i in range(n):Q[i][i]=-sum(Q[i])
  mat=[list(r) for r in zip(*Q)];mat[-1]=[F(1)]*n;p=solve(mat,[F(0)]*(n-1)+[F(1)])
  return dict(probabilities=wires(p),mean_state=str(sum(i*v for i,v in enumerate(p))))
 if k=="absorb":
  a,b=x["birth_rates"],x["death_rates"];n=len(a);m=n-1
  Q=[[F(0)]*m for _ in range(m)]
  for i in range(1,n):
   Q[i-1][i-1]=F(a[i]+b[i-1])
   if i>1:Q[i-1][i-2]=-F(b[i-1])
   if i<n-1:Q[i-1][i]=-F(a[i])
  p=solve(Q,[F(0)]*(m-1)+[F(a[-1])]);t=solve(Q,[F(1)]*m)
  return dict(hit_upper_probabilities=wires([F(0)]+p+[F(1)]),mean_absorption_times=wires([F(0)]+t+[F(0)]))
 if k=="engset":
  n,c=x["sources"],x["servers"];rho=F(x["arrival_rate"],x["service_rate"])
  # Enumerate truncated arrival-conditioned binomial weights.
  p=[F(math.comb(n-1,i))*rho**i for i in range(min(c,n-1)+1)]
  return dict(blocking_probability=str(p[c]/sum(p) if c<n else F(0)))
 if k=="mg1":
  a=x["service"];total=sum(r["weight"] for r in a);mom=lambda k:sum(F(r["weight"],total)*r["duration"]**k for r in a)
  m1,m2=mom(1),mom(2);lam=F(x["arrival_numerator"],x["arrival_denominator"]);rho=lam*m1
  w=lam*m2/(2*(1-rho))
  return dict(mean_service=str(m1),second_service_moment=str(m2),utilization=str(rho),mean_queue_wait=str(w),mean_sojourn=str(w+m1),mean_queue_length=str(lam*w))
 if k=="fcfs":
  jobs=x["jobs"];c=x["servers"];cap=x["waiting_capacity"];out=[None]*len(jobs);end=[0]*c;wait=[]
  arrivals=sorted(range(len(jobs)),key=lambda i:(jobs[i]["arrival"],i))
  t=0
  def result(i,status,departure,server=None,start=None):
   return dict(ordinal=i,arrival=jobs[i]["arrival"],status=status,server=server,start=start,departure=departure)
  def start(i,s,t):
   end[s]=t+jobs[i]["work"];out[i]=result(i,"completed",end[s],s,t)
  def idle(t):
   s=min(range(c),key=lambda s:(end[s],s));return s if end[s]<=t else None
  while arrivals or wait:
   options=([jobs[arrivals[0]]["arrival"]] if arrivals else [])+[end[s] for s in range(c) if end[s]>t]+[jobs[i]["arrival"]+jobs[i]["patience"] for i in wait]
   t=min(options)
   while wait and idle(t) is not None:
    i=wait.pop(0);deadline=jobs[i]["arrival"]+jobs[i]["patience"]
    if deadline<t:out[i]=result(i,"abandoned",deadline)
    else:start(i,idle(t),t)
   for i in list(wait):
    deadline=jobs[i]["arrival"]+jobs[i]["patience"]
    if deadline<=t:wait.remove(i);out[i]=result(i,"abandoned",deadline)
   while arrivals and jobs[arrivals[0]]["arrival"]==t:
    i=arrivals.pop(0);s=idle(t)
    if s is not None:start(i,s,t)
    elif len(wait)>=cap:out[i]=result(i,"dropped",t)
    elif jobs[i]["patience"]==0:out[i]=result(i,"abandoned",t)
    else:wait.append(i)
  return dict(jobs=out)
 if k=="ps":
  jobs=x["jobs"];order=sorted(range(len(jobs)),key=lambda i:(jobs[i]["arrival"],i));targets={};done=[None]*len(jobs);clock=F(0);virtual=F(0)
  while order or targets:
   if not targets:clock=F(jobs[order[0]]["arrival"])
   while order and jobs[order[0]]["arrival"]==clock:
    i=order.pop(0);targets[i]=virtual+jobs[i]["work"]
   nextv=min(targets.values());nextt=clock+(nextv-virtual)*len(targets)
   if order and jobs[order[0]]["arrival"]<nextt:
    stop=F(jobs[order[0]]["arrival"]);virtual+=(stop-clock)/len(targets);clock=stop
   else:
    virtual=nextv;clock=nextt
    for i,v in list(targets.items()):
     if v==virtual:
      done[i]=dict(ordinal=i,arrival=jobs[i]["arrival"],completion=str(clock),sojourn=str(clock-jobs[i]["arrival"]));del targets[i]
  return dict(jobs=done)
 if k=="envelope":
  a=x["cumulative"];pairs=[max((a[i+t]-a[i],-i) for i in range(len(a)-t)) for t in range(len(a))]
  return dict(envelope=[p[0] for p in pairs],start_ordinals=[-p[1] for p in pairs])
 if k=="conv":
  a,b=x["left"],x["right"];pairs=[min((a[j]+b[t-j],j) for j in range(t+1)) for t in range(len(a))]
  return dict(values=[p[0] for p in pairs],split_ordinals=[p[1] for p in pairs])
 if k=="deconv":
  a,b=x["left"],x["right"];pairs=[max((a[t+j]-b[j],-j) for j in range(len(a)-t)) for t in range(len(a))]
  return dict(values=[p[0] for p in pairs],shift_ordinals=[-p[1] for p in pairs])
 if k=="deviation":
  a,b=x["arrival"],x["service"];v=max((max(0,p-q),-i) for i,(p,q) in enumerate(zip(a,b)))
  delays=[next((j-i for j in range(i,len(b)) if b[j]>=x),None) for i,x in enumerate(a)]
  H=(None,None) if None in delays else max((d,-i) for i,d in enumerate(delays))
  return dict(vertical_max=v[0],vertical_ordinal=-v[1],horizontal_delays=delays,horizontal_max=H[0],horizontal_ordinal=None if H[1] is None else -H[1])
 if k=="drr":
  # Independent accumulated transmitted-byte threshold crossing by rounds.
  out=[]
  for f,q in enumerate(x["queues"]):
   cumulative=0
   for i,size in enumerate(q):
    cumulative+=size;quantum=x["quanta"][f];roundno=(cumulative-1)//quantum
    out.append(dict(flow=f,packet=i,size=size,round=roundno,deficit_after=(roundno+1)*quantum-cumulative))
  return dict(transmissions=sorted(out,key=lambda r:(r["round"],r["flow"],r["packet"])))
 raise AssertionError(k)

FIX={
 "stationary":{"birth_rates":[2,1],"death_rates":[1,3]},
 "absorb":{"birth_rates":[3,2,4],"death_rates":[1,2,5]},
 "engset":{"sources":5,"servers":2,"arrival_rate":2,"service_rate":3},
 "mg1":{"service":[{"duration":1,"weight":2},{"duration":3,"weight":1}],"arrival_numerator":1,"arrival_denominator":4},
 "fcfs":{"jobs":[{"arrival":0,"work":5,"patience":0},{"arrival":0,"work":3,"patience":0},{"arrival":1,"work":2,"patience":2},{"arrival":1,"work":1,"patience":1},{"arrival":2,"work":2,"patience":8},{"arrival":3,"work":1,"patience":5}],"servers":2,"waiting_capacity":2},
 "ps":{"jobs":[{"arrival":3,"work":2},{"arrival":0,"work":5},{"arrival":0,"work":1},{"arrival":4,"work":1}]},
 "envelope":{"cumulative":[0,2,2,6,7,10]},
 "conv":{"left":[0,2,4,6,8,10],"right":[0,1,3,5,7,9]},
 "deconv":{"left":[0,2,2,6,7,10],"right":[0,1,3,5,7,9]},
 "deviation":{"arrival":[0,2,4,5,6,7],"service":[0,1,3,5,7,9]},
 "drr":{"queues":[[5,1,8],[2,9],[],[3,3]],"quanta":[3,4,1,2]},
}
def case_formula(k,op,ports,x):
 d={"schema":1,"name":"queue_case","inputs":ports,"steps":[{"id":"r","use":op+"@1.0.0","with":{p:{"ref":"inputs."+p} for p in ports}}],"outputs":{"result":{"ref":"steps.r"}}}
 code="loom 1;\nformula queue_case;\n"+"".join(f"input {p}: {t};\n" for p,t in ports.items())+f"let r = {op}@1.0.0("+", ".join(f"{p} = $inputs.{p}" for p in ports)+");\noutput result = $steps.r;\n"
 return d,code
def bundle():
 ins={};data={};steps=[];outputs={};code=["loom 1;","formula queueing_lab;"]
 for k,op,ports in OPS:
  if k=="deviation":continue
  for p,t in ports.items():ins[k+"_"+p]=t;data[k+"_"+p]=FIX[k][p];code.append(f"input {k}_{p}: {t};")
  steps.append({"id":k,"use":op+"@1.0.0","with":{p:{"ref":"inputs."+k+"_"+p} for p in ports}});outputs[k]={"ref":"steps."+k}
 # Actual composition: envelope and convolution outputs become explicit curve inputs.
 for k,obj,field in (("arrival_curve","envelope","envelope"),("service_curve","conv","values")):
  steps.append({"id":k,"use":"object.get_array@1.0.0","with":{"object":{"ref":"steps."+obj},"field":{"value":field}}})
 steps.append({"id":"deviation","use":"network.finite_curve_deviations_int@1.0.0","with":{"arrival":{"ref":"steps.arrival_curve"},"service":{"ref":"steps.service_curve"}}});outputs["deviation"]={"ref":"steps.deviation"}
 for step in steps:
  args=", ".join(k+" = "+("$"+v["ref"] if "ref" in v else json.dumps(v["value"])) for k,v in step["with"].items())
  code.append(f"let {step['id']} = {step['use']}({args});")
 for k,v in outputs.items():code.append(f"output {k} = ${v['ref']};")
 expected={k:reference(k,FIX[k]) for k,_,_ in OPS if k!="deviation"}
 expected["deviation"]=reference("deviation",{"arrival":expected["envelope"]["envelope"],"service":expected["conv"]["values"]})
 return {"schema":1,"name":"queueing_lab","inputs":ins,"steps":steps,"outputs":outputs}, "\n".join(code)+"\n",data,expected
def cases():
 for k,_,_ in OPS:yield k,FIX[k]
 rng=random.Random(8701)
 for _ in range(12):
  n=rng.randint(2,5);a=[rng.randint(1,7) for _ in range(n)];b=[rng.randint(1,7) for _ in range(n)]
  for k in ("stationary","absorb"):yield k,dict(birth_rates=a,death_rates=b)
  n=rng.randint(1,8);yield "engset",dict(sources=n,servers=rng.randint(1,n),arrival_rate=rng.randint(1,7),service_rate=rng.randint(1,7))
  yield "mg1",dict(service=[dict(duration=i,weight=rng.randint(1,9)) for i in range(4)],arrival_numerator=rng.randint(0,2),arrival_denominator=10)
  jobs=[dict(arrival=rng.randint(0,7),work=rng.randint(1,5),patience=rng.randint(0,5)) for _ in range(rng.randint(0,8))]
  yield "fcfs",dict(jobs=jobs,servers=rng.randint(1,3),waiting_capacity=rng.randint(0,3))
  yield "ps",dict(jobs=[{k:v for k,v in r.items() if k!="patience"} for r in jobs])
  n=rng.randint(1,8);a=[0];b=[0]
  for _ in range(n-1):a.append(a[-1]+rng.randint(0,9));b.append(b[-1]+rng.randint(0,9))
  yield "envelope",dict(cumulative=a);yield "conv",dict(left=a,right=b);yield "deconv",dict(left=a,right=b);yield "deviation",dict(arrival=a,service=b)
  q=[[rng.randint(1,9) for _ in range(rng.randint(0,4))] for _ in range(4)];yield "drr",dict(queues=q,quanta=[rng.randint(1,5) for _ in q])
 yield "conv",dict(left=[0,2**63-1,2**63-1],right=[0,2**63-1,2**63-1])
 yield "deconv",dict(left=[0,2**63-1],right=[0,0])
 yield "fcfs",dict(jobs=[dict(arrival=0,work=2,patience=0),dict(arrival=0,work=1,patience=2),dict(arrival=2,work=1,patience=2)],servers=1,waiting_capacity=1)
 yield "ps",dict(jobs=[dict(arrival=0,work=2),dict(arrival=2,work=1)])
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
 d,code,data,expect=bundle()
 if args.write_fixture:
  for name,v in (("formula.json",d),("input.json",data),("expected.json",expect)):(HERE/name).write_text(json.dumps(v,indent=2)+"\n")
  (HERE/"formula.loom").write_text(code);return
 assert args.oracle_only!=bool(args.binary)
 strict(json.loads((HERE/"formula.json").read_text()),d);strict(json.loads((HERE/"input.json").read_text()),data);strict(json.loads((HERE/"expected.json").read_text()),expect);assert (HERE/"formula.loom").read_text()==code
 allcases=list(cases())
 for k,x in allcases:
  y=reference(k,x)
  if k=="stationary":assert sum(map(F,y["probabilities"]))==1
  if k=="absorb":assert F(y["hit_upper_probabilities"][0])==0 and F(y["hit_upper_probabilities"][-1])==1
  if k=="ps":assert len(y["jobs"])==len(x["jobs"])
  if k=="drr":assert len(y["transmissions"])==sum(map(len,x["queues"]))
 if args.oracle_only:print(f"PASS independent queueing fixture and {len(allcases)} case oracles; native not executed");return
 binary=str(args.binary.resolve(strict=True));spec={k:(op,ports) for k,op,ports in OPS}
 def execute(root,formula,code,data,expected,refuse=False):
  p=root/"formula.json";p.write_text(json.dumps(formula));t=root/"formula.loom";t.write_text(code);i=root/"input.json";i.write_text(json.dumps(data))
  out=[subprocess.run([binary,cmd,str(f),"--input",str(i)],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for cmd,f in (("run",p),("run-text",t))]
  if refuse:assert all(r.returncode==1 and not r.stdout.strip() for r in out);return
  assert all(r.returncode==0 and not r.stderr for r in out),[(r.returncode,r.stderr) for r in out]
  assert out[0].stdout==out[1].stdout;strict(json.loads(out[0].stdout),expected)
 bad=[
 ("stationary",dict(birth_rates=[0],death_rates=[1])),
 ("absorb",dict(birth_rates=[1],death_rates=[1])),
 ("engset",dict(sources=3,servers=4,arrival_rate=1,service_rate=1)),
 ("mg1",dict(service=[dict(duration=1,weight=1)],arrival_numerator=1,arrival_denominator=1)),
 ("fcfs",dict(jobs=[dict(arrival=0,work=0,patience=0)],servers=1,waiting_capacity=1)),
 ("ps",dict(jobs=[dict(arrival=-1,work=1)])),
 ("envelope",dict(cumulative=[1,2])),
 ("conv",dict(left=[0,1],right=[0])),
 ("deconv",dict(left=[0,2,1],right=[0,1,2])),
 ("deviation",dict(arrival=[0],service=[0,1])),
 ("drr",dict(queues=[[1000000]],quanta=[1])),
 ]
 with tempfile.TemporaryDirectory() as tmp:
  root=Path(tmp);execute(root,d,code,data,expect)
  for k,x in allcases:
   op,ports=spec[k];p,c=case_formula(k,op,ports,x);execute(root,p,c,x,{"result":reference(k,x)})
  for k,x in bad:
   op,ports=spec[k];p,c=case_formula(k,op,ports,x);execute(root,p,c,x,None,True)
 print(f"PASS exact {len(d['steps'])}-step lab and {len(allcases)} dual-DSL positives, {len(bad)} whole refusals")
if __name__=="__main__":main()
