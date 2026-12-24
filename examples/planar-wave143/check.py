import itertools,random,json,subprocess,sys,tempfile,math
from fractions import Fraction as F
from functools import lru_cache
from pathlib import Path
P=Path(__file__).resolve().parent
OPS=[('intersection', 'math.simple_planar_polygon_intersection_area_exact_int', {'left': 'array', 'right': 'array'}, 'p143Intersection'), ('coverage', 'math.simple_planar_polygon_coverage_depth_areas_int', {'polygons': 'array'}, 'p143Coverage'), ('noding', 'math.node_planar_segment_arrangement_with_provenance_int', {'segments': 'array'}, 'p143Noding'), ('walks', 'math.audit_noded_planar_graph_boundary_walks_int', {'vertices': 'array', 'edges': 'array'}, 'p143Walks'), ('clip', 'math.classify_segment_intervals_in_simple_planar_polygon_int', {'polygon': 'array', 'segment': 'array'}, 'p143ClipSegment'), ('visibility', 'math.construct_simple_planar_polygon_vertex_visibility_graph_int', {'polygon': 'array'}, 'p143VisGraph'), ('nesting', 'math.classify_nested_planar_rings_parity_regions_int', {'rings': 'array', 'queries': 'array'}, 'p143Nesting'), ('boolean', 'math.extract_planar_polygon_boolean_boundary_edges_int', {'polygons': 'array', 'operation': 'string'}, 'p143Boolean'), ('grid', 'math.measure_simple_planar_polygon_grid_cell_fractions_int', {'polygon': 'array', 'x_boundaries': 'array', 'y_boundaries': 'array'}, 'p143Grid'), ('triangulation', 'math.minimum_squared_diagonal_simple_polygon_triangulation_int', {'polygon': 'array'}, 'p143MinTri'), ('rectangles', 'optimization.minimum_disjoint_occupied_grid_rectangle_partition_int', {'grid': 'array'}, 'p143RectPartition')]
def wire(x):
 if isinstance(x,F):return str(x)
 if isinstance(x,(list,tuple)):return [wire(v) for v in x]
 if isinstance(x,dict):return {k:wire(v) for k,v in x.items()}
 return x
def pts(p):return [tuple(map(F,x)) for x in p]
def add(a,b):return tuple(x+y for x,y in zip(a,b))
def sub(a,b):return tuple(x-y for x,y in zip(a,b))
def mul(a,t):return tuple(x*t for x in a)
def cross(a,b):return a[0]*b[1]-a[1]*b[0]
def ori(a,b,c):return cross(sub(b,a),sub(c,a))
def dot(a,b):return sum(x*y for x,y in zip(a,b))
def edges(p):return list(zip(p,p[1:]+p[:1]))
def area(p):return sum((cross(a,b) for a,b in edges(p)),F(0))/2
def on(a,b,q):return ori(a,b,q)==0 and all(min(x,y)<=z<=max(x,y) for x,y,z in zip(a,b,q))
def hits(s,t):
 a,b=s;c,d=t;r=sub(b,a);v=sub(d,c);den=cross(r,v)
 if den:
  x=cross(sub(c,a),v)/den;y=cross(sub(c,a),r)/den
  return {add(a,mul(r,x))} if 0<=x<=1 and 0<=y<=1 else set()
 return {q for q in (a,b,c,d) if on(a,b,q) and on(c,d,q)}
def cls(p,q):
 # independent signed winding number (rather than even/odd ray crossings)
 winding=0
 for a,b in edges(p):
  if on(a,b,q):return 2
  if a[1]<=q[1]<b[1] and ori(a,b,q)>0:winding+=1
  if b[1]<=q[1]<a[1] and ori(a,b,q)<0:winding-=1
 return int(winding!=0)
def critical(ps,axis):
 es=[s for p in ps for s in edges(p)]
 return sorted({v[axis] for p in ps for v in p}|{q[axis] for s,t in itertools.combinations(es,2) for q in hits(s,t)})
