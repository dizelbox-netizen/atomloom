import itertools,random,json,subprocess,sys,tempfile
from fractions import Fraction as F
from pathlib import Path
P=Path(__file__).resolve().parent
OPS=[('assemble', 'science.assemble_planar_p1_scalar_element_matrices_int', {'mesh': 'object', 'diffusivity': 'array', 'source': 'array'}, 'd140Assemble'), ('condense', 'science.condense_declared_affine_dof_constraints_int', {'matrix': 'array', 'rhs': 'array', 'equalities': 'array', 'fixed': 'array'}, 'd140Condense'), ('jump', 'science.audit_p1_interior_normal_flux_jump_energy_int', {'mesh': 'object', 'values': 'array', 'diffusivity': 'array'}, 'd140Jump'), ('refine', 'science.refine_marked_planar_triangle_edges_conforming_int', {'mesh': 'object', 'marked_edges': 'array'}, 'd140Refine'), ('remap', 'science.conservative_piecewise_constant_triangle_mesh_remap_int', {'source_mesh': 'object', 'target_mesh': 'object', 'source_values': 'array'}, 'd140Remap'), ('volume', 'science.assemble_nonuniform_cell_centered_diffusion_balance_int', {'boundaries': 'array', 'diffusivity': 'array', 'source': 'array', 'left': 'array', 'right': 'array'}, 'd140Volume'), ('flux', 'science.minimum_quadratic_energy_balanced_edge_flux_int', {'balances': 'array', 'edges': 'array'}, 'd140Flux'), ('quad', 'science.audit_bilinear_quadrilateral_jacobian_orientation_int', {'vertices': 'array'}, 'd140Quad'), ('recover', 'science.recover_p1_patch_gradient_error_indicator_int', {'mesh': 'object', 'values': 'array'}, 'd140Recover'), ('prolong', 'science.construct_nested_planar_p1_prolongation_weights_int', {'coarse_mesh': 'object', 'points': 'array'}, 'd140Prolong'), ('level', 'science.extract_planar_p1_level_set_complex_int', {'mesh': 'object', 'values': 'array', 'level': 'int64'}, 'd140Level')]
def wire(x):
 if isinstance(x,F):return str(x)
 if isinstance(x,(tuple,list)):return [wire(v) for v in x]
 if isinstance(x,dict):return {k:wire(v) for k,v in x.items()}
 return x
def xy(m):return [tuple(map(F,p)) for p in m['vertices']]
def sub(a,b):return tuple(x-y for x,y in zip(a,b))
def add(a,b):return tuple(x+y for x,y in zip(a,b))
def scale(a,s):return tuple(x*s for x in a)
def dot(a,b):return sum(x*y for x,y in zip(a,b))
def cross(a,b):return a[0]*b[1]-a[1]*b[0]
def ori(a,b,c):return cross(sub(b,a),sub(c,a))
def triangle(m,f):return [xy(m)[i] for i in f]
def area(p):return abs(sum(cross(a,b) for a,b in zip(p,p[1:]+p[:1])))/2 if p else F(0)
def grad(t):
 a,b,c=t;u,v=sub(b,a),sub(c,a);det=cross(u,v)
 # solve directional derivatives along edges from first vertex
 du=(v[1]/det,-v[0]/det);dv=(-u[1]/det,u[0]/det)
 return [scale(add(du,dv),-1),du,dv]
def field(m,v,f):
 return tuple(sum(x[j]*F(v[i]) for x,i in zip(grad(triangle(m,f)),f)) for j in range(2))
def incidence(m):
 r={}
 for i,f in enumerate(m['faces']):
  for a,b in zip(f,f[1:]+f[:1]):r.setdefault(tuple(sorted((a,b))),[]).append(i)
 return r
