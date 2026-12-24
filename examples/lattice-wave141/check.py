import itertools,random,json,subprocess,sys,tempfile,math
from fractions import Fraction as F
from pathlib import Path
P=Path(__file__).resolve().parent
OPS=[('dual', 'math.compute_integer_lattice_dual_basis_gram_int', {'basis': 'array'}, 'l141Dual'), ('lll', 'math.reduce_integer_lattice_basis_lll_exact_int', {'basis': 'array', 'delta': 'string'}, 'l141LLL'), ('hnf', 'math.canonical_rank_two_lattice_column_hnf_int', {'generators': 'array'}, 'l141Canonical'), ('cvp', 'math.closest_lattice_vector_proven_finite_box_int', {'basis': 'array', 'target': 'array'}, 'l141CVP'), ('intersection', 'math.intersect_full_rank_planar_integer_lattices_int', {'left': 'array', 'right': 'array'}, 'l141Intersection'), ('congruence', 'math.enumerate_finite_composite_modular_linear_system_int', {'modulus': 'int64', 'variables': 'int64', 'matrix': 'array', 'rhs': 'array'}, 'l141Composite'), ('affine', 'math.close_declared_affine_periodic_grid_symmetry_group_int', {'dimension': 'int64', 'modulus': 'int64', 'point': 'array', 'generators': 'array'}, 'l141Affine'), ('shells', 'science.enumerate_finite_reciprocal_lattice_metric_shells_int', {'basis': 'array', 'radius': 'int64'}, 'l141Shells'), ('difference', 'math.periodic_weighted_point_difference_measure_int', {'moduli': 'array', 'points': 'array'}, 'l141Difference'), ('polyhedron', 'math.count_integer_points_in_bounded_rational_polyhedron_int', {'lower': 'array', 'upper': 'array', 'inequalities': 'array'}, 'l141Poly'), ('voronoi', 'math.construct_complete_planar_lattice_voronoi_cell_int', {'basis': 'array'}, 'l141Voronoi')]
def wire(x):
 if isinstance(x,F):return str(x)
 if isinstance(x,(tuple,list)):return [wire(v) for v in x]
 if isinstance(x,dict):return {k:wire(v) for k,v in x.items()}
 return x
def dot(a,b):return sum((x*y for x,y in zip(a,b)),F(0))
def add(a,b):return [x+y for x,y in zip(a,b)]
def sub(a,b):return [x-y for x,y in zip(a,b)]
def scale(a,q):return [x*q for x in a]
def det(a):
 n=len(a)
 if n==0:return F(1)
 return sum(((-1)**sum(p[i]>p[j] for i in range(n) for j in range(i+1,n))*math.prod(a[i][p[i]] for i in range(n)) for p in itertools.permutations(range(n))),F(0))
def dual_basis(a):
 a=[list(map(F,r)) for r in a];n=len(a);v=det(a)
 return [[(-1)**(i+j)*det([[a[u][w] for w in range(n) if w!=j] for u in range(n) if u!=i])/v for j in range(n)] for i in range(n)]
def point(a,z):return [sum((F(c)*r[j] for c,r in zip(z,a)),F(0)) for j in range(len(a))]
def dual(d):
 a=[list(map(F,r)) for r in d['basis']];b=dual_basis(a);assert [[dot(x,y) for y in a] for x in b]==[[int(i==j) for j in range(len(a))] for i in range(len(a))]
 return wire(dict(dual_basis=b,gram=[[dot(x,y) for y in a] for x in a],dual_gram=[[dot(x,y) for y in b] for x in b],covolume=abs(det(a))))
def gs(a):
 p=[];mu=[];norm=[]
 for i,x in enumerate(a):
  r=[dot(x,y)/dot(y,y) for y in p];y=x[:]
  for coef,v in zip(r,p):y=sub(y,scale(v,coef))
  p.append(y);mu.append(r+[F(0)]*(len(a)-i));norm.append(dot(y,y))
 return mu,norm