def scan(ps,axis):
 # Horizontal (axis=1) exact integration, independent vertical Go depth algorithm.
 other=1-axis;cs=critical(ps,axis);es=[s for p in ps for s in edges(p)];bins=[F(0)]*(len(ps)+1)
 for lo,hi in zip(cs,cs[1:]):
  mid=(lo+hi)/2
  def val(s,x):
   a,b=s;return a[other]+(x-a[axis])*(b[other]-a[other])/(b[axis]-a[axis])
  ss=[s for s in es if min(s[0][axis],s[1][axis])<mid<max(s[0][axis],s[1][axis])]
  ss.sort(key=lambda s:val(s,mid))
  for s,t in zip(ss,ss[1:]):
   y,z=val(s,mid),val(t,mid)
   if y==z:continue
   q=[None,None];q[axis]=mid;q[other]=(y+z)/2;d=sum(cls(p,q)==1 for p in ps)
   # exact midpoint quadrature for linear slice width
   bins[d]+=(hi-lo)*(z-y)
 return bins
def intersection(d):
 a,b=pts(d['left']),pts(d['right']);r=scan([a,b],1)[2];return wire(dict(left_area=area(a),right_area=area(b),intersection_area=r,union_area=area(a)+area(b)-r))
def coverage(d):
 ps=list(map(pts,d['polygons']));bins=scan(ps,1);assert sum(i*x for i,x in enumerate(bins))==sum(map(area,ps));return wire(dict(depth_areas=[dict(depth=i,area=x) for i,x in enumerate(bins) if i],union_area=sum(bins[1:],F(0)),slabs=len(critical(ps,0))-1))
def node_raw(es):
 # Compute global set of intersections, then split each segment by every point
 # lying on it, not per-owner param lists.
 p=sorted({v for s in es for v in s}|{q for a,b in itertools.combinations(es,2) for q in hits(a,b)});ids={q:i for i,q in enumerate(p)};out={}
 for k,(a,b) in enumerate(es):
  q=sorted(v for v in p if on(a,b,v))
  for x,y in zip(q,q[1:]):out.setdefault((ids[x],ids[y]),[]).append(k)
 return p,out
def noding(d):
 p,e=node_raw([tuple(pts(s)) for s in d['segments']]);return wire(dict(vertices=p,edges=sorted(e),owners=[e[k] for k in sorted(e)]))
def walks(d):
 from functools import cmp_to_key
 p=pts(d['vertices']);es=[tuple(sorted(e)) for e in d['edges']];adj=[[] for _ in p]
 for a,b in es:adj[a].append(b);adj[b].append(a)
 def order(i,a,b):
  x,y=sub(p[a],p[i]),sub(p[b],p[i]);hx=0 if x[1]>0 or x[1]==0 and x[0]>=0 else 1;hy=0 if y[1]>0 or y[1]==0 and y[0]>=0 else 1
  return hx-hy if hx!=hy else -1 if cross(x,y)>0 else 1
 for i,r in enumerate(adj):r.sort(key=cmp_to_key(lambda a,b:order(i,a,b)))
 unseen={k for a,b in es for k in [(a,b),(b,a)]};out=[]
 while unseen:
  start=min(unseen);u,v=start;path=[]
  while (u,v) in unseen:
   unseen.remove((u,v));path.append(u);u,v=v,adj[v][adj[v].index(u)-1]
  assert (u,v)==start;out.append(dict(vertices=path,signed_area=area([p[i] for i in path])))
 groups=[{i} for i in range(len(p))]
 for a,b in es:
  x=next(s for s in groups if a in s);y=next(s for s in groups if b in s)
  if x is not y:groups.remove(x);groups.remove(y);groups.append(x|y)
 assert sum((q['signed_area'] for q in out),F(0))==0
 return wire(dict(walks=out,components=len(groups),bounded_faces_euler=len(es)-len(p)+len(groups)))
def param(a,b,q):
 r=sub(b,a);return dot(sub(q,a),r)/dot(r,r)
def clip_detail(p,s):
 a,b=s;ts=sorted({F(0),F(1)}|{param(a,b,q) for e in edges(p) for q in hits(s,e)});at=lambda t:add(a,mul(sub(b,a),t));rows=[]
 for x,y in zip(ts,ts[1:]):rows.append(dict(**{'from':x,'to':y},classification=['outside','inside','boundary'][cls(p,at((x+y)/2))]))
 return rows,[t for t in ts if cls(p,at(t))==2]
