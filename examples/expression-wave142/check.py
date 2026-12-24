import itertools,random,json,subprocess,sys,tempfile,math
from fractions import Fraction as F
from pathlib import Path
P=Path(__file__).resolve().parent
OPS=[('gradient', 'math.evaluate_rational_expression_dag_reverse_gradient_int', {'model': 'object', 'point': 'array'}, 'e142Gradient'), ('hessian', 'math.evaluate_rational_expression_dag_hessian_vector_int', {'model': 'object', 'point': 'array', 'direction': 'array'}, 'e142Hessian'), ('taylor', 'math.evaluate_rational_expression_dag_directional_taylor_jet_int', {'model': 'object', 'point': 'array', 'direction': 'array', 'order': 'int64'}, 'e142Taylor'), ('polynomial', 'math.expand_multivariate_expression_dag_sparse_polynomial_int', {'model': 'object'}, 'e142Polynomial'), ('identity', 'math.audit_rational_expression_dag_cross_product_identity_int', {'left': 'object', 'right': 'object'}, 'e142Identity'), ('interval', 'math.enclose_rational_expression_dag_interval_int', {'model': 'object', 'box': 'array'}, 'e142IntervalEval'), ('affine', 'math.enclose_polynomial_expression_dag_correlated_affine_int', {'model': 'object', 'box': 'array'}, 'e142Affine'), ('contract', 'math.contract_rational_expression_dag_root_range_int', {'model': 'object', 'box': 'array', 'target': 'array', 'iterations': 'int64'}, 'e142Contract'), ('bernstein', 'math.multivariate_expression_dag_tensor_bernstein_bounds_int', {'model': 'object', 'box': 'array'}, 'e142Bernstein'), ('interval_gradient', 'math.enclose_rational_expression_dag_gradient_box_int', {'model': 'object', 'box': 'array'}, 'e142IntervalGradient'), ('branch', 'optimization.certify_bounded_expression_box_range_sample_gaps_int', {'model': 'object', 'box': 'array', 'leaf_limit': 'int64'}, 'e142Branch')]
def wire(x):
 if isinstance(x,F):return str(x)
 if isinstance(x,(tuple,list)):return [wire(v) for v in x]
 if isinstance(x,dict):return {k:wire(v) for k,v in x.items()}
 return x
def model(n,nodes):return dict(variables=n,nodes=nodes,output=len(nodes)-1)
def eval_value(m,x):
 v=[]
 for q in m['nodes']:
  o=q[0]
  if o=='variable':r=F(x[q[1]])
  elif o=='constant':r=F(q[1])
  else:
   a,b=v[q[1]],v[q[2]]
   if o=='+':r=a+b
   elif o=='-':r=a-b
   elif o=='*':r=a*b
   else:r=a/b
  v.append(r)
 return v[m['output']]
def addp(a,b,sign=1):
 r=a.copy()
 for k,v in b.items():r[k]=r.get(k,F(0))+sign*v
 return {k:v for k,v in r.items() if v}
def mulp(a,b,limit=None):
 r={}
 for i,x in a.items():
  for j,y in b.items():
   k=tuple(u+v for u,v in zip(i,j))
   if limit is not None and sum(k)>limit:continue
   r[k]=r.get(k,F(0))+x*y
 return {k:v for k,v in r.items() if v}
def reciprocal(p,n,order):
 zero=(0,)*n;c=p.get(zero,F(0));assert c
 a={k:-v/c for k,v in p.items() if k!=zero};out={zero:1/c};term={zero:1/c}
 for _ in range(order):term=mulp(term,a,order);out=addp(out,term)
 return out
def jet(m,x,direction=None,order=2):
 # independent multivariate formal Taylor polynomial, not reverse adjoints.
 n=m['variables'] if direction is None else 1;zero=(0,)*n;v=[]
 for q in m['nodes']:
  o=q[0]
  if o=='variable':
   r={zero:F(x[q[1]])}
   if order:
    k=tuple(int(i==q[1]) for i in range(n)) if direction is None else (1,);r[k]=F(1 if direction is None else direction[q[1]])
  elif o=='constant':r={zero:F(q[1])}
  else:
   a,b=v[q[1]],v[q[2]]
   if o=='+':r=addp(a,b)
   elif o=='-':r=addp(a,b,-1)
   elif o=='*':r=mulp(a,b,order)
   else:r=mulp(a,reciprocal(b,n,order),order)
  v.append({k:v for k,v in r.items() if v})
 return v[m['output']]
