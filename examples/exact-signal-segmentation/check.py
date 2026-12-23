"""Exact independent oracles for both DSLs: synthetic ordered samples."""
from fractions import Fraction as F
from itertools import combinations
from collections import Counter
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1088);lo,hi=-(1<<63),(1<<63)-1
def rat(x):return {"numerator":str(x.numerator),"denominator":str(x.denominator)}
ports={
 "math.walsh_hadamard_transform_int":{"samples":"array"},
 "metrics.haar_multiscale_energy_int":{"samples":"array"},
 "metrics.overlapping_allan_variance_int":{"samples":"array","block_size":"int64"},
 "metrics.sample_template_match_counts_int":{"samples":"array","template_size":"int64","tolerance":"int64"},
 "metrics.ordinal_pattern_distribution_int":{"samples":"array","window":"int64"},
 "optimization.segment_least_absolute_deviation_int":{"samples":"array","segment_count":"int64"},
}
def segment(a,s,e):
 v=a[s:e];median=sorted(v)[(len(v)-1)//2];cost=sum(abs(x-median) for x in v)
 return dict(start=s,end=e,median=median,cost=str(cost))
with tempfile.TemporaryDirectory(prefix="exact-signal-") as tmp:
 p=Path(tmp);count=refusals=0
 def run(name,inp,reject=False):
  global count,refusals
  op=name+"@1.0.0";ps=ports[name];j=p/"f.json";t=p/"f.loom";q=p/"input.json"
  j.write_text(json.dumps({"schema":1,"name":"probe","inputs":ps,"steps":[{"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in ps}}],"outputs":{"report":{"ref":"steps.r"}}}))
  t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ps.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ps)+");\noutput report=$steps.r;\n")
  q.write_text(json.dumps(inp))
  rs=[subprocess.run([cli,c,path,"--input",q],capture_output=True,timeout=20) for c,path in [("run",j),("run-text",t)]]
  if reject:
   assert all(r.returncode!=0 and not r.stdout.strip() for r in rs),(name,inp,[(r.returncode,r.stdout,r.stderr) for r in rs]);refusals+=1;return
  assert all(r.returncode==0 for r in rs),(name,inp,[r.stderr for r in rs]);assert rs[0].stdout==rs[1].stdout;count+=1;return json.loads(rs[0].stdout)["report"]
 for _ in range(16):
  n=2**rng.randrange(0,6);a=[rng.choice([lo,hi,-1,0,2]) for j in range(n)]
  direct=[str(sum(x*(-1)**((i&j).bit_count()) for j,x in enumerate(a))) for i in range(n)]
  assert run("math.walsh_hadamard_transform_int",dict(samples=a))==direct
  total=sum(x*x for x in a);dc=F(sum(a)**2,n);levels=[];energy=dc
  for exp in range(1,n.bit_length()):
   block=2**exp;coeff=[]
   for i in range(0,n,block):
    # Direct normalized Haar detail coefficient squared = difference
    # of adjacent half-window sums squared / full block length.
    coeff.append(F((sum(a[i:i+block//2])-sum(a[i+block//2:i+block]))**2,block))
   level=sum(coeff);energy+=level;levels.append(dict(block_size=block,energy=rat(level)))
  assert energy==total
  assert run("metrics.haar_multiscale_energy_int",dict(samples=a))==dict(total_energy=str(total),dc_energy=rat(dc),levels=levels)
  n=rng.randrange(2,20);a=[rng.choice([lo,hi,-1,0,2]) for j in range(n)];m=rng.randrange(1,n//2+1)
  means=[F(sum(a[j:j+m]),m) for j in range(n-m+1)];d=[(means[j+m]-means[j])**2/2 for j in range(n-2*m+1)]
  assert run("metrics.overlapping_allan_variance_int",dict(samples=a,block_size=m))==dict(pair_count=len(d),variance=rat(F(sum(d),len(d))))
  m=rng.randrange(1,min(6,n-1)+1);tol=rng.choice([0,1,2,hi]);templates=[a[j:j+m+1] for j in range(n-m)];pairs=list(combinations(templates,2))
  short=sum(max(abs(x-y) for x,y in zip(v[:-1],w[:-1]))<=tol for v,w in pairs)
  long=sum(max(abs(x-y) for x,y in zip(v,w))<=tol for v,w in pairs)
  assert run("metrics.sample_template_match_counts_int",dict(samples=a,template_size=m,tolerance=tol))==dict(candidate_pairs=len(pairs),template_matches=short,extended_matches=long,conditional_fraction=rat(F(long,short)) if short else None)
  w=rng.randrange(2,min(8,n)+1)
  # Rank by comparisons and earlier tie, then invert rank -> ordinal.
  patterns=[]
  for j in range(n-w+1):
   v=a[j:j+w];rank=[sum((y,k)<(x,i) for k,y in enumerate(v)) for i,x in enumerate(v)]
   patterns.append(tuple(rank.index(k) for k in range(w)))
  c=Counter(patterns)
  assert run("metrics.ordinal_pattern_distribution_int",dict(samples=a,window=w))==[dict(pattern=list(k),count=v,fraction=rat(F(v,len(patterns)))) for k,v in sorted(c.items())]
  n=rng.randrange(1,12);a=[rng.choice([lo,hi,-1,0,2]) for j in range(n)];k=rng.randrange(1,n+1)
  def cost(ends):
   starts=(0,)+ends[:-1];return sum(int(segment(a,s,e)["cost"]) for s,e in zip(starts,ends))
  c,ends=min((cost(b+(n,)),b+(n,)) for b in combinations(range(1,n),k-1))
  assert run("optimization.segment_least_absolute_deviation_int",dict(samples=a,segment_count=k))==dict(cost=str(c),segments=[segment(a,s,e) for s,e in zip((0,)+ends[:-1],ends)])
 # Actual caps.
 a=[hi]*4096
 assert run("math.walsh_hadamard_transform_int",dict(samples=a))==[str(4096*hi)]+["0"]*4095
 r=run("metrics.haar_multiscale_energy_int",dict(samples=a));assert r["dc_energy"]==rat(F(4096*hi*hi)) and r["total_energy"]==str(4096*hi*hi) and all(v["energy"]==rat(F(0)) for v in r["levels"])
 assert run("metrics.overlapping_allan_variance_int",dict(samples=a,block_size=2048))==dict(pair_count=1,variance=rat(F(0)))
 starts=1024-32;pair_count=starts*(starts-1)//2
 assert run("metrics.sample_template_match_counts_int",dict(samples=[0]*1024,template_size=32,tolerance=0))==dict(candidate_pairs=pair_count,template_matches=pair_count,extended_matches=pair_count,conditional_fraction=rat(F(1)))
 assert run("metrics.ordinal_pattern_distribution_int",dict(samples=a,window=8))==[dict(pattern=list(range(8)),count=4089,fraction=rat(F(1)))]
 r=run("optimization.segment_least_absolute_deviation_int",dict(samples=[hi]*64,segment_count=64));assert r==dict(cost="0",segments=[segment([hi]*64,i,i+1) for i in range(64)])
 for name,inp in [
  ("math.walsh_hadamard_transform_int",dict(samples=[1,2,3])),
  ("metrics.haar_multiscale_energy_int",dict(samples=[1]*4097)),
  ("metrics.overlapping_allan_variance_int",dict(samples=[1,2],block_size=2)),
  ("metrics.sample_template_match_counts_int",dict(samples=[1,2],template_size=1,tolerance=-1)),
  ("metrics.sample_template_match_counts_int",dict(samples=[1]*1025,template_size=1,tolerance=0)),
  ("metrics.ordinal_pattern_distribution_int",dict(samples=[1,2],window=1)),
  ("metrics.ordinal_pattern_distribution_int",dict(samples=[1]*9,window=9)),
  ("optimization.segment_least_absolute_deviation_int",dict(samples=[1,2],segment_count=3)),
  ("optimization.segment_least_absolute_deviation_int",dict(samples=[1]*65,segment_count=1)),
 ]:run(name,inp,reject=True)
 print(f"PASS {count} independent exact signal and segmentation cases/{refusals} refusals both DSL")
