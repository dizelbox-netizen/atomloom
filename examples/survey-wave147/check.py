import itertools as it, math, json, subprocess, sys, tempfile
from fractions import Fraction as F
from pathlib import Path
P=Path(__file__).resolve().parent
OPS=[('pps','design.successive_pps_subset_law_int',{'weights':'array','count':'int64'},'w147PPS'),('pivotal','design.ordered_pivotal_subset_law_int',{'denominator':'int64','inclusion_numerators':'array'},'w147Pivotal'),('quota','design.uniform_joint_quota_subset_law_int',{'unit_count':'int64','count':'int64','quotas':'array'},'w147Quota'),('union','design.independent_overlapping_frame_srs_union_law_int',{'unit_count':'int64','frame_a':'int64','frame_b':'int64','count_a':'int64','count_b':'int64'},'w147DualFrame'),('ratio','metrics.finite_design_hajek_ratio_distribution_int',{'unit_count':'int64','mask_weights':'array','auxiliary':'array','values':'array'},'w147Ratio'),('worst','metrics.finite_design_ht_box_maximum_variance_int',{'unit_count':'int64','mask_weights':'array','bounds':'array'},'w147Worst'),('exchange','design.audit_finite_subset_law_group_exchangeability_int',{'unit_count':'int64','mask_weights':'array','groups':'array'},'w147Exchange'),('response','design.independent_nonresponse_thinned_subset_law_int',{'unit_count':'int64','mask_weights':'array','denominator':'int64','response_numerators':'array'},'w147Response')]
def wire(x):
 if isinstance(x,F):return str(x)
 if isinstance(x,(list,tuple)):return [wire(y) for y in x]
 if isinstance(x,dict):return {k:wire(v) for k,v in x.items()}
 return x
def members(s,n):return [i for i in range(n) if s>>i&1]
def mask(a):return sum(1<<i for i in a)
def profile(p,n):
 assert sum(p)==1;return wire(dict(mask_mass=p,first_inclusion=[sum((v for s,v in enumerate(p) if s>>i&1),F(0)) for i in range(n)],joint_inclusion=[[sum((v for s,v in enumerate(p) if s>>i&1 and s>>j&1),F(0)) for j in range(n)] for i in range(n)]))
def pps(d):
 w=d['weights'];n=len(w);p=[F(0)]*(1<<n)
 for X in it.permutations(range(n),d['count']):
  rem=sum(w);v=F(1)
  for x in X:v*=F(w[x],rem);rem-=w[x]
  p[mask(X)]+=v
 return profile(p,n)
def pivotal(d):
 n=len(d['inclusion_numerators']);a=tuple(F(x,d['denominator']) for x in d['inclusion_numerators']);p=[F(0)]*(1<<n)
 # Enumerate pair transfers by two feasible endpoints along line (x+t,y-t).
 def go(a,w):
  ids=[i for i,x in enumerate(a) if 0<x<1]
  if not ids:p[mask(i for i,x in enumerate(a) if x)]+=w;return
  i,j=ids[:2];x,y=a[i],a[j];lo=max(-x,y-1);hi=min(1-x,y)
  for delta,prob in [(lo,hi/(hi-lo)),(hi,-lo/(hi-lo))]:
   b=list(a);b[i]+=delta;b[j]-=delta;go(tuple(b),w*prob)
 go(a,F(1));z=profile(p,n);assert list(map(F,z['first_inclusion']))==list(a);return z
def quota(d):
 n=d['unit_count'];S=[mask(X) for X in it.combinations(range(n),d['count']) if all(lo<=sum(bool(m>>i&1) for i in X)<=hi for m,lo,hi in d['quotas'])]
 if not S:return dict(feasible=False,support_count=0,design=None)
 return dict(feasible=True,support_count=len(S),design=profile([F(int(s in S),len(S)) for s in range(1<<n)],n))
def union(d):
 n=d['unit_count'];A=list(it.combinations(members(d['frame_a'],n),d['count_a']));B=list(it.combinations(members(d['frame_b'],n),d['count_b']));p=[F(0)]*(1<<n)
 for x,y in it.product(A,B):p[mask(set(x)|set(y))]+=F(1,len(A)*len(B))
 return profile(p,n)
def law(d):
 w=d['mask_weights'];return [F(v,sum(w)) for v in w]
