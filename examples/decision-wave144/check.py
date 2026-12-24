import itertools,random,json,subprocess,sys,tempfile,math
from fractions import Fraction as F
from functools import lru_cache
from pathlib import Path
P=Path(__file__).resolve().parent
OPS=[('induce', 'optimization.minimum_cost_bounded_depth_binary_decision_tree_int', {'features': 'int64', 'classes': 'int64', 'rows': 'array', 'max_depth': 'int64', 'node_penalty': 'int64'}, 'f144Induce'), ('prune', 'optimization.optimal_declared_tree_cost_complexity_pruning_grid_int', {'nodes': 'array', 'alphas': 'array'}, 'f144Prune'), ('disagreement', 'metrics.exact_decision_tree_pair_disagreement_box_counts_int', {'model': 'object'}, 'f144Disagreement'), ('votes', 'metrics.finite_decision_ensemble_vote_margin_profile_int', {'model': 'object'}, 'f144Profile'), ('shapley', 'metrics.finite_decision_ensemble_vote_share_shapley_int', {'model': 'object', 'point': 'array', 'target_class': 'int64', 'weights': 'array'}, 'f144Shapley'), ('certificates', 'logic.minimum_feature_fixing_decision_ensemble_certificates_int', {'model': 'object', 'point': 'array'}, 'f144Certificates'), ('counter', 'optimization.minimum_weighted_l1_finite_decision_ensemble_target_points_int', {'model': 'object', 'point': 'array', 'target_class': 'int64', 'weights': 'array'}, 'f144Counter'), ('monotone', 'metrics.audit_finite_ordinal_decision_ensemble_monotonicity_int', {'model': 'object', 'directions': 'array'}, 'f144Monotone'), ('subset', 'optimization.minimum_cost_finite_ensemble_winner_preserving_subset_int', {'model': 'object', 'costs': 'array'}, 'f144Subset'), ('decision_list', 'optimization.minimum_cost_ordered_finite_equality_decision_list_int', {'domains': 'array', 'classes': 'int64', 'rows': 'array', 'rules': 'array', 'max_rules': 'int64'}, 'f144DecisionList'), ('leaf_regions', 'metrics.exact_decision_tree_leaf_box_reachability_int', {'model': 'object'}, 'f144LeafRegions')]
def wire(x):
 if isinstance(x,F):return str(x)
 if isinstance(x,(tuple,list)):return [wire(v) for v in x]
 if isinstance(x,dict):return {k:wire(v) for k,v in x.items()}
 return x
def grid(ds):return itertools.product(*(range(a,b+1) for a,b in ds))
def leaf(t,x,i=0):
 q=t['nodes'][i]
 return (i,q[1]) if q[0]=='leaf' else leaf(t,x,q[3] if x[q[1]]<=q[2] else q[4])
def votes(m,x,ids=None):
 if ids is None:ids=range(len(m['trees']))
 v=[0]*m['classes']
 for i in ids:
  t=m['trees'][i];v[leaf(t,x)[1]]+=t['weight']
 return v
def winner(m,x,ids=None):
 v=votes(m,x,ids);return v.index(max(v))
def induce(d):
 n,k=d['features'],d['classes'];rows=d['rows']
 # Enumerate all bounded binary trees on the remaining row IDs, including every leaf class.
 @lru_cache(None)
 def alltrees(ids,depth):
  out=[]
  for cl in range(k):
   err=sum(rows[i][2] for i in ids if rows[i][1]!=cl);out.append((err,err,1,dict(class_=cl),(-1,cl)))
  if depth:
   for f in range(n):
    a=tuple(i for i in ids if rows[i][0][f]==0);b=tuple(i for i in ids if rows[i][0][f]==1)
    if not a or not b:continue
    for x,y in itertools.product(alltrees(a,depth-1),alltrees(b,depth-1)):
     out.append((x[0]+y[0]+d['node_penalty'],x[1]+y[1],1+x[2]+y[2],dict(feature=f,zero=x[3],one=y[3]),(f,x[4],y[4])))
  return out
 def norm(q):return {'class':q['class_']} if 'class_' in q else dict(feature=q['feature'],zero=norm(q['zero']),one=norm(q['one']))
 a=min(alltrees(tuple(range(len(rows))),d['max_depth']),key=lambda x:(x[0],x[2],x[4]))
 return dict(objective=a[0],weighted_errors=a[1],nodes=a[2],tree=norm(a[3]))