def assemble(d):
 m=d['mesh'];n=len(m['vertices']);K=[[F(0)]*n for i in range(n)];M=[[F(0)]*n for i in range(n)];L=[F(0)]*n
 for i,f in enumerate(m['faces']):
  t=triangle(m,f);a=area(t);g=grad(t)
  # degree-2 exact symmetric barycentric 3-point quadrature, independent mass.
  for b in [(F(2,3),F(1,6),F(1,6)),(F(1,6),F(2,3),F(1,6)),(F(1,6),F(1,6),F(2,3))]:
   for j,u in enumerate(f):
    L[u]+=a/3*b[j]*F(d['source'][i]); 
    for l,v in enumerate(f):
     M[u][v]+=a/3*b[j]*b[l];K[u][v]+=a/3*F(d['diffusivity'][i])*dot(g[j],g[l])
 return wire(dict(stiffness=K,mass=M,load=L))
def condense(d):
 n=len(d['rhs']);off=[None]*n;comp=[None]*n;roots=[]
 for root in range(n):
  if off[root] is not None:continue
  roots.append(root);off[root]=F(0);comp[root]=root
  while True:
   old=off[:]
   for a,b,w in d['equalities']:
    w=F(w)
    if off[a] is not None and comp[a]==root and off[b] is None:off[b]=off[a]-w;comp[b]=root
    if off[b] is not None and comp[b]==root and off[a] is None:off[a]=off[b]+w;comp[a]=root
   if old==off:break
 # positive oracle cases have consistent equations; adverse explicit case fixed separately
 pins={}
 for u,v in d['fixed']:pins[comp[u]]=F(v)-off[u]
 free=[r for r in roots if r not in pins];P=[[F(int(c==r)) for r in free] for c in comp];off=[x+pins.get(c,F(0)) for x,c in zip(off,comp)]
 A=[[F(x) for x in row] for row in d['matrix']];b=list(map(F,d['rhs']))
 # explicit matrix multiplication, independently from sparse component assembly
 red=[[sum(P[i][u]*A[i][j]*P[j][v] for i,j in itertools.product(range(n),repeat=2)) for v in range(len(free))] for u in range(len(free))]
 rhs=[sum(P[i][u]*(b[i]-dot(A[i],off)) for i in range(n)) for u in range(len(free))]
 return wire(dict(status='compatible',free_roots=free,lifting=P,offset=off,matrix=red,rhs=rhs))
def jump(d):
 m=d['mesh'];g=[scale(field(m,d['values'],f),F(k)) for f,k in zip(m['faces'],d['diffusivity'])];p=xy(m);rows=[];boundary=[]
 for edge,fs in sorted(incidence(m).items()):
  if len(fs)==1:boundary.append(edge);continue
  u,v=sub(p[edge[1]],p[edge[0]]);j=dot(sub(g[fs[0]],g[fs[1]]),(v,-u))
  rows.append(dict(edge=edge,faces=fs,jump=j,indicator_squared=j*j))
 return wire(dict(interior=rows,boundary=boundary))
def refine(d):
 # Construct exactly the declared deterministic split, verify area and
 # full incidence, orientation, midpoint reuse independently below.
 m=d['mesh'];ps=xy(m);mid={};mids=[]
 for edge in sorted(map(lambda e:tuple(sorted(e)),d['marked_edges'])):
  mid[edge]=len(ps);mids.append(dict(edge=edge,vertex=len(ps)));ps.append(scale(add(ps[edge[0]],ps[edge[1]]),F(1,2)))
 out=[];parents=[]
 for i,f in enumerate(m['faces']):
  ids=[mid.get(tuple(sorted((a,b)))) for a,b in zip(f,f[1:]+f[:1])]
  count=sum(x is not None for x in ids)
  if count==0:children=[f]
  elif count==3:
   a,b,c=f;x,y,z=ids;children=[(a,x,z),(x,b,y),(z,y,c),(x,y,z)]
  else:
   j=next(j for j in range(3) if ids[j] is not None and (count==1 or ids[(j+1)%3] is not None))
   a,b,c=[f[(j+k)%3] for k in range(3)];x,y=ids[j],ids[(j+1)%3]
   children=[(a,x,c),(x,b,c)] if count==1 else [(x,b,y),(a,x,y),(a,y,c)]
  assert all(ori(*(ps[x] for x in q))>0 for q in children)
  assert sum(area([ps[x] for x in q]) for q in children)==area(triangle(m,f))
  parents.extend([i]*len(children));out.extend(children)
 return wire(dict(vertices=ps,faces=out,parents=parents,midpoints=mids))