def grad_hess(d):
 m=d['model'];n=m['variables'];p=jet(m,d['point']);one=[tuple(int(i==j) for i in range(n)) for j in range(n)];g=[p.get(k,F(0)) for k in one];h=[[p.get(tuple(a+b for a,b in zip(x,y)),F(0))*(2 if i==j else 1) for j,y in enumerate(one)] for i,x in enumerate(one)]
 return p.get((0,)*n,F(0)),g,h
def gradient(d):
 v,g,_=grad_hess(d);return wire(dict(value=v,gradient=g))
def hessian(d):
 v,g,h=grad_hess(d);direction=list(map(F,d['direction']));dot=lambda a,b:sum((x*y for x,y in zip(a,b)),F(0))
 return wire(dict(value=v,gradient=g,directional_derivative=dot(g,direction),hessian_vector=[dot(r,direction) for r in h]))
def taylor(d):
 p=jet(d['model'],d['point'],d['direction'],d['order']);return wire(dict(coefficients=[p.get((i,),F(0)) for i in range(d['order']+1)]))
def expand(m):
 n=m['variables'];one={(0,)*n:F(1)};v=[]
 for q in m['nodes']:
  o=q[0]
  if o=='variable':r=({tuple(int(j==q[1]) for j in range(n)):F(1)},one)
  elif o=='constant':r=({(0,)*n:F(q[1])} if F(q[1]) else {},one)
  else:
   (a,b),(c,d)=v[q[1]],v[q[2]]
   if o=='+':r=addp(mulp(a,d),mulp(c,b)),mulp(b,d)
   elif o=='-':r=addp(mulp(a,d),mulp(c,b),-1),mulp(b,d)
   elif o=='*':r=mulp(a,c),mulp(b,d)
   elif not c:return None
   else:r=mulp(a,d),mulp(b,c)
  v.append(r)
 return v[m['output']]
def p_wire(p):return wire([dict(powers=k,coefficient=v) for k,v in sorted(p.items())])
def polynomial(d):return dict(terms=p_wire(expand(d['model'])[0]))
def identity(d):
 a,b=expand(d['left']),expand(d['right'])
 if a is None or b is None:return dict(status='identically_undefined_operand',difference_terms=None)
 p=addp(mulp(a[0],b[1]),mulp(b[0],a[1]),-1);return dict(status='not_rational_identity' if p else 'equal_on_common_defined_domain',difference_terms=p_wire(p))
def op_iv(op,a,b):
 if op=='/' and b[0]<=0<=b[1]:return None
 if op=='+':r=[x+y for x,y in itertools.product(a,b)]
 elif op=='-':r=[x-y for x,y in itertools.product(a,b)]
 elif op=='*':r=[x*y for x,y in itertools.product(a,b)]
 else:r=[x/y for x,y in itertools.product(a,b)]
 return min(r),max(r)
def forward(m,box):
 v=[]
 for i,q in enumerate(m['nodes']):
  o=q[0]
  if o=='variable':r=box[q[1]]
  elif o=='constant':r=(F(q[1]),)*2
  else:r=op_iv(o,v[q[1]],v[q[2]])
  if r is None:return None,i
  v.append(r)
 return v,None
def boxread(d):return [tuple(map(F,r)) for r in d['box']]
def interval(d):
 v,bad=forward(d['model'],boxread(d));return wire(dict(status='unknown_zero_denominator' if bad is not None else 'enclosed',node=bad,range=None if bad is not None else v[d['model']['output']]))
def affine(d):
 m=d['model'];box=boxread(d);n=m['variables']+len(m['nodes']);v=[]
 for i,q in enumerate(m['nodes']):
  o=q[0];r=[F(0)]*n
  if o=='variable':
   a,b=box[q[1]];center=(a+b)/2;r[q[1]]=(b-a)/2
  elif o=='constant':center=F(q[1])
  else:
   a,b=v[q[1]],v[q[2]]
   if o in '+-':
    s=1 if o=='+' else -1;center=a[0]+s*b[0];r=[x+s*y for x,y in zip(a[1],b[1])]
   else:
    center=a[0]*b[0];r=[a[0]*y+b[0]*x for x,y in zip(a[1],b[1])];r[m['variables']+i]=sum(map(abs,a[1]))*sum(map(abs,b[1]))
  v.append((center,r))
 center,r=v[m['output']];radius=sum(map(abs,r));return wire(dict(center=center,coefficients=r,range=(center-radius,center+radius)))
