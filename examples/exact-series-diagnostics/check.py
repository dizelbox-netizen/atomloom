"""Independent exact synthetic diagnostics on signed extrema; stock CLI."""
from fractions import Fraction as F
from pathlib import Path
import tempfile,subprocess,json,random,sys,statistics
cli=Path(sys.argv[1]).resolve();rng=random.Random(789);lo,hi=-(1<<63),(1<<63)-1
def rat(v):
 if v is None:return None
 v=F(v);return {"numerator":str(v.numerator),"denominator":str(v.denominator)}
def mean(v):return sum(v,F(0))/len(v)
with tempfile.TemporaryDirectory(prefix="series-diagnostic-oracle-") as tmp:
 p=Path(tmp);count=0
 def run(name,ports,inputs,want):
  global count
  op="metrics."+name+"@1.0.0";j=p/"flow.json";t=p/"flow.loom";q=p/"input.json"
  j.write_text(json.dumps({"schema":1,"name":"probe","inputs":ports,"steps":[{"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in ports}}],"outputs":{"report":{"ref":"steps.r"}}}))
  t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ports)+");\noutput report=$steps.r;\n");q.write_text(json.dumps(inputs))
  rs=[subprocess.run([cli,cmd,path,"--input",q],capture_output=True,timeout=20) for cmd,path in [("run",j),("run-text",t)]]
  assert all(r.returncode==0 for r in rs),[r.stderr for r in rs]
  assert rs[0].stdout==rs[1].stdout and json.loads(rs[0].stdout)=={"report":want},(name,rs[0].stdout,want);count+=1
 for case in range(16):
  n=rng.randrange(2,12);x=[rng.choice([lo,hi,-1,0,1,2]) for _ in range(n)] if case else [0]*n
  den=sum(v*v for v in x);num=sum((b-a)**2 for a,b in zip(x,x[1:]))
  run("durbin_watson_int",{"samples":"array"},{"samples":x},{"count":n,"statistic":rat(F(num,den) if den else None)})
  lag=rng.randrange(1,n);a=[rng.choice([lo,hi,-1,0,1]) for _ in x];b=[rng.choice([lo,hi,-1,0,1]) for _ in x];rows=[{"actual":u,"prediction":v} for u,v in zip(a,b)]
  scale=mean([abs(x[i]-x[i-lag]) for i in range(lag,n)]);mae=mean([abs(u-v) for u,v in zip(a,b)])
  run("mean_absolute_scaled_error_int",{"training":"array","rows":"records","lag":"int64"},{"training":x,"rows":rows,"lag":lag},{"count":n,"training_pairs":n-lag,"mae":rat(mae),"naive_scale":rat(scale),"mase":rat(mae/scale if scale else None)})
  smape=mean([F(2*abs(u-v),abs(u)+abs(v)) if u or v else 0 for u,v in zip(a,b)])
  run("symmetric_absolute_percentage_error_int",{"rows":"records"},{"rows":rows},{"count":n,"both_zero":sum(u==v==0 for u,v in zip(a,b)),"mean_smape":rat(smape)})
  k=rng.randrange(1,n+1)
  run("rolling_median_int",{"samples":"array","window":"int64"},{"samples":x,"window":k},[{"start":i,"end":i+k,"median":rat(statistics.median([F(v) for v in x[i:i+k]]))} for i in range(n-k+1)])
  center=[v-mean(x) for v in x];den=sum(v*v for v in center);r=[sum(a*b for a,b in zip(center,center[j:]))/den if den else None for j in range(1,lag+1)]
  q=n*(n+2)*sum(v*v/(n-j) for j,v in enumerate(r,1)) if den else None
  run("ljung_box_statistic_int",{"samples":"array","max_lag":"int64"},{"samples":x,"max_lag":lag},{"count":n,"max_lag":lag,"statistic":rat(q),"lags":[{"lag":j,"autocorrelation":rat(v)} for j,v in enumerate(r,1)]})
  sorted_x=sorted(x);q1,q3=sorted_x[(n+3)//4-1],sorted_x[(3*n+3)//4-1];mul=rng.randrange(0,6);scale=rng.randrange(1,5);delta=F(mul,scale)*(q3-q1);lower,upper=q1-delta,q3+delta
  run("tukey_fences_int",{"samples":"array","multiplier":"int64","scale":"int64"},{"samples":x,"multiplier":mul,"scale":scale},{"count":n,"q1":q1,"q3":q3,"iqr":str(q3-q1),"lower_fence":rat(lower),"upper_fence":rat(upper),"below_ordinals":[i for i,v in enumerate(x) if v<lower],"above_ordinals":[i for i,v in enumerate(x) if v>upper]})
 print(f"{count} exact independent synthetic Fraction cases both DSL")
