"""Exact rank evidence oracles via direct pair and average-rank enumeration."""
from fractions import Fraction as F
from itertools import combinations
from pathlib import Path
import json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1718);lo,hi=-(1<<63),(1<<63)-1
names=["metrics.brunner_munzel_statistic_squared_int","metrics.kruskal_wallis_rank_statistic_int","metrics.fleiss_kappa_int","metrics.page_ordered_rank_statistic_int","metrics.jonckheere_terpstra_ordered_int","metrics.quade_matched_rank_statistic_int"]
ports=[dict(left="array",right="array"),dict(groups="array"),dict(counts="array"),dict(blocks="array"),dict(groups="array"),dict(blocks="array")]
def rat(x):return dict(numerator=str(F(x).numerator),denominator=str(F(x).denominator))
def mean(a):return F(sum(a),len(a))
def var(a):return sum((x-mean(a))**2 for x in a)/(len(a)-1)
def sign(x):return (x>0)-(x<0)
def comp(x,y):return F(1) if y>x else F(1,2) if y==x else F()
def brunner(a,b):
 p=[mean([comp(x,y) for y in b]) for x in a];q=[mean([comp(x,y) for x in a]) for y in b];e=mean(p);v,w=var(p),var(q);s,t=v/len(a),w/len(b);se=s+t;delta=e-F(1,2)
 return dict(effect=rat(e),direction=sign(delta),left_placement_variance=rat(v),right_placement_variance=rat(w),standard_error_squared=rat(se),statistic_squared=rat(delta**2/se) if se else None,degrees_freedom=rat(se**2/(s*s/(len(a)-1)+t*t/(len(b)-1))) if se else None)
def ranks(a):return [F(sum(y<x for y in a))+F(sum(y==x for y in a)+1,2) for x in a]
def kruskal(a):
 pooled=[x for r in a for x in r];rs=ranks(pooled);n=len(rs);groups=[];start=0;between=F()
 for r in a:
  q=rs[start:start+len(r)];start+=len(r);groups.append(dict(count=len(r),rank_sum=rat(sum(q))));between+=len(q)*(mean(q)-mean(rs))**2
 rankvar=sum((x-mean(rs))**2 for x in rs);correction=rankvar/F(n*(n*n-1),12)
 return dict(degrees_freedom=len(a)-1,tie_correction=rat(correction),statistic=rat((n-1)*between/rankvar) if rankvar else None,groups=groups)