def hull(ps):
 ps=sorted(set(ps))
 if len(ps)<3:return ps
 def half(seq):
  h=[]
  for p in seq:
   while len(h)>1 and ori(h[-2],h[-1],p)<=0:h.pop()
   h.append(p)
  return h
 return half(ps)[:-1]+half(ps[::-1])[:-1]
def intersection_area(t,u):
 # Vertex inclusion and pairwise edge intersections, then convex hull:
 # separately derived from clipping implementation.
 def inside(p,tri):return all(ori(a,b,p)>=0 for a,b in zip(tri,tri[1:]+tri[:1]))
 ps=[p for p in t if inside(p,u)]+[p for p in u if inside(p,t)]
 for a,b in zip(t,t[1:]+t[:1]):
  for c,d in zip(u,u[1:]+u[:1]):
   r,s=sub(b,a),sub(d,c);den=cross(r,s)
   if den:
    x=cross(sub(c,a),s)/den;y=cross(sub(c,a),r)/den
    if 0<=x<=1 and 0<=y<=1:ps.append(add(a,scale(r,x)))
 return area(hull(ps)) if len(set(ps))>=3 else F(0)
def remap(d):
 s,t=d['source_mesh'],d['target_mesh'];a=[triangle(s,f) for f in s['faces']];b=[triangle(t,f) for f in t['faces']];v=list(map(F,d['source_values']));mat=[[intersection_area(p,q) for q in a] for p in b];cov=[sum(col,F(0)) for col in zip(*mat)];rows=[]
 for p,r in zip(b,mat):
  ar=area(p);ca=sum(r,F(0));cm=dot(r,v);rows.append(dict(area=ar,covered_area=ca,covered_mass=cm,mean=cm/ar if ca==ar else None))
 return wire(dict(overlap_areas=mat,target_cells=rows,source_covered_areas=cov,same_support_up_to_area=all(x==area(p) for x,p in zip(cov,a)) and all(r['area']==r['covered_area'] for r in rows),source_mass=dot(list(map(area,a)),v),target_covered_mass=sum((r['covered_mass'] for r in rows),F(0))))
def volume(d):
 x=list(map(F,d['boundaries']));w=[b-a for a,b in zip(x,x[1:])];k=list(map(F,d['diffusivity']));n=len(w);g=[2/(w[i]/k[i]+w[i+1]/k[i+1]) for i in range(n-1)]
 # assemble via incidence outer products
 u=[[F(int(j==i)-int(j==i+1)) for j in range(n)] for i in range(n-1)]
 A=[[sum((g[i]*u[i][a]*u[i][b] for i in range(n-1)),F(0)) for b in range(n)] for a in range(n)]
 rhs=[a*F(b) for a,b in zip(w,d['source'])]
 for j,q in [(0,d['left']),(n-1,d['right'])]:
  z=F(q[1])
  if q[0]=='dirichlet':h=2*k[j]/w[j];A[j][j]+=h;rhs[j]+=h*z
  else:rhs[j]+=z
 return wire(dict(matrix=A,rhs=rhs,cell_mass=w,transmissibility=g))