def meet(a,b):
 x,y=max(a[0],b[0]),min(a[1],b[1]);return (x,y) if x<=y else None
def nz(a):return not a[0]<=0<=a[1]
def contract(d):
 m=d['model'];box=boxread(d);target=tuple(map(F,d['target']))
 for k in range(d['iterations']):
  old=box[:];v,bad=forward(m,box)
  if bad is not None:return wire(dict(status='unknown_zero_denominator',node=bad,box=box,iterations=k))
  empty=dict(status='empty',node=None,box=None,iterations=k+1);v[m['output']]=meet(v[m['output']],target)
  if v[m['output']] is None:return empty
  for i in reversed(range(len(v))):
   o,*args=m['nodes'][i];r=v[i]
   if o=='constant':
    if not r[0]<=F(args[0])<=r[1]:return empty
   elif o=='variable':
    j=args[0];box[j]=meet(box[j],r)
    if box[j] is None:return empty
   else:
    j,l=args;a,b=v[j],v[l]
    if o=='+':ca,cb=op_iv('-',r,b),op_iv('-',r,a)
    elif o=='-':ca,cb=op_iv('+',r,b),op_iv('-',a,r)
    elif o=='*':ca=op_iv('/',r,b) if nz(b) else a;cb=op_iv('/',r,a) if nz(a) else b
    else:ca=op_iv('*',r,b);cb=op_iv('/',a,r) if nz(r) else b
    v[j]=meet(v[j],ca)
    if v[j] is None:return empty
    v[l]=meet(v[l],cb)
    if v[l] is None:return empty
  if box==old:return wire(dict(status='fixed_box_enclosure',node=None,box=box,iterations=k+1))
 return wire(dict(status='iteration_limit_enclosure',node=None,box=box,iterations=d['iterations']))
def solve(a,b):
 # exact Gaussian elimination for independent coefficient reconstruction
 n=len(a);w=[list(r)+[v] for r,v in zip(a,b)]
 for i in range(n):
  j=next(j for j in range(i,n) if w[j][i]);w[i],w[j]=w[j],w[i];p=w[i][i];w[i]=[v/p for v in w[i]]
  for j in range(n):
   if j!=i:
    p=w[j][i];w[j]=[x-p*y for x,y in zip(w[j],w[i])]
 return [r[-1] for r in w]
def bernstein(d):
 m=d['model'];box=boxread(d);terms=expand(m)[0];deg=[max((k[i] for k in terms),default=0) for i in range(m['variables'])];ids=list(itertools.product(*(range(x+1) for x in deg)));ts=[tuple(F(k,n) if n else F(0) for k,n in zip(row,deg)) for row in ids]
 a=[[math.prod(F(math.comb(n,k))*x**k*(1-x)**(n-k) for x,n,k in zip(t,deg,idx)) for idx in ids] for t in ts]
 b=[eval_value(m,[lo+(hi-lo)*x for (lo,hi),x in zip(box,t)]) for t in ts];coeff=solve(a,b)
 return wire(dict(degrees=deg,coefficients=[dict(index=k,coefficient=v) for k,v in zip(ids,coeff)],range=[min(coeff),max(coeff)]))
def interval_gradient(d):
 m=d['model'];v,bad=forward(m,boxread(d))
 if bad is not None:return dict(status='unknown_zero_denominator',node=bad,gradient=None,signs=None)
 n=m['variables'];g=[]
 for i,q in enumerate(m['nodes']):
  o=q[0];row=[]
  for j in range(n):
   if o=='constant':r=(F(0),F(0))
   elif o=='variable':r=(F(int(j==q[1])),)*2
   else:
    a,b=q[1:]
    if o in '+-':r=op_iv(o,g[a][j],g[b][j])
    elif o=='*':r=op_iv('+',op_iv('*',g[a][j],v[b]),op_iv('*',v[a],g[b][j]))
    else:r=op_iv('/',op_iv('-',g[a][j],op_iv('*',v[i],g[b][j])),v[b])
   row.append(r)
  g.append(row)
 r=g[m['output']];sg=['zero' if a==b==0 else 'nondecreasing' if a>=0 else 'nonincreasing' if b<=0 else 'unknown_sign' for a,b in r];return wire(dict(status='enclosed',node=None,gradient=r,signs=sg))
