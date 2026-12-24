"""Independent Fraction and combinatorial research oracles; no external inputs."""
from pathlib import Path
from fractions import Fraction as F
from collections import defaultdict
from itertools import combinations
from statistics import median
from math import comb
import json,random,sys,tempfile,subprocess
# 256 powers of an int64 denominator may need 4856 decimal digits.
if hasattr(sys,"set_int_max_str_digits"):sys.set_int_max_str_digits(6000)
names=["metrics.chao1_bias_corrected_richness_int","metrics.moran_spatial_autocorrelation_int","metrics.linear_lack_of_fit_int","metrics.blomqvist_median_quadrant_int","probability.negative_binomial_failure_pmf_int","metrics.fano_dispersion_index_int"]
ports=[dict(counts="array"),dict(values="array",edges="records"),dict(rows="records"),dict(pairs="records"),dict(successes="int64",failures="int64",p_numerator="int64",p_denominator="int64"),dict(counts="array")]
ids=["richness","spatial","lack","quadrants","negative_binomial","dispersion"]
def rat(x):
 x=F(x);return dict(numerator=str(x.numerator),denominator=str(x.denominator))
def chao(counts):
 a,b=counts.count(1),counts.count(2);u=F(a*(a-1),2*(b+1))
 return dict(observed_richness=len(counts),total_observations=str(sum(counts)),singletons=a,doubletons=b,estimated_unseen=rat(u),estimated_richness=rat(len(counts)+u))
def moran(values,edges):
 n=len(values);w=sum(r["weight"] for r in edges);matrix={(r["from"],r["to"]):r["weight"] for r in edges}
 z=[n*v-sum(values) for v in values]
 numerator=sum(matrix.get(tuple(sorted((i,j))),0)*z[i]*z[j] for i in range(n) for j in range(n))
 s=F(n*numerator,2*w*sum(v*v for v in z))
 return dict(node_count=n,edge_count=len(edges),undirected_weight_sum=str(w),moran_i=rat(s),randomization_expectation=rat(F(-1,n-1)))
def lack(rows):
 n=len(rows);groups=defaultdict(list)
 for r in rows:groups[r["x"]].append(r["y"])
 g=len(groups);xy=[(r["x"],r["y"]) for r in rows];sx=sum(x for x,y in xy);sy=sum(y for x,y in xy)
 slope=F(n*sum(x*y for x,y in xy)-sx*sy,n*sum(x*x for x,y in xy)-sx*sx);intercept=F(sy-slope*sx,n)
 rss=sum((F(y)-intercept-slope*x)**2 for x,y in xy)
 pe=sum(F(sum((a-b)**2 for a,b in combinations(ys,2)),len(ys)) for ys in groups.values())
 lof=rss-pe;df1=g-2;df2=n-g
 return dict(row_count=n,distinct_x_count=g,slope=rat(slope),intercept=rat(intercept),pure_error_ss=rat(pe),lack_of_fit_ss=rat(lof),residual_ss=rat(rss),lack_of_fit_df=df1,pure_error_df=df2,f_statistic=rat(F(lof*df2,pe*df1)))
def blom(pairs):
 x=median([F(r["x"]) for r in pairs]);y=median([F(r["y"]) for r in pairs]);products=[(r["x"]-x)*(r["y"]-y) for r in pairs];c=sum(v>0 for v in products);d=sum(v<0 for v in products);t=products.count(0)
 return dict(count=len(pairs),median_x=rat(x),median_y=rat(y),concordant_quadrants=c,discordant_quadrants=d,median_ties_excluded=t,beta=rat(F(c-d,c+d)))
def negbin(successes,failures,p_numerator,p_denominator):
 p=F(p_numerator,p_denominator);r=successes;k=failures
 states={(0,0):F(1)}
 for s in range(r):
  for f in range(k+1):
   v=states.get((s,f),F())
   states[s+1,f]=states.get((s+1,f),F())+v*p
   if f<k:states[s,f+1]=states.get((s,f+1),F())+v*(1-p)
 probability=states[r,k]
 assert probability==comb(r+k-1,k)*p**r*(1-p)**k
 return dict(probability=rat(probability),mean_failures=rat(r*(1-p)/p),failure_variance=rat(r*(1-p)/p**2))
def fano(counts):
 n=len(counts);mean=F(sum(counts),n)
 var=F(sum((a-b)**2 for a,b in combinations(counts,2)),n*(n-1))
 return dict(count=n,mean=rat(mean),sample_variance=rat(var),dispersion_index=rat(var/mean))
