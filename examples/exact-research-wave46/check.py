"""Independent exact arithmetic and deletion/refit, Cramer's rule oracles."""
from pathlib import Path
from fractions import Fraction as F
from itertools import permutations
import json,random,sys,tempfile,subprocess
names=["metrics.simple_linear_influence_int","metrics.decision_curve_net_benefit_int","metrics.bland_altman_proportional_bias_int","metrics.binary_partial_roc_auc_int","metrics.one_sample_hotelling_t_squared_int","metrics.oaxaca_blinder_two_group_linear_int"]
ports=[dict(rows="records"),dict(rows="records",threshold="int64",scale="int64"),dict(pairs="records"),dict(rows="records",fpr_numerator="int64",fpr_denominator="int64"),dict(observations="array",null_mean="array"),dict(rows="records")]
ids=["influence","decision","agreement","partial_auc","hotelling","decomposition"]
def rat(x):
 x=F(x);return dict(numerator=str(x.numerator),denominator=str(x.denominator))
def fit(x,y):
 n=len(x);sx=sum(x);sy=sum(y);xx=sum(v*v for v in x);xy=sum(a*b for a,b in zip(x,y))
 slope=F(n*xy-sx*sy,n*xx-sx*sx);intercept=F(sy-slope*sx,n)
 pred=[intercept+slope*v for v in x];res=[v-p for v,p in zip(y,pred)]
 return slope,intercept,pred,res
def influence(rows):
 x=[r["x"] for r in rows];y=[r["y"] for r in rows];n=len(x);s,b,pred,res=fit(x,y);mse=F(sum(v*v for v in res),n-2)
 out=[]
 for i,v in enumerate(x):
  ds,db,_,_=fit(x[:i]+x[i+1:],y[:i]+y[i+1:])
  # Cook distance via actual deletion and prediction across original design.
  cook=F(sum((p-(db+ds*u))**2 for p,u in zip(pred,x)),2*mse)
  # Diagonal of two-column hat matrix via fitting a unit response.
  h=fit(x,[int(i==j) for j in range(n)])[2][i]
  out.append(dict(ordinal=i,residual=rat(res[i]),leverage=rat(h),cook_distance=rat(cook)))
 return dict(count=n,slope=rat(s),intercept=rat(b),residual_mean_square=rat(mse),observations=out)
def benefit(rows,threshold,scale):
 n=len(rows);p=sum(r["event"] for r in rows);tp=sum(r["event"] and r["score"]>=threshold for r in rows);fp=sum(not r["event"] and r["score"]>=threshold for r in rows)
 # expected weighted utility per observation, with false-positive cost t/(s−t).
 nb=lambda a,b:F(a*(scale-threshold)-b*threshold,n*(scale-threshold))
 return dict(count=n,event_count=p,true_positive=tp,false_positive=fp,threshold=rat(F(threshold,scale)),model_net_benefit=rat(nb(tp,fp)),treat_all_net_benefit=rat(nb(p,n-p)),treat_none_net_benefit=rat(0))
def bland(pairs):
 x=[F(r["left"]+r["right"],2) for r in pairs];y=[r["right"]-r["left"] for r in pairs];n=len(x);s,b,_,res=fit(x,y)
 return dict(count=n,mean_difference=rat(F(sum(y),n)),difference_sample_variance=rat(F(n*sum(v*v for v in y)-sum(y)**2,n*(n-1))),mean_pair_average=rat(F(sum(x),n)),difference_slope_on_pair_average=rat(s),difference_intercept=rat(b),regression_residual_mean_square=rat(F(sum(v*v for v in res),n-2)))
def partial_auc(rows,fpr_numerator,fpr_denominator):
 p=[r["score"] for r in rows if r["event"]];n=[r["score"] for r in rows if not r["event"]];cap=F(fpr_numerator,fpr_denominator)
 # Compute per-negative-score interval area directly from empirical positive counts.
 # A tied positive/negative score is linear interpolation between thresholds.
 area=F()
 for score in set(n):
  x=F(sum(v>score for v in n),len(n));dx=F(n.count(score),len(n));width=max(F(),min(dx,cap-x))
  y=F(sum(v>score for v in p),len(p));dy=F(p.count(score),len(p))
  area+=width*y+F(dy*width*width,2*dx)
 return dict(positive_count=len(p),negative_count=len(n),fpr_limit=rat(cap),partial_auc=rat(area),mean_tpr_over_fpr=rat(area/cap))