def lll(d):
 original=[list(map(F,r)) for r in d['basis']];a=[r[:] for r in original];n=len(a);u=[[F(int(i==j)) for j in range(n)] for i in range(n)];delta=F(d['delta']);k=1
 while k<n:
  for j in range(k-1,-1,-1):
   mu,_=gs(a);q=math.floor(mu[k][j]+F(1,2));a[k]=sub(a[k],scale(a[j],q));u[k]=sub(u[k],scale(u[j],q))
  mu,norm=gs(a)
  if norm[k]>=(delta-mu[k][k-1]**2)*norm[k-1]:k+=1
  else:a[k],a[k-1]=a[k-1],a[k];u[k],u[k-1]=u[k-1],u[k];k=max(1,k-1)
 mu,norm=gs(a)
 assert abs(det(u))==1 and [point(original,r) for r in u]==a
 assert all(abs(mu[i][j])<=F(1,2) for i in range(n) for j in range(i))
 assert all(norm[i]>=(delta-mu[i][i-1]**2)*norm[i-1] for i in range(1,n))
 return wire(dict(basis=a,transform=u,mu=mu,orthogonal_norm_squared=norm))
def residue_lattice(gs):
 # independent finite quotient closure modulo one nonzero determinant;
 # determinant multiple of actual index guarantees period e1/e2 belong.
 period=next(abs(a[0]*b[1]-a[1]*b[0]) for a,b in itertools.combinations(gs,2) if a[0]*b[1]!=a[1]*b[0]);r={(0,0)};todo=[(0,0)]
 while todo:
  x,y=todo.pop()
  for a,b in gs:
   q=((x+a)%period,(y+b)%period)
   if q not in r:r.add(q);todo.append(q)
 return period,r
def canonical_from_members(period,member):
 a=next(x for x in range(1,period+1) if member(x,0));x,y=next((x,y) for y in range(1,period+1) for x in range(a) if member(x,y));return [[a,0],[x,y]]
def hnf_basis(gs):
 p,r=residue_lattice(gs);return canonical_from_members(p,lambda x,y:(x%p,y%p) in r)
def coords(h,p):
 a,b=h;v=p[1]//b[1];u=(p[0]-v*b[0])//a[0];assert [u*a[0]+v*b[0],v*b[1]]==list(p);return [u,v]
def hnf(d):
 h=hnf_basis(d['generators']);return dict(basis=h,index=h[0][0]*h[1][1],generator_coordinates=[coords(h,p) for p in d['generators']])
def intersection(d):
 p,r=residue_lattice(d['left']);q,s=residue_lattice(d['right']);period=math.lcm(p,q)
 h=canonical_from_members(period,lambda x,y:(x%p,y%p) in r and (x%q,y%q) in s);a,b=hnf_basis(d['left']),hnf_basis(d['right'])
 return dict(basis=h,index=h[0][0]*h[1][1],left_basis=a,right_basis=b,coordinates=[dict(left=coords(a,v),right=coords(b,v)) for v in h])