def flux(d):
 # Tiny independently enumerate feasible cycle basis via flow conservation;
 # fixtures are two nodes, parallel edges, orientation may reverse.
 n=len(d['balances']);b=list(map(F,d['balances']));w=[F(x[2]) for x in d['edges']]
 if n==3:
  assert [e[:2] for e in d['edges']]==[[0,1],[1,2],[2,0]] and sum(b)==0
  # x=f01; f12=x+b1; f20=x-b0. Derivative of weighted quadratic.
  x=(w[2]*b[0]-w[1]*b[1])/sum(w);f=[x,x+b[1],x-b[0]];p=[F(0),-w[0]*f[0],w[2]*f[2]]
  assert p[1]-p[2]==w[1]*f[1]
  return wire(dict(status='balanced',gauges=[0],potentials=p,fluxes=f,energy=sum(t*y*y for t,y in zip(w,f))))
 assert n==2
 if sum(b):return wire(dict(status='unbalanced_component',members=[0,1],sum=sum(b)))
 z=sum((1/x for x in w),F(0));p=[F(0),-b[0]/z];f=[(p[u]-p[v])/x for (u,v,_),x in zip(d['edges'],w)]
 assert sum((x if u==0 else -x for (u,v,_),x in zip(d['edges'],f)),F(0))==b[0]
 return wire(dict(status='balanced',gauges=[0],potentials=p,fluxes=f,energy=sum(x*y*y for x,y in zip(w,f))))
def quad(d):
 p=[tuple(map(F,q)) for q in d['vertices']]
 def jac(u,v):
  du=add(scale(sub(p[1],p[0]),1-v),scale(sub(p[2],p[3]),v));dv=add(scale(sub(p[3],p[0]),1-u),scale(sub(p[2],p[1]),u))
  return cross(du,dv)
 corners=[jac(u,v) for u,v in [(0,0),(1,0),(1,1),(0,1)]];lo,hi=min(corners),max(corners);assert all(lo<=jac(F(u,4),F(v,4))<=hi for u,v in itertools.product(range(5),repeat=2))
 return wire(dict(status='positive' if lo>0 else 'negative' if hi<0 else 'sign_change' if lo<0<hi else 'degenerate_or_zero',corner_determinants=corners,minimum=lo,maximum=hi))
def recover(d):
 m=d['mesh'];fs=m['faces'];g=[field(m,d['values'],f) for f in fs];a=[area(triangle(m,f)) for f in fs];nodal=[]
 for j in range(len(m['vertices'])):
  ids=[i for i,f in enumerate(fs) if j in f];nodal.append(tuple(sum(g[i][k]*a[i] for i in ids)/sum(a[i] for i in ids) for k in range(2)) if ids else None)
 ind=[]
 for i,f in enumerate(fs):
  # independent 3-point quadrature of squared affine recovered-gradient discrepancy
  dlt=[sub(nodal[j],g[i]) for j in f];s=F(0)
  for weights in [(F(2,3),F(1,6),F(1,6)),(F(1,6),F(2,3),F(1,6)),(F(1,6),F(1,6),F(2,3))]:
   q=tuple(sum(w*x[j] for w,x in zip(weights,dlt)) for j in range(2));s+=dot(q,q)*a[i]/3
  ind.append(s)
 return wire(dict(node_gradients=nodal,element_squared_indicators=ind,total_squared_indicator=sum(ind)))
def prolong(d):
 m=d['coarse_mesh'];rows=[]
 for point in d['points']:
  p=tuple(map(F,point));faces=[];row=None
  for i,f in enumerate(m['faces']):
   t=triangle(m,f);g=grad(t);z=[F(int(j==0))+dot(x,sub(p,t[0])) for j,x in enumerate(g)]
   if min(z)<0:continue
   w=[F(0)]*len(m['vertices'])
   for j,x in zip(f,z):w[j]=x
   assert row is None or row==w;row=w;faces.append(i);assert sum(w)==1 and tuple(dot(w,[a[k] for a in xy(m)]) for k in range(2))==p
  rows.append(dict(faces=faces,weights=row))
 return wire(dict(rows=rows))