def prune(d):
 ns=d['nodes']
 def cuts(i):
  v,l,r=ns[i];out=[(v,(i,))]
  if l>=0:
   out.extend((a+b,x+y) for (a,x),(b,y) in itertools.product(cuts(l),cuts(r)))
  return out
 out=[]
 for a in map(F,d['alphas']):
  risk,leaves=min(cuts(0),key=lambda q:(q[0]+a*len(q[1]),len(q[1]),q[1]));out.append(dict(alpha=a,risk=risk,leaves=len(leaves),objective=risk+a*len(leaves),terminal_nodes=leaves))
 return wire(dict(profiles=out))
def disagreement(d):
 m=d['model'];k=m['classes'];counts=[[0]*k for i in range(k)];total=0
 for x in grid(m['domains']):
  a,b=(leaf(t,x)[1] for t in m['trees']);counts[a][b]+=1;total+=1
 return dict(counts=[[str(x) for x in r] for r in counts],disagreement_count=str(sum(counts[i][j] for i in range(k) for j in range(k) if i!=j)),total_count=str(total))
def profile(d):
 m=d['model'];k=m['classes'];counts=[0]*k;first=[None]*k;mg={};ties=0
 for x in grid(m['domains']):
  v=votes(m,x);w=v.index(max(v));r=sorted(v);margin=r[-1]-r[-2];counts[w]+=1
  if first[w] is None:first[w]=x
  mg[margin]=mg.get(margin,0)+1;ties+=int(margin==0)
 return wire(dict(winner_counts=counts,first_winner_points=first,margin_counts=[dict(margin=k,count=v) for k,v in sorted(mg.items())],ties=ties))
def shapley(d):
 m=d['model'];p=d['point'];n=len(p);weights=d['weights'];target=d['target_class'];total=sum(t['weight'] for t in m['trees'])
 @lru_cache(None)
 def value(mask):
  ds=[(x,x) if mask>>i&1 else m['domains'][i] for i,x in enumerate(p)];num,den=0,0
  for x in grid(ds):
   w=math.prod(weights[i][x[i]-m['domains'][i][0]] for i in range(n) if not mask>>i&1);den+=w;num+=w*votes(m,x)[target]
  return F(num,den*total)
 # independent Shapley expectation over all feature permutations, not factorial subset formula
 phi=[F(0)]*n
 for order in itertools.permutations(range(n)):
  s=0
  for i in order:phi[i]+=value(s|1<<i)-value(s);s|=1<<i
 phi=[x/math.factorial(n) for x in phi];assert sum(phi)==value((1<<n)-1)-value(0)
 return wire(dict(baseline=value(0),point_vote_share=value((1<<n)-1),shapley=phi,coalition_values_mask_order=[value(x) for x in range(1<<n)]))
def certificates(d):
 m=d['model'];p=d['point'];n=len(p);w=winner(m,p)
 for k in range(n+1):
  out=[]
  for f in itertools.combinations(range(n),k):
   ds=[(p[i],p[i]) if i in f else a for i,a in enumerate(m['domains'])]
   if all(winner(m,x)==w for x in grid(ds)):out.append(f)
  if out:return wire(dict(winner=w,minimum_features=k,certificates_mask_order=sorted(out,key=lambda q:sum(1<<i for i in q))))