def clip(d):
 r,b=clip_detail(pts(d['polygon']),tuple(pts(d['segment'])));return wire(dict(intervals=r,boundary_parameters=b))
def visibility(d):
 p=pts(d['polygon']);rows=[]
 for i,j in itertools.combinations(range(len(p)),2):
  if all(x['classification']!='outside' for x in clip_detail(p,(p[i],p[j]))[0]):
   q=sub(p[i],p[j]);rows.append(dict(a=i,b=j,distance_squared=dot(q,q)))
 return wire(dict(edges=rows))
def nesting(d):
 ps=list(map(pts,d['rings']));areas=list(map(area,ps));rows=[]
 for i,p in enumerate(ps):
  con=[j for j,q in enumerate(ps) if j!=i and cls(q,p[0])==1];rows.append(dict(parent=min(con,key=lambda j:areas[j]) if con else None,depth=len(con),area=areas[i]))
 queries=[]
 for p in pts(d['queries']):
  inside=[i for i,q in enumerate(ps) if cls(q,p)==1];bound=[i for i,q in enumerate(ps) if cls(q,p)==2];queries.append(dict(classification='boundary' if bound else 'inside' if len(inside)%2 else 'outside',containing_rings=inside,boundary_rings=bound))
 return wire(dict(rings=rows,parity_area=sum((a*(-1)**r['depth'] for a,r in zip(areas,rows)),F(0)),queries=queries))
def boolean(d):
 ps=list(map(pts,d['polygons']));es=[s for p in ps for s in edges(p)];p,ed=node_raw(es);op=d['operation'];out=[]
 def pred(x):return bool(x) if op=='union' else len(x)==len(ps) if op=='intersection' else x==[0] if op=='difference' else len(x)%2==1
 for (u,v),owners in sorted(ed.items()):
  a,b=p[u],p[v];mid=mul(add(a,b),F(1,2));dx,dy=sub(b,a);normal=(-dy,dx);scale=F(1)
  # independent rational side probes: shrink until no cross of any
  # segment except at midpoint and probe not on any boundary.
  for _ in range(100):
   l=add(mid,mul(normal,scale));r=sub(mid,mul(normal,scale))
   if all(cls(q,l)!=2 and cls(q,r)!=2 for q in ps) and all(not(hits((mid,x),s)-{mid}) for x in [l,r] for s in es):break
   scale/=2
  else:raise AssertionError('side probe')
  left=[i for i,q in enumerate(ps) if cls(q,l)==1];right=[i for i,q in enumerate(ps) if cls(q,r)==1]
  if pred(left)==pred(right):continue
  if not pred(left):u,v=v,u;left,right=right,left
  out.append(dict(**{'from':u,'to':v},left_polygons=left,right_polygons=right,source_edges=owners))
 return wire(dict(vertices=p,boundary_edges=out))
def grid(d):
 p=pts(d['polygon']);rows=[];total=F(0)
 for j,(y,Y) in enumerate(zip(d['y_boundaries'],d['y_boundaries'][1:])):
  for i,(x,X) in enumerate(zip(d['x_boundaries'],d['x_boundaries'][1:])):
   q=pts([[x,y],[X,y],[X,Y],[x,Y]]);a=scan([p,q],1)[2];total+=a;rows.append(dict(row=j,column=i,area=a,fraction=a/F((X-x)*(Y-y))))
 return wire(dict(cells=rows,covered_area=total,polygon_area=area(p)))