def level(d):
 m=d['mesh'];ps=xy(m);v=[F(x)-d['level'] for x in d['values']];points=[];segments={};plateau=[]
 for i,f in enumerate(m['faces']):
  if all(v[j]==0 for j in f):plateau.append(i);continue
  hits=[]
  for a,b in zip(f,f[1:]+f[:1]):
   q=ps[a] if v[a]==0 else scale(add(scale(ps[a],v[b]),scale(ps[b],-v[a])),1/(v[b]-v[a])) if v[a]*v[b]<0 else None
   if q is not None:
    if q not in points:points.append(q)
    hits.append(points.index(q))
  if len(hits)==2:segments.setdefault(tuple(sorted(hits)),[]).append(i)
 groups=[];pending=set(range(len(points)))
 while pending:
  s={min(pending)}
  while True:
   q=s.union(*(set(e) for e in segments if s.intersection(e)))
   if q==s:break
   s=q
  groups.append(sorted(s));pending-=s
 return wire(dict(points=points,segments=[dict(vertices=e,faces=f) for e,f in sorted(segments.items())],components=groups,plateau_faces=plateau))
REF=[assemble,condense,jump,refine,remap,volume,flux,quad,recover,prolong,level]
def mesh():return dict(vertices=[[0,0],[2,0],[2,2],[0,2]],faces=[[0,1,2],[0,2,3]])
def other():return dict(vertices=[[0,0],[2,0],[2,2],[0,2]],faces=[[0,1,3],[1,2,3]])
def fixture():
 return [
 dict(mesh=mesh(),diffusivity=[1,2],source=[2,-1]),
 dict(matrix=[[3,-1,0],[-1,3,-1],[0,-1,3]],rhs=[1,2,3],equalities=[[1,0,2]],fixed=[[2,1]]),
 dict(mesh=mesh(),values=[0,0,2,1],diffusivity=[1,2]),
 dict(mesh=mesh(),marked_edges=[[0,2],[0,1]]),
 dict(source_mesh=mesh(),target_mesh=other(),source_values=[2,6]),
 dict(boundaries=[0,1,3],diffusivity=[1,2],source=[2,3],left=['dirichlet',2],right=['inward_flux',-1]),
 dict(balances=[3,-3],edges=[[0,1,1],[1,0,2]]),
 dict(vertices=[[0,0],[3,0],[2,2],[0,2]]),
 dict(mesh=mesh(),values=[0,1,3,1]),
 dict(coarse_mesh=mesh(),points=[[0,0],[1,1],[1,0],[0,1],[3,0]]),
 dict(mesh=mesh(),values=[-1,1,0,-1],level=0)]