oracles=[chao,moran,lack,blom,negbin,fano]
def edge(i,j,w):return {"from":i,"to":j,"weight":w}
def pair(x,y):return dict(x=x,y=y)
samples=[dict(counts=[1,1,2,5]),dict(values=[0,2,5],edges=[edge(0,1,2),edge(1,2,1)]),dict(rows=[pair(0,0),pair(0,2),pair(1,1),pair(2,4)]),dict(pairs=[pair(0,0),pair(1,2),pair(2,1),pair(3,3)]),dict(successes=3,failures=2,p_numerator=1,p_denominator=2),dict(counts=[0,1,4])]
bad=[(0,dict(counts=[0,1])),(0,dict(counts=[1]*1025)),(0,dict(counts=[True])),(1,dict(values=[1,1],edges=[edge(0,1,1)])),(1,dict(values=[0,1],edges=[edge(1,0,1)])),(1,dict(values=[0,1],edges=[edge(0,1,1),edge(0,1,2)])),(1,dict(values=[0,1],edges=[edge(0,1,0)])),(2,dict(rows=[pair(0,0),pair(1,1),pair(2,2)])),(2,dict(rows=[pair(0,0),pair(0,0),pair(1,1),pair(2,2)])),(2,dict(rows=[pair(1,1),pair(1,2),pair(2,3),pair(2,4)])),(3,dict(pairs=[pair(0,1),pair(0,2)])),(3,dict(pairs=[dict(x=0,y=1,z=2),pair(1,2)])),(4,dict(successes=0,failures=2,p_numerator=1,p_denominator=2)),(4,dict(successes=1,failures=256,p_numerator=1,p_denominator=2)),(4,dict(successes=2,failures=1,p_numerator=0,p_denominator=2)),(5,dict(counts=[0,0])),(5,dict(counts=[2,-1])),(5,dict(counts=[1])),(5,dict(counts=[1.5,2])),(5,dict(counts=[1]*1025))]
def main():
 cli=Path(sys.argv[1]).resolve(strict=True);rng=random.Random(1868);lo,hi=-(1<<63),(1<<63)-1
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
   run(0,dict(counts=[rng.choice([1,1,2,3,hi]) for _ in range(rng.randrange(1,15))]))
   n=rng.randrange(3,9);v=[lo,hi]+[rng.choice([lo,hi,0,-2,5]) for _ in range(n-2)];es=[edge(a,b,rng.choice([1,2,hi])) for a,b in combinations(range(n),2) if rng.randrange(2) or (a,b)==(0,1)];run(1,dict(values=v,edges=es))
   rows=[pair(lo,lo),pair(lo,hi),pair(0,rng.choice([lo,hi,0,1])),pair(hi,rng.choice([lo,hi,0,1]))];rows.extend(pair(rng.choice([lo,0,hi]),rng.choice([lo,hi,0,1])) for _ in range(rng.randrange(6)));rng.shuffle(rows);run(2,dict(rows=rows))
   pairs=[pair(lo,lo),pair(hi,hi)]+[pair(x,rng.choice([lo,hi,0])) for x in range(rng.randrange(2,8))];run(3,dict(pairs=pairs))
   d=rng.choice([1,2,hi]);run(4,dict(successes=rng.randrange(1,12),failures=rng.randrange(12),p_numerator=rng.choice([1,d]),p_denominator=d))
   run(5,dict(counts=[hi]+[rng.choice([0,1,hi]) for _ in range(rng.randrange(1,14))]))
  ext=[dict(counts=[1]*512+[2]*256+[hi]*256),dict(values=[lo,hi]*128,edges=[edge(i,j,hi) for i,j in list(combinations(range(256),2))[:2048]]),dict(rows=[pair(0,lo),pair(0,hi),pair(1,0),pair(2,1)]*64),dict(pairs=[pair(lo,hi),pair(hi,lo)]*512),dict(successes=1,failures=255,p_numerator=hi-1,p_denominator=hi),dict(counts=[0,hi]*512)]
  for i,s in enumerate(ext):run(i,s)
  for i,s in bad:run(i,s,True)
  here=Path(__file__).parent;expected={ids[i]:oracles[i](**samples[i]) for i in range(6)}
  assert json.loads((here/"expected.json").read_text())==expected
  rs=[subprocess.run([cli,c,here/f,"--input",here/"input.json"],capture_output=True,timeout=25,stdin=subprocess.DEVNULL) for c,f in (("run","formula.json"),("run-text","formula.loom"))]
  assert all(r.returncode==0 and not r.stderr for r in rs) and rs[0].stdout==rs[1].stdout and json.loads(rs[0].stdout)==expected
 print(f"{count} exact, {refusals} whole refusals both DSL, bundled six-step fixture exact")
if __name__=="__main__":main()