def branch(d):
 m=d['model'];leaves=[];samples=[]
 def evaluate(box):
  v,bad=forward(m,box)
  if bad is not None:return bad
  p=[(a+b)/2 for a,b in box];samples.append((eval_value(m,p),p));leaves.append((box,v[m['output']]));return None
 bad=evaluate(boxread(d))
 if bad is not None:return dict(status='unknown_zero_denominator',node=bad,outer_range=None,sample_range=None)
 while len(leaves)<d['leaf_limit']:
  widths=[(b-a,-i,-j) for i,(box,_) in enumerate(leaves) for j,(a,b) in enumerate(box)]
  w,i,j=max(widths);i,j=-i,-j
  if not w:break
  box,_=leaves.pop(i);a,b=box[j];mid=(a+b)/2
  for r in [(a,mid),(mid,b)]:
   child=list(box);child[j]=r;bad=evaluate(child);assert bad is None
 lo=min(r[0] for _,r in leaves);hi=max(r[1] for _,r in leaves);mn,pmin=min(samples,key=lambda v:v[0]);mx,pmax=max(samples,key=lambda v:v[0]);return wire(dict(status='enclosed',node=None,leaf_count=len(leaves),outer_range=[lo,hi],sample_range=[mn,mx],minimum_sample_point=pmin,maximum_sample_point=pmax,minimum_gap=mn-lo,maximum_gap=hi-mx))
REF=[gradient,hessian,taylor,polynomial,identity,interval,affine,contract,bernstein,interval_gradient,branch]
def rational():
 # f=(x*y+x)/(y+2)
 return model(2,[['variable',0],['variable',1],['*',0,1],['+',2,0],['constant',2],['+',1,4],['/',3,5]])
def poly():return model(2,[['variable',0],['variable',1],['*',0,0],['*',0,1],['+',2,3],['-',4,1]])
def linear():return model(2,[['variable',0],['variable',1],['+',0,1]])
def fixture():
 return [
 dict(model=rational(),point=[2,1]),
 dict(model=rational(),point=[2,1],direction=[1,-1]),
 dict(model=rational(),point=[2,1],direction=[1,-1],order=5),
 dict(model=poly()),
 dict(left=model(1,[['variable',0],['/',0,0]]),right=model(1,[['constant',1]])),
 dict(model=rational(),box=[[0,2],[0,1]]),
 dict(model=model(2,[['variable',0],['variable',1],['*',0,1],['-',2,2]]),box=[[-1,2],[0,3]]),
 dict(model=linear(),box=[[0,5],[0,5]],target=[8,9],iterations=8),
 dict(model=poly(),box=[[0,2],[0,1]]),
 dict(model=rational(),box=[[0,2],[0,1]]),
 dict(model=poly(),box=[[0,2],[0,1]],leaf_limit=8)]
def check_samples(d,out,i):
 # Independent brute grid: interval, affine and Bernstein bounds, derivative
 # bounds, branch sample gaps and contractor preservation of feasible points.
 if i not in [5,6,7,8,9,10]:return
 m=d['model'];box=boxread(d);samples=list(itertools.product(*[[(a*(4-k)+b*k)/4 for k in range(5)] for a,b in box]))
 if i==7:
  a,b=map(F,d['target'])
  for p in samples:
   try:v=eval_value(m,p)
   except ZeroDivisionError:continue
   if a<=v<=b:
    assert out['box'] is not None
    assert all(F(lo)<=x<=F(hi) for x,(lo,hi) in zip(p,out['box']))
 elif i==9:
  if out['gradient'] is None:return
  for p in samples:
   _,g,_=grad_hess(dict(model=m,point=p))
   assert all(F(a)<=v<=F(b) for v,(a,b) in zip(g,out['gradient']))
 else:
  r=out.get('outer_range') if i==10 else out.get('range')
  if r is None:return
  a,b=map(F,r)
  for p in samples:assert a<=eval_value(m,p)<=b
  if i==10:
   assert eval_value(m,list(map(F,out['minimum_sample_point'])))==F(out['sample_range'][0])
   assert eval_value(m,list(map(F,out['maximum_sample_point'])))==F(out['sample_range'][1])