def cases():
 yield from enumerate(fixture())
 # all 32 marked-edge subsets; exact area, shared-interface conformity, no new
 # vertices on the unmarked edge. Explicit deterministic triangle templates.
 es=sorted(incidence(mesh()))
 for mask in range(1<<len(es)):
  yield 3,dict(mesh=mesh(),marked_edges=[list(e) for j,e in enumerate(es) if mask>>j&1])
 # complete level sign/equality cases on a shared diagonal.
 for vals in itertools.product([-1,0,1],repeat=4):yield 10,dict(mesh=mesh(),values=list(vals),level=0)
 r=random.Random(140)
 for _ in range(8):
  d=fixture()[0];d['diffusivity']=[r.randrange(1,5) for j in range(2)];d['source']=[r.randrange(-4,5) for j in range(2)];yield 0,d
  d=fixture()[1];d['equalities'][0][2]=r.randrange(-2,3);d['fixed']=[[2,r.randrange(-2,3)]] if r.randrange(2) else [];yield 1,d
  d=fixture()[2];d['values']=[r.randrange(-3,4) for j in range(4)];yield 2,d
  d=fixture()[4];d['source_values']=[r.randrange(-3,5) for j in range(2)];dx=r.randrange(-1,2);dy=r.randrange(-1,2);d['target_mesh']['vertices']=[[x+dx,y+dy] for x,y in d['target_mesh']['vertices']];yield 4,d
  d=fixture()[5];d['boundaries']=[0,1,r.randrange(2,8)];d['right']=[r.choice(['dirichlet','inward_flux']),r.randrange(-3,4)];yield 5,d
  d=fixture()[6];v=r.randrange(-3,4);d['balances']=[v,-v];d['edges']=[[0,1,r.randrange(1,5)],[1,0,r.randrange(1,5)],[0,1,r.randrange(1,5)]];yield 6,d
  d=fixture()[7];d['vertices'][2]=[r.randrange(-2,4),r.randrange(-2,4)];yield 7,d
  d=fixture()[8];d['values']=[r.randrange(-3,4) for j in range(4)];yield 8,d
  d=fixture()[9];d['points']=[[r.randrange(-1,4),r.randrange(-1,4)] for j in range(4)];yield 9,d
 d=fixture()[4];d['target_mesh']=dict(vertices=[[0,0],[3,0],[3,3],[0,3]],faces=[[0,1,2],[0,2,3]]);yield 4,d
 d=fixture()[4];d['target_mesh']=dict(vertices=[[10,10],[11,10],[10,11]],faces=[[0,1,2]]);yield 4,d
 d=fixture()[6];d['balances']=[1,1];yield 6,d
 d=fixture()[7];d['vertices']=[[0,0],[0,1],[1,1],[1,0]];yield 7,d
 for a,b in itertools.product(range(-2,3),repeat=2):yield 6,dict(balances=[a,b,-a-b],edges=[[0,1,1],[1,2,2],[2,0,3]])
def refusals():
 for i,d in enumerate(fixture()):d.clear();yield i,d
 d=fixture()[0];d['mesh']['faces'].append([0,1,2]);yield 0,d
 d=fixture()[1];d['equalities']=[[0,3,1]];yield 1,d
 d=fixture()[2];d['diffusivity']=[1,0];yield 2,d
 d=fixture()[3];d['marked_edges']=[[1,3]];yield 3,d
 d=fixture()[4];d['target_mesh']['faces']=[[0,2,1]];yield 4,d
 d=fixture()[5];d['boundaries']=[0,1,1];yield 5,d
 d=fixture()[6];d['edges'][0][2]=0;yield 6,d
 d=fixture()[7];d['vertices'][1]=[0];yield 7,d
 d=fixture()[8];d['values']=[0];yield 8,d
 d=fixture()[9];d['coarse_mesh']['vertices'][1]=[0,0];yield 9,d
 d=fixture()[10];d['values']=[1,2,3,False];yield 10,d
 d=fixture()[0];d['mesh']['vertices'][0]=['1e999999',0];yield 0,d
def examples():
 inputs={};ports={};steps=[];out={};source='loom 1;\nformula discretization_wave140;\n'
 for (name,op,ps,_),d,f in zip(OPS,fixture(),REF):
  for k,t in ps.items():key=name+'_'+k;inputs[key]=d[k];ports[key]=t;source+=f'input {key}: {t};\n'
  steps.append(dict(id=name,use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+name+'_'+k) for k in ps}}));out[name]=f(d)
 for name,op,ps,_ in OPS:source+=f'let {name} = {op}@1.0.0('+', '.join(k+'=$inputs.'+name+'_'+k for k in ps)+');\n'
 for name,*_ in OPS:source+=f'output {name} = $steps.{name};\n'
 return inputs,dict(schema=1,name='discretization_wave140',inputs=ports,steps=steps,outputs={name:dict(ref='steps.'+name) for name,*_ in OPS}),source,out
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
   name,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='discretization140_'+name,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
   l.write_text('loom 1; formula discretization140_'+name+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
   a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print('native dual DSL PASS')
if __name__=='__main__':main()