def counter(d):
 m=d['model'];p=d['point'];w=d['weights'];a=[(sum(abs(x-y)*z for x,y,z in zip(q,p,w)),q) for q in grid(m['domains']) if winner(m,q)==d['target_class']]
 if not a:return dict(minimum_cost=None,count=0,first_points=[],truncated_witnesses=False)
 k=min(x for x,_ in a);pts=[q for x,q in a if x==k];return wire(dict(minimum_cost=k,count=len(pts),first_points=pts[:64],truncated_witnesses=len(pts)>64))
def monotone(d):
 m=d['model'];n=len(m['domains']);counts=[0]*n;tested=[0]*n;first=[None]*n
 # independent axis fibers, then lex-min violation witnesses.
 for j,dr in enumerate(d['directions']):
  if not dr:continue
  ds=list(m['domains']);lo,hi=ds[j];ds[j]=[lo,lo];bad=[]
  for raw in grid(ds):
   for v in range(lo,hi):
    x=list(raw);y=list(raw);x[j]=v;y[j]=v+1;a,b=winner(m,x),winner(m,y);tested[j]+=1
    if (b-a)*dr<0:bad.append((x,y,a,b))
  counts[j]=len(bad)
  if bad:x,y,a,b=min(bad);first[j]=dict(lower=x,upper=y,lower_class=a,upper_class=b)
 return dict(tested_adjacent_pairs=tested,violation_counts=counts,first_violations=first)
def subset(d):
 m=d['model'];n=len(m['trees']);pts=list(grid(m['domains']));w=[winner(m,x) for x in pts];a=[]
 for k in range(1,n+1):
  for ids in itertools.combinations(range(n),k):
   if all(winner(m,x,ids)==q for x,q in zip(pts,w)):a.append((sum(d['costs'][i] for i in ids),sum(1<<i for i in ids),ids))
 best,_,ids=min(a);return wire(dict(minimum_cost=best,retained=ids,optimal_subset_count=sum(x==best for x,_,_ in a),checked_points=len(pts)))
def decision_list(d):
 rows=d['rows'];rules=d['rules'];k=d['classes'];best=None
 # complete permutations including redundant rules; nonnegative costs and
 # shortest tie rule imply they will not win.
 for l in range(min(d['max_rules'],len(rules))+1):
  for ids in itertools.permutations(range(len(rules)),l):
   cost=sum(rules[i][2] for i in ids)
   for cl in range(k):
    err=0
    for x,y,w in rows:
     pred=next((rules[i][1] for i in ids if all(x[f]==a for f,a in rules[i][0])),cl)
     err+=w*int(pred!=y)
    q=(err+cost,l,ids,cl,err)
    if best is None or q<best:best=q
 return wire(dict(objective=best[0],weighted_errors=best[4],rule_ordinals=best[2],default_class=best[3]))
def leaf_regions(d):
 m=d['model'];t=m['trees'][0];observed={}
 for x in grid(m['domains']):
  i,k=leaf(t,x);observed.setdefault(i,[]).append(x)
 rows=[]
 for i,n in enumerate(t['nodes']):
  if n[0]!='leaf':continue
  p=observed.get(i,[]);box=[[min(v),max(v)] for v in zip(*p)] if p else None
  if box:assert len(p)==math.prod(b-a+1 for a,b in box)
  rows.append(dict(leaf=i,**{'class':n[1]},box=box,count=str(len(p))))
 return dict(leaves=rows,total_count=str(math.prod(b-a+1 for a,b in m['domains'])))
REF=[induce,prune,disagreement,profile,shapley,certificates,counter,monotone,subset,decision_list,leaf_regions]
def tree(feature=0,threshold=1,low=0,high=1,weight=1):return dict(weight=weight,nodes=[['split',feature,threshold,1,2],['leaf',low],['leaf',high]])
def m2():return dict(domains=[[0,2],[0,2]],classes=3,trees=[tree(0,1,0,2,2),tree(1,0,1,2,1)])
def m3():
 m=m2();m['trees'].append(tree(1,1,2,1,1));return m