def triangulation(d):
 p=pts(d['polygon']);n=len(p);vis={(r['a'],r['b']) for r in visibility(d)['edges']}
 def weight(i,j):return F(0) if j==i+1 or (i,j)==(0,n-1) else dot(sub(p[i],p[j]),sub(p[i],p[j]))
 # exhaustive enumeration of all Catalan triangulations of tiny fixture,
 # ordered by recursive split; minimize exact cost then first lex recursive tree.
 @lru_cache(None)
 def trees(i,j):
  if j==i+1:return [(F(0),[])]
  if (i,j) not in vis:return []
  return [(a+b+weight(i,k)+weight(k,j),[(i,k,j)]+x+y) for k in range(i+1,j) if ori(p[i],p[k],p[j])>0 for a,x in trees(i,k) for b,y in trees(k,j)]
 cost,tri=min(trees(0,n-1),key=lambda q:q[0]);ds=sorted({tuple(sorted((a,b))) for t in tri for a,b in zip(t,t[1:]+t[:1]) if weight(*sorted((a,b)))>0});assert sum(area([p[i] for i in t]) for t in tri)==area(p)
 return wire(dict(triangles=tri,diagonals=ds,cost_squared_sum=cost))
def rectangles(d):
 g=d['grid'];h,w=len(g),len(g[0]);occ=frozenset((i,j) for i in range(h) for j in range(w) if g[i][j]);rs=[]
 for a,b,c,e in itertools.product(range(h),range(w),range(1,h+1),range(1,w+1)):
  if a<c and b<e:
   cells=frozenset(itertools.product(range(a,c),range(b,e)))
   if cells<=occ:rs.append(((a,b,c,e),cells))
 @lru_cache(None)
 def solve(s):
  if not s:return ()
  v=min(s);return min(((r,)+solve(s-c) for r,c in rs if v in c and c<=s),key=lambda q:(len(q),q))
 out=solve(occ);return wire(dict(count=len(out),rectangles=out))
REF=[intersection,coverage,noding,walks,clip,visibility,nesting,boolean,grid,triangulation,rectangles]
def L():return [[0,0],[3,0],[3,1],[1,1],[1,3],[0,3]]
def square(x=0,y=0,w=2,h=2):return [[x,y],[x+w,y],[x+w,y+h],[x,y+h]]
def triangle():return [[0,0],[4,0],[2,3]]
def fixture():
 segs=[[[0,0],[3,0]],[[1,0],[4,0]],[[0,-1],[3,2]],[[0,2],[3,-1]],[[0,0],[0,3]],[[0,3],[3,0]]]
 n=noding(dict(segments=segs))
 return [
 dict(left=L(),right=square(1,0,2,2)),
 dict(polygons=[L(),square(1,0,2,2),triangle()]),
 dict(segments=segs),
 dict(vertices=n['vertices'],edges=n['edges']),
 dict(polygon=L(),segment=[[-1,2],[4,2]]),
 dict(polygon=L()),
 dict(rings=[square(1,1,4,4),square(2,2,2,2),square(0,0,6,6),square(8,0,2,2)],queries=[[0,0],[1,2],[2,2],[3,3],[5,5],[7,1],[9,1]]),
 dict(polygons=[L(),square(1,0,2,2)],operation='xor'),
 dict(polygon=L(),x_boundaries=[-1,1,2,4],y_boundaries=[0,1,2,4]),
 dict(polygon=L()),
 dict(grid=[[True,True,False],[True,True,True],[False,True,True]])]
def cases():
 yield from enumerate(fixture())
 for mask in range(64):yield 10,dict(grid=[[bool(mask>>(i*3+j)&1) for j in range(3)] for i in range(2)])
 r=random.Random(143)
 for _ in range(8):
  q=square(r.randrange(-2,3),r.randrange(-2,3),r.randrange(1,4),r.randrange(1,4))
  yield 0,dict(left=r.choice([L(),triangle()]),right=q)
  yield 1,dict(polygons=[L(),q,triangle()])
  segs=[[[0,0],[4,0]],[[r.randrange(4),0],[5,0]],[[1,-1],[2,2]],[[0,1],[4,1]],[[0,1],[4,1]]]
  yield 2,dict(segments=segs);n=noding(dict(segments=segs));yield 3,dict(vertices=n['vertices'],edges=n['edges'])
  yield 4,dict(polygon=L(),segment=[[-1,r.randrange(0,4)],[4,r.randrange(0,4)]])
  p=r.choice([L(),q,triangle()]);yield 5,dict(polygon=p)
  yield 6,dict(rings=fixture()[6]['rings'],queries=[[r.randrange(10),r.randrange(7)] for j in range(4)])
  yield 7,dict(polygons=[L(),q],operation=r.choice(['union','intersection','difference','xor']))
  yield 8,dict(polygon=p,x_boundaries=[-3,0,1,3,6],y_boundaries=[-3,0,2,4,6])
  yield 9,dict(polygon=p)
  yield 10,dict(grid=[[bool(r.randrange(2)) for j in range(3)] for i in range(3)])
 for mode in ['union','intersection','difference','xor']:
  yield 7,dict(polygons=[square(),square()],operation=mode)
  yield 7,dict(polygons=[square(),square(2,0)],operation=mode)
 yield 2,dict(segments=[])
 yield 3,dict(vertices=[[0,0]],edges=[])
 yield 4,dict(polygon=L(),segment=[[-1,-1],[0,0]])
 yield 9,dict(polygon=[[0,0],[4,0],[4,4],[3,4],[2,1],[1,4],[0,4]])