def cases():
 yield from enumerate(fixture())
 rng=random.Random(142)
 for _ in range(9):
  x=[rng.randrange(-3,4),rng.randrange(0,4)];dr=[rng.randrange(-2,3),rng.randrange(-2,3)]
  yield 0,dict(model=rational(),point=x)
  yield 1,dict(model=rational(),point=x,direction=dr)
  yield 2,dict(model=rational(),point=x,direction=dr,order=rng.randrange(7))
  m=poly();m['nodes'].append(['constant',rng.randrange(-3,4)]);m['nodes'].append(['*',5,6]);m['output']=7;yield 3,dict(model=m)
  d=fixture()[4];d['right']['nodes'][0][1]=rng.randrange(3);yield 4,d
  box=[[rng.randrange(-3,1),rng.randrange(1,4)],[0,rng.randrange(1,4)]];yield 5,dict(model=rational(),box=box)
  yield 6,dict(model=m,box=box)
  yield 7,dict(model=linear(),box=box,target=[rng.randrange(-3,1),rng.randrange(1,5)],iterations=rng.randrange(1,5))
  yield 8,dict(model=m,box=box)
  yield 9,dict(model=rational(),box=box)
  yield 10,dict(model=m,box=box,leaf_limit=rng.randrange(1,9))
 # dependency-heavy and degenerate branches, including defined rational vs
 # polynomial identity with a hole in one declared domain
 for i in [5,9,10]:
  d=fixture()[i];d['model']=rational();d['box']=[[0,1],[-3,-1]];yield i,d
 yield 7,dict(model=rational(),box=[[0,1],[-3,-1]],target=[0,1],iterations=2)
 yield 7,dict(model=linear(),box=[[0,1],[0,1]],target=[3,4],iterations=2)
 yield 4,dict(left=model(1,[['variable',0],['-',0,0],['/',0,1]]),right=model(1,[['constant',0]]))
 yield 8,dict(model=model(2,[['constant',0]]),box=[[0,1],[0,1]])
 yield 10,dict(model=poly(),box=[[0,0],[1,1]],leaf_limit=8)
def refusals():
 for i,d in enumerate(fixture()):d.clear();yield i,d
 for i in [0,1,2]:
  d=fixture()[i];d['point']=[0,-2];yield i,d
 d=fixture()[3];d['model']=rational();yield 3,d
 d=fixture()[4];d['right']['variables']=2;yield 4,d
 d=fixture()[5];d['box']=[[1,0],[0,1]];yield 5,d
 d=fixture()[6];d['model']=rational();yield 6,d
 d=fixture()[7];d['iterations']=65;yield 7,d
 d=fixture()[8];d['box']=[[0,0],[0,1]];yield 8,d
 d=fixture()[9];d['model']['nodes'].append(['constant',0]);yield 9,d
 d=fixture()[10];d['leaf_limit']=129;yield 10,d
 d=fixture()[0];d['point']=['1e999999',0];yield 0,d
def examples():
 inputs={};ports={};steps=[];out={};source='loom 1;\nformula expression_wave142;\n'
 for (name,op,ps,_),d,f in zip(OPS,fixture(),REF):
  for k,t in ps.items():key=name+'_'+k;inputs[key]=d[k];ports[key]=t;source+=f'input {key}: {t};\n'
  steps.append(dict(id=name,use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+name+'_'+k) for k in ps}}));out[name]=f(d)
 for name,op,ps,_ in OPS:source+=f'let {name} = {op}@1.0.0('+', '.join(k+'=$inputs.'+name+'_'+k for k in ps)+');\n'
 for name,*_ in OPS:source+=f'output {name} = $steps.{name};\n'
 return inputs,dict(schema=1,name='expression_wave142',inputs=ports,steps=steps,outputs={name:dict(ref='steps.'+name) for name,*_ in OPS}),source,out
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
 for i,d,outcome in tests:check_samples(d,outcome,i)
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
   name,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='expression142_'+name,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
   l.write_text('loom 1; formula expression142_'+name+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
   a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print('native dual DSL PASS')
if __name__=='__main__':main()