def binary_rows():return [[[a,b],int(a!=b),1+(a+b)%2] for a,b in itertools.product(range(2),repeat=2)]
def fixture():
 return [
 dict(features=2,classes=2,rows=binary_rows(),max_depth=2,node_penalty=1),
 dict(nodes=[[8,1,2],[4,3,4],[1,-1,-1],[0,-1,-1],[1,-1,-1]],alphas=[0,1,2,3,'3/2']),
 dict(model=m2()),
 dict(model=m3()),
 dict(model=m3(),point=[2,1],target_class=2,weights=[[1,0,3],[2,1,1]]),
 dict(model=m3(),point=[2,1]),
 dict(model=m3(),point=[0,0],target_class=2,weights=[2,1]),
 dict(model=m3(),directions=[1,-1]),
 dict(model=m3(),costs=[2,1,3]),
 dict(domains=[[0,1],[0,1]],classes=2,rows=binary_rows(),rules=[[[[0,0],[1,1]],1,1],[[[0,1],[1,0]],1,1],[[[0,1]],0,0],[[],0,2]],max_rules=3),
 dict(model=dict(domains=[[0,2],[0,2]],classes=3,trees=[dict(weight=1,nodes=[['split',0,0,1,2],['split',0,1,3,4],['leaf',2],['leaf',0],['leaf',1]])]))]
def cases():
 yield from enumerate(fixture())
 r=random.Random(144)
 for _ in range(9):
  d=fixture()[0];d['rows']=[[[a,b],r.randrange(2),r.randrange(1,4)] for a,b in itertools.product(range(2),repeat=2)];d['node_penalty']=r.randrange(4);yield 0,d
  d=fixture()[1];d['nodes'][0][0]=r.randrange(9);d['nodes'][1][0]=r.randrange(6);d['alphas']=[0,r.randrange(5),str(F(r.randrange(5),2))];yield 1,d
  d=fixture()[2];d['model']['trees'][1]=tree(1,r.randrange(-1,4),r.randrange(3),r.randrange(3),1);yield 2,d
  m=m3()
  for t in m['trees']:t['weight']=r.randrange(1,5);t['nodes'][0][2]=r.randrange(-1,4);t['nodes'][1][1]=r.randrange(3);t['nodes'][2][1]=r.randrange(3)
  yield 3,dict(model=m)
  p=[r.randrange(3),r.randrange(3)];yield 4,dict(model=m,point=p,target_class=r.randrange(3),weights=[[0,1,2],[1,2,0]])
  yield 5,dict(model=m,point=p)
  yield 6,dict(model=m,point=p,target_class=r.randrange(3),weights=[r.randrange(3),r.randrange(3)])
  yield 7,dict(model=m,directions=[r.randrange(-1,2),r.randrange(-1,2)])
  yield 8,dict(model=m,costs=[r.randrange(4) for j in range(3)])
  d=fixture()[9];d['rules'][0][1]=r.randrange(2);d['rules'][1][2]=r.randrange(3);d['max_rules']=r.randrange(4);yield 9,d
  yield 10,dict(model=dict(domains=m['domains'],classes=3,trees=[m['trees'][0]]))
 # All sixteen binary label truth tables, pure exact tree/list fitting.
 for mask in range(16):
  rows=[[[a,b],(mask>>i)&1,1] for i,(a,b) in enumerate(itertools.product(range(2),repeat=2))]
  yield 0,dict(features=2,classes=2,rows=rows,max_depth=2,node_penalty=0)
  d=fixture()[9];d['rows']=rows;yield 9,d
 yield 6,dict(model=dict(domains=[[0,100]],classes=2,trees=[tree(0,-1,0,1,1)]),point=[0],target_class=1,weights=[0])
 yield 6,dict(model=dict(domains=[[0,2]],classes=2,trees=[tree(0,2,0,1,1)]),point=[0],target_class=1,weights=[1])
 yield 5,dict(model=dict(domains=[[0,2]],classes=2,trees=[tree(0,2,0,1,1)]),point=[0])
 yield 7,dict(model=dict(domains=[[0,0],[0,2]],classes=2,trees=[tree(0,0,0,1,1)]),directions=[1,1])
