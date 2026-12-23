"""Independent synthetic exact arithmetic and enumeration oracle."""
from fractions import Fraction as F
from itertools import product,permutations
from math import comb
from pathlib import Path
import tempfile,random,json,subprocess,sys
cli=Path(sys.argv[1]).resolve();rng=random.Random(605);lo,hi=-(1<<63),(1<<63)-1
def rat(v):
 if v is None:return None
 v=F(v);return {"numerator":str(v.numerator),"denominator":str(v.denominator)}
def mean(xs):return sum(xs,F(0))/len(xs)
with tempfile.TemporaryDirectory(prefix="research-fourth-") as tmp:
 p=Path(tmp);count=0
 def test(name,ports,inputs,want):
  global count
  op="metrics."+name+"@1.0.0";j=p/"flow.json";t=p/"flow.loom";f=p/"input.json"
  j.write_text(json.dumps({"schema":1,"name":"probe","inputs":ports,"steps":[{"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in ports}}],"outputs":{"report":{"ref":"steps.r"}}}))
  t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ports)+");\noutput report=$steps.r;\n");f.write_text(json.dumps(inputs))
  rr=[subprocess.run([cli,cmd,path,"--input",f],capture_output=True,timeout=20) for cmd,path in [("run",j),("run-text",t)]]
  assert all(r.returncode==0 for r in rr),[r.stderr for r in rr]
  assert rr[0].stdout==rr[1].stdout and json.loads(rr[0].stdout)=={"report":want},(name,rr[0].stdout,want)
  count+=1
 for case in range(12):
  n=rng.randrange(1,9);scale=hi
  scores=[rng.choice([0,1,hi//2,hi]) for _ in range(n)];actual=[bool(rng.randrange(2)) for _ in scores];global_rate=mean(actual)
  rel,res=F(0),F(0)
  for s in set(scores):
   group=[a for score,a in zip(scores,actual) if score==s];freq=F(len(group),n);obs=mean(group)
   rel+=freq*(F(s,scale)-obs)**2;res+=freq*(obs-global_rate)**2
  unc=global_rate*(1-global_rate);brier=mean([(F(s,scale)-a)**2 for s,a in zip(scores,actual)])
  assert brier==rel-res+unc
  test("binary_brier_decomposition_int",{"rows":"records","scale":"int64"},{"rows":[{"score":s,"actual":a} for s,a in zip(scores,actual)],"scale":scale},
       {"count":n,"groups":len(set(scores)),"positive_count":sum(actual),"brier":rat(brier),"reliability":rat(rel),"resolution":rat(res),"uncertainty":rat(unc)})
  a=[rng.choice([lo,hi,-1,0,1]) for _ in range(n)];b=[rng.choice([lo,hi,-1,0,1]) for _ in range(n)];rows=[{"left":x,"right":y} for x,y in zip(a,b)]
  raw=[y-x for x,y in zip(a,b)];diff=[v for v in raw if v];m=len(diff);signs=list(product([-1,1],repeat=m))
  hits=sum(abs(sum(s*abs(v) for s,v in zip(sign,diff)))>=abs(sum(diff)) for sign in signs)
  test("paired_swap_test_int",{"rows":"records"},{"rows":rows},{"nonzero":m,"zeros":n-m,"observed_sum":str(sum(diff)),"assignments":len(signs),"extreme_assignments":hits,"two_sided_p":rat(F(hits,len(signs)))})
  ranks=[1+sum(abs(w)<abs(v) for w in diff)+sum(abs(w)<=abs(v) for w in diff) for v in diff]
  positive=sum(r for r,v in zip(ranks,diff) if v>0);negative=sum(r for r,v in zip(ranks,diff) if v<0)
  hits=sum(abs(sum(s*r for s,r in zip(sign,ranks)))>=abs(positive-negative) for sign in signs)
  test("wilcoxon_signed_rank_exact_int",{"rows":"records"},{"rows":rows},{"nonzero":m,"zeros":n-m,"positive_rank_twice":positive,"negative_rank_twice":negative,"assignments":str(len(signs)),"extreme_assignments":str(hits),"two_sided_p":rat(F(hits,len(signs)))})
  a,b,c,d=[rng.randrange(0,10) for _ in range(4)]
  if not a+b+c+d:a=1
  table=dict(a=a,b=b,c=c,d=d);total=a+b+c+d;r1=a+b;r2=c+d;c1=a+c
  prob=lambda x:F(comb(r1,x)*comb(r2,c1-x),comb(total,c1))
  weights=[prob(x) for x in range(max(0,c1-r2),min(r1,c1)+1)];op=prob(a)
  test("fisher_exact_2x2",{"table":"object"},{"table":table},{"total":total,"possible_tables":len(weights),"observed_probability":rat(op),"two_sided_p":rat(sum(w for w in weights if w<=op))})
  strata=[table,dict(a=hi,b=1,c=rng.randrange(3),d=hi)];num=sum(F(q["a"]*q["d"],sum(q.values())) for q in strata);den=sum(F(q["b"]*q["c"],sum(q.values())) for q in strata)
  test("mantel_haenszel_odds_ratio_int",{"strata":"records"},{"strata":strata},{"strata":len(strata),"weighted_cross_ad":rat(num),"weighted_cross_bc":rat(den),"odds_ratio":rat(num/den if den else None)})
  x=rng.sample(list("abcdefghijk"),n);y=rng.sample(list("abcdefghijk"),n);k=rng.randrange(1,n+1);persistence=F(2,3)
  weights=[persistence**i for i in range(k)];prefix=[F(len(set(x[:i])&set(y[:i])),i) for i in range(1,k+1)]
  test("rank_prefix_overlap",{"left":"array","right":"array","depth":"int64","persistence":"int64","scale":"int64"},{"left":x,"right":y,"depth":k,"persistence":2,"scale":3},
       {"depth":k,"shared_at_depth":len(set(x[:k])&set(y[:k])),"weighted_prefix_overlap":rat(sum(w*v for w,v in zip(weights,prefix))/sum(weights))})
  units=[{"ratings":[rng.choice([None,0,1,2]) for _ in range(rng.randrange(0,6))]} for _ in range(n)]
  full=[[v for v in u["ratings"] if v is not None] for u in units];usable=[v for v in full if len(v)>1];ratings=[v for unit in usable for v in unit]
  if ratings:
   do=sum(F(sum(a!=b for a,b in permutations(unit,2)),len(unit)-1) for unit in usable)/len(ratings)
   de=mean([int(a!=b) for a,b in permutations(ratings,2)]);alpha=1-do/de if de else None
  else:do=de=alpha=None
  test("nominal_alpha_int",{"units":"records","class_count":"int64"},{"units":units,"class_count":3},{"units":n,"used_units":len(usable),"usable_ratings":len(ratings),"observed_disagreement":rat(do),"expected_disagreement":rat(de),"alpha":rat(alpha)})
 print(f"{count} exact synthetic Fraction/enumeration cases, both DSL")