def ceil_sqrt(r):
 q=math.isqrt(r.numerator//r.denominator);return q+(q*q<r)
def cvp(d):
 a=[list(map(F,r)) for r in d['basis']];b=dual_basis(a);t=list(map(F,d['target']));q=[dot(x,t) for x in b];ini=[math.floor(x+F(1,2)) for x in q];v=sub(point(a,ini),t);radius=dot(v,v);rs=[ceil_sqrt(radius*dot(x,x)) for x in b];lo=[math.floor(x)-r for x,r in zip(q,rs)];hi=[math.floor(x)+1+r for x,r in zip(q,rs)]
 # Independent wider exhaustive box validates complete bound for tiny fixtures.
 cand=[]
 for z in itertools.product(*(range(x-2,y+3) for x,y in zip(lo,hi))):
  p=point(a,z);v=sub(p,t);cand.append((dot(v,v),z,p))
 best=min(x[0] for x in cand);mins=[dict(coefficients=z,point=p) for w,z,p in cand if w==best];assert all(all(x<=k<=y for x,k,y in zip(lo,m['coefficients'],hi)) for m in mins)
 return wire(dict(initial_coefficients=ini,initial_distance_squared=radius,box_min=lo,box_max=hi,distance_squared=best,minimizers=mins))
def congruence(d):
 n,m=d['variables'],d['modulus'];s=[x for x in itertools.product(range(m),repeat=n) if all((dot(r,x)-b)%m==0 for r,b in zip(d['matrix'],d['rhs']))]
 return wire(dict(count=len(s),first_solutions=s[:64],truncated_witnesses=len(s)>64))
def affine(d):
 n,m=d['dimension'],d['modulus'];points=list(itertools.product(range(m),repeat=n));index={x:i for i,x in enumerate(points)}
 def at(g,p):return tuple((dot(row,p)+x)%m for row,x in zip(g['matrix'],g['offset']))
 gen=[tuple(index[at(g,p)] for p in points) for g in d['generators']];identity=tuple(range(len(points)));seen={identity};todo=[identity]
 while todo:
  p=todo.pop()
  for g in gen:
   q=tuple(p[g[i]] for i in range(len(p)))
   if q not in seen:seen.add(q);todo.append(q)
 # Reconstruct affine matrix from images of zero and unit coordinate probes.
 rec=[]
 for g in seen:
  b=points[g[0]];cols=[points[g[index[tuple(int(i==j) for i in range(n))]]] for j in range(n)]
  a=[[(cols[j][i]-b[i])%m for j in range(n)] for i in range(n)];rec.append((tuple(x for r in a for x in r)+b,dict(matrix=a,offset=b),g))
 rec.sort(key=lambda x:x[0]);p=index[tuple(d['point'])];orbit=sorted({points[g[p]] for _,_,g in rec});stab=[i for i,(_,_,g) in enumerate(rec) if g[p]==p];assert len(rec)==len(orbit)*len(stab)
 return wire(dict(order=len(rec),elements=[x for _,x,_ in rec],orbit=orbit,stabilizer_ordinals=stab))
def shells(d):
 b=dual_basis(d['basis']);groups={}
 for z in itertools.product(range(-d['radius'],d['radius']+1),repeat=len(b)):
  if not any(z):continue
  p=point(b,z);w=dot(p,p);groups.setdefault(w,[]).append(z)
 return wire(dict(count=sum(map(len,groups.values())),shells=[dict(norm_squared=w,multiplicity=len(v),indices=v) for w,v in sorted(groups.items())]))
def difference(d):
 bins={}
 for (a,x),(b,y) in itertools.product(d['points'],repeat=2):
  z=tuple((v-u)%m for u,v,m in zip(a,b,d['moduli']));n,w=bins.get(z,(0,F(0)));bins[z]=(n+1,w+F(x)*F(y))
 total=sum((F(w) for _,w in d['points']),F(0))**2;assert sum((w for _,w in bins.values()),F(0))==total
 return wire(dict(bins=[dict(difference=z,count=n,weight=w) for z,(n,w) in sorted(bins.items())],total_pairs=len(d['points'])**2,total_weight=total))
def polyhedron(d):
 p=[z for z in itertools.product(*(range(x,y+1) for x,y in zip(d['lower'],d['upper']))) if all(dot(list(map(F,a)),z)<=F(b) for a,b in d['inequalities'])]
 return dict(count=len(p),first=list(p[0]) if p else None,last=list(p[-1]) if p else None,axis_support=[[dict(coordinate=x,count=sum(q[i]==x for q in p)) for x in sorted({q[i] for q in p})] for i in range(len(d['lower']))])
def cross(a,b):return a[0]*b[1]-a[1]*b[0]
def hull(ps):
 ps=sorted(set(ps))
 def half(seq):
  h=[]
  for p in seq:
   while len(h)>1 and cross(sub(h[-1],h[-2]),sub(p,h[-1]))<=0:h.pop()
   h.append(p)
  return h
 return half(ps)[:-1]+half(ps[::-1])[:-1]
def voronoi(d):
 a=[list(map(F,r)) for r in d['basis']];b=dual_basis(a);corner=[add(scale(b[0],s*dot(a[0],a[0])/2),scale(b[1],t*dot(a[1],a[1])/2)) for s,t in itertools.product([-1,1],repeat=2)];radius=max(dot(p,p) for p in corner);rs=[ceil_sqrt(4*radius*dot(v,v)) for v in b];neighbors=[]
 for z in itertools.product(*(range(-x,x+1) for x in rs)):
  if not any(z):continue
  p=point(a,z);w=dot(p,p)
  if w<=4*radius:neighbors.append((p,w/2))
 # Independently compute all pairwise boundary line intersections that satisfy
 # every half-plane, then convex hull (not sequential polygon clipping).
 ps=[]
 for (u,h),(v,k) in itertools.combinations(neighbors,2):
  w=cross(u,v)
  if w:
   p=((h*v[1]-k*u[1])/w,(u[0]*k-v[0]*h)/w)
   if all(dot(p,q)<=b0 for q,b0 in neighbors):ps.append(p)
 poly=hull(ps);ar=sum(cross(p,q) for p,q in zip(poly,poly[1:]+poly[:1]))/2;assert ar==abs(det(a))
 return wire(dict(polygon=poly,area=ar,covolume=abs(det(a)),initial_radius_squared=radius,coefficient_bounds=rs,neighbors_checked=len(neighbors)))
REF=[dual,lll,hnf,cvp,intersection,congruence,affine,shells,difference,polyhedron,voronoi]
def fixture():
 return [
 dict(basis=[[2,1],[0,3]]),
 dict(basis=[[4,1],[5,1]],delta='3/4'),
 dict(generators=[[4,2],[2,4],[6,0]]),
 dict(basis=[[2,1],[0,2]],target=['3/2','1/2']),
 dict(left=[[2,0],[1,2]],right=[[3,0],[0,2]]),
 dict(modulus=6,variables=2,matrix=[[2,0],[0,3]],rhs=[2,3]),
 dict(dimension=2,modulus=4,point=[1,0],generators=[dict(matrix=[[0,3],[1,0]],offset=[0,0]),dict(matrix=[[1,0],[0,1]],offset=[2,0])]),
 dict(basis=[[2,0],[0,3]],radius=2),
 dict(moduli=[4,3],points=[[[0,0],2],[[1,2],'-1/2'],[[1,2],1]]),
 dict(lower=[-2,-2],upper=[2,2],inequalities=[[[1,1],2],[[-1,'1/2'],1]]),
 dict(basis=[[2,0],[1,2]])]
def cases():
 yield from enumerate(fixture())
 r=random.Random(141)
 for _ in range(8):
  b=[[r.randrange(1,4),r.randrange(-1,2)],[0,r.randrange(1,4)]];yield 0,dict(basis=b)
  yield 1,dict(basis=[[r.randrange(1,6),1],[0,1]],delta=r.choice(['1/2','3/4','9/10']))
  yield 2,dict(generators=[[r.randrange(1,5),0],[r.randrange(-3,4),r.randrange(1,5)],[r.randrange(-3,4),0]])
  yield 3,dict(basis=b,target=[str(F(r.randrange(-4,5),2)),str(F(r.randrange(-4,5),2))])
  yield 4,dict(left=[[r.randrange(1,4),0],[r.randrange(3),2]],right=[[r.randrange(1,4),0],[r.randrange(3),1]])
  m=r.randrange(2,8);yield 5,dict(modulus=m,variables=2,matrix=[[r.randrange(-m,m) for j in range(2)] for i in range(2)],rhs=[r.randrange(m),r.randrange(m)])
  m=r.choice([2,3,4]);yield 6,dict(dimension=2,modulus=m,point=[r.randrange(m),r.randrange(m)],generators=[dict(matrix=[[0,m-1],[1,0]],offset=[r.randrange(m),0])])
  yield 7,dict(basis=b,radius=r.randrange(3))
  yield 8,dict(moduli=[3,4],points=[[[r.randrange(3),r.randrange(4)],str(F(r.randrange(-3,4),2))] for j in range(5)])
  yield 9,dict(lower=[-2,-2],upper=[2,2],inequalities=[[[r.randrange(-2,3),r.randrange(-2,3)],r.randrange(-2,3)] for j in range(3)])
  yield 10,dict(basis=[[r.randrange(1,4),0],[r.randrange(-1,2),r.randrange(1,4)]])
 # independently exact all 16 tiny 2×2 composite diagonal congruence pairs
 for a,b in itertools.product(range(4),repeat=2):yield 5,dict(modulus=4,variables=2,matrix=[[a,0],[0,b]],rhs=[2,0])
 # rectangular Voronoi and half-grid exact nearest ties
 for a,b in itertools.product(range(1,4),repeat=2):
  yield 10,dict(basis=[[a,0],[0,b]])
  yield 3,dict(basis=[[a,0],[0,b]],target=[str(F(a,2)),str(F(b,2))])
 yield 0,dict(basis=[[1,1,0],[0,2,1],[0,0,3]])
 yield 0,dict(basis=[[1,0,0,1],[0,2,0,0],[0,0,2,0],[0,0,0,1]])
 yield 1,dict(basis=[[3,1,0],[2,0,1],[0,1,1]],delta='3/4')
 yield 7,dict(basis=[[2,0,0],[0,2,0],[0,0,3]],radius=1)
 yield 10,dict(basis=[[0,2],[1,0]])
 yield 5,dict(modulus=8,variables=3,matrix=[],rhs=[])
 yield 8,dict(moduli=[2],points=[])
 yield 9,dict(lower=[0,0],upper=[1,1],inequalities=[[[0,0],-1]])
def refusals():
 for i,d in enumerate(fixture()):d.clear();yield i,d
 for i in [0,1,3,7,10]:
  d=fixture()[i];d['basis']=[[1,2],[2,4]];yield i,d
 d=fixture()[2];d['generators']=[[1,2],[2,4]];yield 2,d
 d=fixture()[4];d['left']=[[1,0],[2,0]];yield 4,d
 d=fixture()[5];d['modulus']=32;d['variables']=4;d['matrix']=[];d['rhs']=[];yield 5,d
 d=fixture()[6];d['generators']=[dict(matrix=[[2,0],[0,1]],offset=[0,0])];yield 6,d
 d=fixture()[8];d['points']=[[[0,3],1]];yield 8,d
 d=fixture()[9];d['lower']=[-64,-64,-64,-64];d['upper']=[64,64,64,64];d['inequalities']=[];yield 9,d
 d=fixture()[3];d['target']=['1e999999',0];yield 3,d
def examples():
 inputs={};ports={};steps=[];out={};source='loom 1;\nformula lattice_wave141;\n'
 for (name,op,ps,_),d,f in zip(OPS,fixture(),REF):
  for k,t in ps.items():key=name+'_'+k;inputs[key]=d[k];ports[key]=t;source+=f'input {key}: {t};\n'
  steps.append(dict(id=name,use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+name+'_'+k) for k in ps}}));out[name]=f(d)
 for name,op,ps,_ in OPS:source+=f'let {name} = {op}@1.0.0('+', '.join(k+'=$inputs.'+name+'_'+k for k in ps)+');\n'
 for name,*_ in OPS:source+=f'output {name} = $steps.{name};\n'
 return inputs,dict(schema=1,name='lattice_wave141',inputs=ports,steps=steps,outputs={name:dict(ref='steps.'+name) for name,*_ in OPS}),source,out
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
   name,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='lattice141_'+name,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
   l.write_text('loom 1; formula lattice141_'+name+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
   a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print('native dual DSL PASS')
if __name__=='__main__':main()