def refusals():
 for i,d in enumerate(fixture()):d.clear();yield i,d
 d=fixture()[0];d['rows'][0][0]=[0,2];yield 0,d
 d=fixture()[1];d['nodes'][0][1]=0;yield 1,d
 d=fixture()[2];d['model']['trees'].append(tree());yield 2,d
 d=fixture()[3];d['model']['domains']=[[0,1000],[0,1000]];yield 3,d
 d=fixture()[4];d['weights'][0]=[0,0,0];yield 4,d
 d=fixture()[5];d['point']=[3,0];yield 5,d
 d=fixture()[6];d['weights']=[-1,1];yield 6,d
 d=fixture()[7];d['directions']=[2,0];yield 7,d
 d=fixture()[8];d['costs']=[1,2];yield 8,d
 d=fixture()[9];d['rules'][0][0]=[[0,0],[0,1]];yield 9,d
 d=fixture()[10];d['model']['trees'][0]['nodes'][1][4]=3;yield 10,d
 d=fixture()[1];d['alphas']=['1e999999'];yield 1,d
def examples():
 inputs={};ports={};steps=[];out={};source='loom 1;\nformula decision_wave144;\n'
 for (name,op,ps,_),d,f in zip(OPS,fixture(),REF):
  for k,t in ps.items():key=name+'_'+k;inputs[key]=d[k];ports[key]=t;source+=f'input {key}: {t};\n'
  steps.append(dict(id=name,use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+name+'_'+k) for k in ps}}));out[name]=f(d)
 for name,op,ps,_ in OPS:source+=f'let {name} = {op}@1.0.0('+', '.join(k+'=$inputs.'+name+'_'+k for k in ps)+');\n'
 for name,*_ in OPS:source+=f'output {name} = $steps.{name};\n'
 return inputs,dict(schema=1,name='decision_wave144',inputs=ports,steps=steps,outputs={name:dict(ref='steps.'+name) for name,*_ in OPS}),source,out
def exact(a,b):
 assert type(a)==type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:exact(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b),(a,b)
  for x,y in zip(a,b):exact(x,y)
 else:assert a==b,(a,b)
def main():
 inputs,formula,source,out=examples()
 if sys.argv[1:]==['--write-fixtures']:
  for k,v in (('input.json',inputs),('formula.json',formula),('expected.json',out)):(P/k).write_text(json.dumps(v,indent=2)+'\n')
  (P/'formula.loom').write_text(source);return
 exact(inputs,json.loads((P/'input.json').read_text()));exact(formula,json.loads((P/'formula.json').read_text()));exact(out,json.loads((P/'expected.json').read_text()));assert source==(P/'formula.loom').read_text()
 tests=[(i,d,REF[i](d)) for i,d in cases()]
 print(f'oracle-only {len(tests)} finite positives + bundle; native {len(tests)}/{len(list(refusals()))} planned')
 if sys.argv[1:]==['--oracle-only']:return
 if len(sys.argv)!=2:raise SystemExit('provide exact native binary')
 exe=str(Path(sys.argv[1]).resolve(strict=True))
 def call(*args):return subprocess.run([exe,*map(str,args)],capture_output=True,timeout=60)
 a=call('run-text',P/'formula.loom','--input',P/'input.json');b=call('run',P/'formula.json','--input',P/'input.json')
 assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout;exact(json.loads(a.stdout),out)
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);i=p/'input.json';j=p/'formula.json';l=p/'formula.loom'
  for ix,d,w,bad in [(x,y,z,False) for x,y,z in tests]+[(x,y,None,True) for x,y in refusals()]:
   name,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='decision144_'+name,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
   l.write_text('loom 1; formula decision144_'+name+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
   a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print('native dual DSL PASS')
if __name__=='__main__':main()