def refusals():
 for i,d in enumerate(fixture()):d.clear();yield i,d
 d=fixture()[0];d['left']=[[0,0],[0,1],[1,0]];yield 0,d
 d=fixture()[1];d['polygons'][0]=[[0,0],[2,2],[0,2],[2,0]];yield 1,d
 d=fixture()[2];d['segments']=[[[0,0],[0,0]]];yield 2,d
 d=fixture()[3];d['vertices']=[[0,0],[2,2],[0,2],[2,0]];d['edges']=[[0,1],[2,3]];yield 3,d
 d=fixture()[4];d['segment']=[[0,0],[0,0]];yield 4,d
 d=fixture()[5];d['polygon']=[[0,0],[1,0],[2,0],[2,2],[0,2]];yield 5,d
 d=fixture()[6];d['rings']=[square(),square(2,0)];yield 6,d
 d=fixture()[7];d['operation']='unknown';yield 7,d
 d=fixture()[8];d['x_boundaries']=[0,0];yield 8,d
 d=fixture()[9];d['polygon']=[[0,0],[0,2],[2,2],[2,0]];yield 9,d
 d=fixture()[10];d['grid']=[[True,False],[True]];yield 10,d
 d=fixture()[3];d['vertices']=[['1e999999',0]];d['edges']=[];yield 3,d
def examples():
 inputs={};ports={};steps=[];out={};source='loom 1;\nformula planar_wave143;\n'
 for (name,op,ps,_),d,f in zip(OPS,fixture(),REF):
  for k,t in ps.items():key=name+'_'+k;inputs[key]=d[k];ports[key]=t;source+=f'input {key}: {t};\n'
  steps.append(dict(id=name,use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+name+'_'+k) for k in ps}}));out[name]=f(d)
 for name,op,ps,_ in OPS:source+=f'let {name} = {op}@1.0.0('+', '.join(k+'=$inputs.'+name+'_'+k for k in ps)+');\n'
 for name,*_ in OPS:source+=f'output {name} = $steps.{name};\n'
 return inputs,dict(schema=1,name='planar_wave143',inputs=ports,steps=steps,outputs={name:dict(ref='steps.'+name) for name,*_ in OPS}),source,out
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
   name,op,ports,_=OPS[ix];j.write_text(json.dumps(dict(schema=1,name='planar143_'+name,inputs=ports,steps=[dict(id='result',use=op+'@1.0.0',**{'with':{k:dict(ref='inputs.'+k) for k in ports}})],outputs=dict(result=dict(ref='steps.result')))))
   l.write_text('loom 1; formula planar143_'+name+'; '+''.join('input '+k+': '+v+'; ' for k,v in ports.items())+'let result = '+op+'@1.0.0('+', '.join(k+'=$inputs.'+k for k in ports)+'); output result=$steps.result;\n');i.write_text(json.dumps(d))
   a=call('run-text',l,'--input',i);b=call('run',j,'--input',i)
   if bad:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(ix,d,a,b)
   else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(ix,d,a,b);exact(json.loads(a.stdout),dict(result=w))
 print('native dual DSL PASS')
if __name__=='__main__':main()