def ratio(d):
 n=d['unit_count'];p=law(d);pi=list(map(F,profile(p,n)['first_inclusion']));x,y=d['auxiliary'],d['values'];truth=F(sum(y),sum(x));rows=[];defined=F(0);bias=mse=F(0)
 for s,w in enumerate(p):
  if not w:continue
  ids=members(s,n);den=sum((F(x[i])/pi[i] for i in ids),F(0));est=sum((F(y[i])/pi[i] for i in ids),F(0))/den if den else None
  if est is not None:defined+=w;bias+=w*(est-truth);mse+=w*(est-truth)**2
  rows.append(dict(mask=s,mass=w,estimate=est))
 return wire(dict(population_ratio=truth,defined_mass=defined,undefined_mass=1-defined,conditional_bias=bias/defined if defined else None,conditional_mse=mse/defined if defined else None,rows=rows))
def worst(d):
 n=d['unit_count'];p=law(d);pi=list(map(F,profile(p,n)['first_inclusion']));best=None;bm=None;bw=None
 for s in range(1<<n):
  y=[v[(s>>i)&1] for i,v in enumerate(d['bounds'])];z=sum((w*(sum((F(y[i])/pi[i] for i in members(k,n)),F(0))-sum(y))**2 for k,w in enumerate(p)),F(0))
  if best is None or z>best:best,bm,bw=z,s,y
 return wire(dict(maximum_variance=best,upper_endpoint_mask=bm,witness=bw))
def exchange(d):
 n=d['unit_count'];p=law(d);g=d['groups']
 for i,j in it.combinations(range(n),2):
  if g[i]!=g[j]:continue
  for s in range(1<<n):
   X=set(members(s,n));Y={j if x==i else i if x==j else x for x in X};t=mask(Y)
   if p[s]!=p[t]:return wire(dict(invariant=False,witness=dict(left=i,right=j,mask=s,swapped_mask=t,mass=p[s],swapped_mass=p[t])))
 return dict(invariant=True,witness=None)
def response(d):
 n=d['unit_count'];p=law(d);r=[F(x,d['denominator']) for x in d['response_numerators']];q=[F(0)]*(1<<n)
 for s,w in enumerate(p):
  if not w:continue
  X=members(s,n)
  for yes in it.product((0,1),repeat=len(X)):
   t=mask(i for i,v in zip(X,yes) if v);q[t]+=w*math.prod(r[i] if v else 1-r[i] for i,v in zip(X,yes))
 z=profile(q,n);z['response_count_mass']=wire([sum((w for s,w in enumerate(q) if s.bit_count()==k),F(0)) for k in range(n+1)]);return z
REF=[pps,pivotal,quota,union,ratio,worst,exchange,response]
def fixture():
 return [dict(weights=[1,2,3],count=2),dict(denominator=5,inclusion_numerators=[2,3,5]),dict(unit_count=4,count=2,quotas=[[3,1,1],[5,0,1]]),dict(unit_count=3,frame_a=3,frame_b=6,count_a=1,count_b=1),dict(unit_count=3,mask_weights=[1,1,1,0,1,2,0,1],auxiliary=[0,1,3],values=[-2,5,4]),dict(unit_count=3,mask_weights=[1,1,1,0,1,2,0,1],bounds=[[-2,3],[0,2],[-1,1]]),dict(unit_count=3,mask_weights=[1,1,1,0,1,2,0,1],groups=[0,0,1]),dict(unit_count=3,mask_weights=[1,1,1,0,1,2,0,1],denominator=3,response_numerators=[0,1,3])]
def cases():
 for i,w in enumerate(fixture()):yield i,w
 for w in it.product((1,2),repeat=3):
  for k in range(4):yield 0,dict(weights=list(w),count=k)
 for a in it.product(range(4),repeat=3):
  if sum(a)%3==0:yield 1,dict(denominator=3,inclusion_numerators=list(a))
 for m in range(8):
  for k in range(4):yield 2,dict(unit_count=3,count=k,quotas=[[m,0,min(1,m.bit_count())]])
 for a,b in it.product(range(8),repeat=2):yield 3,dict(unit_count=3,frame_a=a,frame_b=b,count_a=min(1,a.bit_count()),count_b=min(1,b.bit_count()))
 for w in ([1,1,1,1],[0,2,3,0],[0,0,0,1],[2,0,1,1]):
  for x in ([0,1],[1,2]):yield 4,dict(unit_count=2,mask_weights=w,auxiliary=x,values=[-2,5])
  for b in ([[0,1],[-1,2]],[[-2,-2],[0,0]],[[2,4],[-3,-1]]):yield 5,dict(unit_count=2,mask_weights=w,bounds=b)
  for g in ([0,0],[0,1]):yield 6,dict(unit_count=2,mask_weights=w,groups=g)
  for r in it.product(range(3),repeat=2):yield 7,dict(unit_count=2,mask_weights=w,denominator=2,response_numerators=list(r))