def determinant(m):
 n=len(m)
 # Laplace expansion on first row; skip zero coefficients.
 if n==1:return m[0][0]
 return sum((-1)**j*v*determinant([r[:j]+r[j+1:] for r in m[1:]]) for j,v in enumerate(m[0]) if v)
def hotelling(observations,null_mean):
 n=len(observations);d=len(null_mean);sx=[sum(r[j] for r in observations) for j in range(d)]
 cov=[[F(n*sum(r[i]*r[j] for r in observations)-sx[i]*sx[j],n*(n-1)) for j in range(d)] for i in range(d)]
 delta=[F(s,n)-h for s,h in zip(sx,null_mean)];d0=determinant(cov)
 solved=[F(determinant([r[:j]+[delta[i]]+r[j+1:] for i,r in enumerate(cov)]),d0) for j in range(d)]
 t=n*sum(a*b for a,b in zip(delta,solved))
 return dict(observation_count=n,dimension=d,mean_difference=list(map(rat,delta)),t_squared=rat(t),f_statistic=rat(F(t*(n-d),d*(n-1))),numerator_df=d,denominator_df=n-d)
def oaxaca(rows):
 gs=[[r for r in rows if r["group"]==g] for g in (0,1)]
 x=[[r["x"] for r in g] for g in gs];y=[[r["y"] for r in g] for g in gs];s0,b0,_,_=fit(x[0],y[0]);s1,b1,_,_=fit(x[1],y[1]);n0,n1=map(len,x)
 # Counterfactual group1 design evaluated at group0 coefficient fit.
 cf=F(sum(b0+s0*v for v in x[1]),n1);m0=F(sum(y[0]),n0);m1=F(sum(y[1]),n1)
 return dict(group0_count=n0,group1_count=n1,group0_slope=rat(s0),group1_slope=rat(s1),group0_intercept=rat(b0),group1_intercept=rat(b1),mean_gap_1_minus_0=rat(m1-m0),endowment_component=rat(cf-m0),coefficient_component=rat(m1-cf))