def fleiss(a):
 n=len(a);r=sum(a[0]);p=[F(sum(c),n*r) for c in zip(*a)];agree=[F(sum(x*(x-1)//2 for x in row),r*(r-1)//2) for row in a];o=mean(agree);e=sum(x*x for x in p)
 return dict(raters_per_item=str(r),item_agreements=list(map(rat,agree)),category_proportions=list(map(rat,p)),observed_agreement=rat(o),expected_agreement=rat(e),kappa=rat((o-e)/(1-e)) if e!=1 else None)
def page(a):
 n,k=len(a),len(a[0]);s=list(map(sum,zip(*(ranks(r) for r in a))));return dict(blocks=n,treatments=k,rank_sums=list(map(rat,s)),statistic=rat(sum((i+1)*v for i,v in enumerate(s))),null_expected=rat(n*F(k+1,2)*sum(range(1,k+1))))
def jt(a):
 signs=[sign(y-x) for r,q in combinations(a,2) for x in r for y in q];g,t,l=signs.count(1),signs.count(0),signs.count(-1)
 return dict(concordant=g,tied=t,discordant=l,pairs=len(signs),statistic=rat(g+F(t,2)),null_expected=rat(F(len(signs),2)))
def quade(a):
 n,k=len(a),len(a[0]);w=ranks([max(r)-min(r) for r in a]);q=[[v*(x-F(k+1,2)) for x in ranks(r)] for r,v in zip(a,w)];s=list(map(sum,zip(*q)));t=sum(x*x for r in q for x in r);b=sum(x*x for x in s)/n;e=sum((x-s[j]/n)**2 for r in q for j,x in enumerate(r))
 return dict(weighted_rank_sums=list(map(rat,s)),ss_total=rat(t),ss_treatments=rat(b),ss_error=rat(e),df_treatment=k-1,df_error=(n-1)*(k-1),statistic=rat((n-1)*b/e) if e else None)
with tempfile.TemporaryDirectory() as tmp:
 p=Path(tmp);count=refusals=0
 def run(i,inp,reject=False):
  global count,refusals
  op=names[i]+"@1.0.0";ps=ports[i];j=p/"f.json";t=p/"f.loom";q=p/"in.json"
  j.write_text(json.dumps({"schema":1,"name":"probe","inputs":ps,"steps":[{"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in ps}}],"outputs":{"report":{"ref":"steps.r"}}}))
  t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ps.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ps)+");\noutput report=$steps.r;\n")
  q.write_text(json.dumps(inp));rs=[subprocess.run([cli,c,path,"--input",q],capture_output=True,timeout=20) for c,path in (("run",j),("run-text",t))]
  if reject:
   assert all(r.returncode and not r.stdout.strip() for r in rs),(i,inp,rs);refusals+=1;return
  assert all(not r.returncode for r in rs),(i,inp,[r.stderr for r in rs]);assert rs[0].stdout==rs[1].stdout;count+=1;return json.loads(rs[0].stdout)["report"]
 for _ in range(16):
  a,b=[rng.choices([lo,hi,-1,0,1],k=rng.randrange(2,9)) for _ in range(2)];assert run(0,dict(left=a,right=b))==brunner(a,b)
  a=[rng.choices([lo,hi,-1,0,1],k=rng.randrange(1,7)) for _ in range(rng.randrange(2,6))];assert run(1,dict(groups=a))==kruskal(a);assert run(4,dict(groups=a))==jt(a)
  n,k,r=rng.randrange(2,7),rng.randrange(2,6),rng.randrange(2,10);a=[]
  for i in range(n):q=rng.choices(range(k),k=r);a.append([q.count(j) for j in range(k)])
  assert run(2,dict(counts=a))==fleiss(a)
  n,k=rng.randrange(2,8),rng.randrange(3,7);a=[rng.choices([lo,hi,-1,0,1],k=k) for _ in range(n)];assert run(3,dict(blocks=a))==page(a);assert run(5,dict(blocks=a))==quade(a)
 a,b=[hi]*256,[lo]*256;assert run(0,dict(left=a,right=b))==brunner(a,b)
 a=[[i]*64 for i in range(16)];assert run(1,dict(groups=a))==kruskal(a);assert run(4,dict(groups=a))==jt(a)
 a=[[hi]*16 for _ in range(128)];assert run(2,dict(counts=a))==fleiss(a)
 a=[[hi]*16 for _ in range(128)];assert run(3,dict(blocks=a))==page(a);assert run(5,dict(blocks=a))==quade(a)
 for i,inp in [(0,dict(left=[1],right=[2,3])),(0,dict(left=[1]*257,right=[2,3])),(1,dict(groups=[[1,2]])),(1,dict(groups=[[1]*65,[1]])),(2,dict(counts=[[1,0],[1,0]])),(2,dict(counts=[[1,1],[1,2]])),(2,dict(counts=[[1,-1],[1,1]])),(3,dict(blocks=[[1,2],[2,1]])),(3,dict(blocks=[[1]*17]*2)),(4,dict(groups=[[1],[]])),(4,dict(groups=[[1]])),(5,dict(blocks=[[1,2,3],[1,2]])),(5,dict(blocks=[[1,2,3]])),(5,dict(blocks=[[1,2,3]]*129))]:run(i,inp,True)
 print(f"{count} exact, {refusals} whole refusals, both DSL forms")