def refusals():
 for i,d in enumerate(fixture()):
  x=d.copy();x[next(iter(x))]=True;yield i,x
 yield 0,dict(weights=[0,1],count=1);yield 1,dict(denominator=3,inclusion_numerators=[1,1]);yield 2,dict(unit_count=2,count=1,quotas=[[1,1,0]]);yield 3,dict(unit_count=2,frame_a=1,frame_b=2,count_a=2,count_b=1);yield 4,dict(unit_count=2,mask_weights=[0,1,0,0],auxiliary=[1,1],values=[1,2]);yield 5,dict(unit_count=2,mask_weights=[1,1,1,1],bounds=[[3,2],[0,1]]);yield 6,dict(unit_count=2,mask_weights=[0,0,0,0],groups=[0,1]);yield 7,dict(unit_count=2,mask_weights=[1,1,1,1],denominator=2,response_numerators=[3,1]);yield 0,dict(weights=[1]*11,count=1)
def examples():
 input={};ports={};steps=[];outputs={};expected={};text='loom 1;\nformula survey_wave147;\n'
 for (name,op,pp,_),d,f in zip(OPS,fixture(),REF):
  bind={}
  for k,t in pp.items():q=name+'_'+k;ports[q]=t;input[q]=d[k];text+=f'input {q}: {t};\n';bind[k]={'ref':'inputs.'+q}
  steps.append(dict(id=name,use=op+'@1.0.0',**{'with':bind}));outputs[name]={'ref':'steps.'+name};expected[name]=f(d)
 for name,op,pp,_ in OPS:text+=f'let {name} = {op}@1.0.0('+', '.join(k+'=$inputs.'+name+'_'+k for k in pp)+');\n'
 for name,_,_,_ in OPS:text+=f'output {name} = $steps.{name};\n'
 return input,dict(schema=1,name='survey_wave147',inputs=ports,steps=steps,outputs=outputs),text,expected
def exact(a,b):
 assert type(a)==type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:exact(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):exact(x,y)
 else:assert a==b,(a,b)
def main():
 inp,formula,loom,out=examples()
 if sys.argv[1:]==['--write-fixtures']:
  for k,v in [('input.json',inp),('formula.json',formula),('expected.json',out)]:(P/k).write_text(json.dumps(v,indent=2)+'\n')
  (P/'formula.loom').write_text(loom);return
 exact(inp,json.loads((P/'input.json').read_text()));exact(formula,json.loads((P/'formula.json').read_text()));exact(out,json.loads((P/'expected.json').read_text()));assert loom==(P/'formula.loom').read_text()
 tests=[(i,d,REF[i](d)) for i,d in cases()];print(f'oracle-only {len(tests)} finite positives + bundle; native {len(tests)}/{len(list(refusals()))} planned')
 if sys.argv[1:]==['--oracle-only']:return
 exe=str(Path(sys.argv[1]).resolve(strict=True))
 def call(*args):return subprocess.run([exe,*map(str,args)],capture_output=True,timeout=60)
 a=call('run-text',P/'formula.loom','--input',P/'input.json');b=call('run',P/'formula.json','--input',P/'input.json');assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout;exact(json.loads(a.stdout),out)
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);j=p/'formula.json';l=p/'formula.loom';i=p/'input.json'
  for ix,d,w,bad in [(x,y,z,False) for x,y,z in tests]+[(x,y,None,True) for x,y in refusals()]:
   name,op,pp,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='survey147_'+name,inputs=pp,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in pp}})],outputs=dict(result=dict(ref='steps.result')))));l.write_text('loom 1; formula survey147_'+name+'; '+''.join('input '+k+': '+v+'; ' for k,v in pp.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in pp)+'); output result=$steps.result;\n');i.write_text(json.dumps(d));a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print('native dual DSL PASS')
if __name__=='__main__':main()