oracles=[influence,benefit,bland,partial_auc,hotelling,oaxaca]
def xy(x,y):return dict(x=x,y=y)
def pair(a,b):return dict(left=a,right=b)
def score(s,e):return dict(score=s,event=e)
def g(k,x,y):return dict(group=k,x=x,y=y)
samples=[dict(rows=[xy(0,1),xy(1,0),xy(2,4),xy(3,2)]),dict(rows=[score(0,False),score(2,True),score(4,False),score(4,True)],threshold=2,scale=4),dict(pairs=[pair(1,2),pair(4,3),pair(8,11)]),dict(rows=[score(4,True),score(4,False),score(2,True),score(0,False)],fpr_numerator=1,fpr_denominator=4),dict(observations=[[0,0],[1,0],[0,1],[3,2]],null_mean=[0,0]),dict(rows=[g(0,0,1),g(0,1,3),g(1,1,2),g(1,3,8)])]
bad=[(0,dict(rows=[xy(0,0),xy(0,1),xy(0,2),xy(1,4)])),(0,dict(rows=[xy(0,0),xy(1,1),xy(2,2),xy(3,3)])),(0,dict(rows=[xy(0,0)])),(1,dict(rows=[score(3,True)],threshold=3,scale=3)),(1,dict(rows=[score(-1,False)],threshold=1,scale=2)),(1,dict(rows=[dict(score=1,event=1)],threshold=1,scale=2)),(2,dict(pairs=[pair(0,2),pair(1,1),pair(2,0)])),(2,dict(pairs=[pair(1,2)])),(3,dict(rows=[score(1,True)],fpr_numerator=1,fpr_denominator=2)),(3,dict(rows=[score(0,False),score(1,True)],fpr_numerator=0,fpr_denominator=2)),(3,dict(rows=[score(0,False),score(1,True)],fpr_numerator=3,fpr_denominator=2)),(4,dict(observations=[[1,1],[2,2],[3,3]],null_mean=[0,0])),(4,dict(observations=[[1,0],[0,1]],null_mean=[0,0])),(4,dict(observations=[[1,0],[0],[0,1]],null_mean=[0,0])),(5,dict(rows=[g(0,0,1),g(0,1,2)])),(5,dict(rows=[g(0,0,1),g(0,0,2),g(1,0,1),g(1,1,2)])),(5,dict(rows=[g(2,0,1)]))]
def main():
 cli=Path(sys.argv[1]).resolve(strict=True);rng=random.Random(1898);lo,hi=-(1<<63),(1<<63)-1
 count=refusals=0
 with tempfile.TemporaryDirectory() as path:
  p=Path(path);j=p/"f.json";t=p/"f.loom";q=p/"in.json"
  def run(i,inp,reject=False):
   nonlocal count,refusals
   op=names[i]+"@1.0.0";ps=ports[i]
   j.write_text(json.dumps({"schema":1,"name":"probe","inputs":ps,"steps":[{"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in ps}}],"outputs":{"report":{"ref":"steps.r"}}}))
   t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ps.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ps)+");\noutput report=$steps.r;\n")
   q.write_text(json.dumps(inp));rs=[subprocess.run([cli,c,f,"--input",q],capture_output=True,timeout=20,stdin=subprocess.DEVNULL) for c,f in (("run",j),("run-text",t))]
   if reject:
    assert all(r.returncode==1 and not r.stdout.strip() for r in rs),(i,inp,[(r.returncode,r.stderr,r.stdout) for r in rs]);refusals+=1;return
   assert all(not r.returncode and not r.stderr for r in rs),(i,inp,[r.stderr for r in rs]);assert rs[0].stdout==rs[1].stdout
   assert json.loads(rs[0].stdout)["report"]==oracles[i](**inp),(i,inp,rs[0].stdout,oracles[i](**inp));count+=1
  for i,s in enumerate(samples):run(i,s)
  for _ in range(16):
   x=[lo,lo,hi,hi,0]+[rng.choice([lo,0,hi]) for _ in range(rng.randrange(5))];y=[lo,hi,0,1,2]+[rng.choice([lo,hi,0]) for _ in range(len(x)-5)];run(0,dict(rows=[xy(a,b) for a,b in zip(x,y)]))
   s=rng.choice([2,hi]);run(1,dict(rows=[score(rng.choice([0,1,s]),rng.choice([True,False])) for _ in range(rng.randrange(1,10))],threshold=rng.choice([1,s-1]),scale=s))
   pairs=[pair(lo,lo),pair(hi,hi),pair(lo,hi)]+[pair(rng.choice([lo,hi,0]),rng.choice([lo,hi,0])) for _ in range(rng.randrange(8))];run(2,dict(pairs=pairs))
   rows=[score(lo,False),score(hi,True)]+[score(rng.choice([lo,hi,0,1]),rng.choice([True,False])) for _ in range(rng.randrange(8))];d=rng.choice([2,hi]);run(3,dict(rows=rows,fpr_numerator=rng.choice([1,d]),fpr_denominator=d))
   d=rng.randrange(2,5);obs=[[0]*d]+[[hi if i==j else 0 for j in range(d)] for i in range(d)]+[[rng.choice([lo,hi,0,1]) for _ in range(d)] for _ in range(rng.randrange(4))];run(4,dict(observations=obs,null_mean=[rng.choice([lo,hi,0]) for _ in range(d)]))
   rows=[g(k,x,rng.choice([lo,hi,0,1])) for k in range(2) for x in [lo,hi,0]];rng.shuffle(rows);run(5,dict(rows=rows))
  ext=[dict(rows=[xy(lo,0),xy(lo,1),xy(hi,2),xy(hi,3)]*64),dict(rows=[score(hi,True),score(0,False)]*256,threshold=hi-1,scale=hi),dict(pairs=[pair(lo,lo),pair(hi,hi),pair(lo,hi),pair(hi,lo)]*128),dict(rows=[score(hi,True),score(hi,False),score(lo,True),score(lo,False)]*128,fpr_numerator=1,fpr_denominator=hi),dict(observations=[[0]*8]*112+[[v if i==j else 0 for j in range(8)] for v in (lo,hi) for i in range(8)],null_mean=[1]*8),dict(rows=[g(0,lo,hi),g(0,hi,lo),g(1,lo,0),g(1,hi,hi)]*128)]
  for i,s in enumerate(ext):run(i,s)
  for i,s in bad:run(i,s,True)
  here=Path(__file__).parent;expected={ids[i]:oracles[i](**samples[i]) for i in range(6)}
  assert json.loads((here/"expected.json").read_text())==expected
  rs=[subprocess.run([cli,c,here/f,"--input",here/"input.json"],capture_output=True,timeout=25,stdin=subprocess.DEVNULL) for c,f in (("run","formula.json"),("run-text","formula.loom"))]
  assert all(r.returncode==0 and not r.stderr for r in rs) and rs[0].stdout==rs[1].stdout and json.loads(rs[0].stdout)==expected
 print(f"{count} exact, {refusals} whole refusals both DSL, bundled six-step fixture exact")
if __name__=="__main__":main()
