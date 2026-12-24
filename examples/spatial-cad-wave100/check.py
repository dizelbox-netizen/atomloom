"""Independent Fraction-based finite generic CAD references."""
from pathlib import Path
from fractions import Fraction as F
from itertools import combinations,product,permutations
import hashlib,json,subprocess,sys,tempfile,random
root=Path(__file__).resolve().parent
OPS=[
 ('plane','math.spatial_segment_plane_intersection_int',dict(a='array',b='array',normal='array',offset='int64'),'g100SegmentPlane'),
 ('triangle','math.spatial_segment_triangle_intersection_int',dict(a='array',b='array',triangle='array'),'g100SegmentTriangle'),
 ('nearest','math.spatial_closest_point_triangle_int',dict(point='array',triangle='array'),'g100NearestTriangle'),
 ('segments','math.spatial_closest_segment_pair_int',dict(a='array',b='array',c='array',d='array'),'g100Segments'),
 ('boxes','math.spatial_axis_box_union_volume_int',dict(boxes='records'),'g100Boxes'),
 ('moments','math.spatial_tetrahedron_uniform_second_moments_int',dict(vertices='array'),'g100Moments'),
 ('section','math.spatial_tetrahedron_plane_section_int',dict(vertices='array',normal='array',offset='int64'),'g100Section'),
 ('hull','math.spatial_convex_hull_support_facets_int',dict(points='array'),'g100Hull'),
 ('sphere','math.spatial_minimum_enclosing_sphere_int',dict(points='array'),'g100Sphere'),
 ('delaunay','math.spatial_delaunay_tetrahedra_int',dict(points='array'),'g100Delaunay'),
 ('voxel','math.voxel_exterior_cavity_faces_int',dict(dimensions='array',occupied='array'),'g100Voxel'),
]
def exact(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys()
        for k in a:exact(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):exact(x,y)
    else:assert a==b,(a,b)
def add(a,b):return tuple(x+y for x,y in zip(a,b))
def sub(a,b):return tuple(x-y for x,y in zip(a,b))
def mul(a,s):return tuple(x*s for x in a)
def dot(a,b):return sum(x*y for x,y in zip(a,b))
def cross(a,b):return (a[1]*b[2]-a[2]*b[1],a[2]*b[0]-a[0]*b[2],a[0]*b[1]-a[1]*b[0])
def det(a,b,c):return dot(a,cross(b,c))
def norm(a):return dot(a,a)
def dist(a,b):return norm(sub(a,b))
def at(a,b,t):return add(a,mul(sub(b,a),t))
def wire(p):return list(map(str,p))
def hit(a,b,lo,hi):
    p,q=at(a,b,lo),at(a,b,hi)
    if p==q:return dict(kind='point',point=wire(p),t=str(lo))
    return dict(kind='segment',first=wire(p),last=wire(q),t_min=str(lo),t_max=str(hi))
def plane(d):
    a,b,n=d['a'],d['b'],d['normal'];x=dot(n,a)-d['offset'];y=dot(n,b)-d['offset']
    if x==y:return hit(a,b,F(0),F(1)) if x==0 else dict(kind='none')
    t=F(x,x-y)
    return hit(a,b,t,t) if 0<=t<=1 else dict(kind='none')
def bary(p,t):
    # Signed projected area fractions relative to directed plane normal.
    a,b,c=t;n=cross(sub(b,a),sub(c,a));D=norm(n)
    return [F(dot(cross(sub(b,p),sub(c,p)),n),D),F(dot(cross(sub(c,p),sub(a,p)),n),D),F(dot(cross(sub(a,p),sub(b,p)),n),D)]
def triangle(d):
    a,b,t=d['a'],d['b'],d['triangle'];n=cross(sub(t[1],t[0]),sub(t[2],t[0]));x,y=dot(n,sub(a,t[0])),dot(n,sub(b,t[0]))
    if x==y==0:
        # Enumerate possible interval boundaries then test closed triangle.
        u,v=bary(a,t),bary(b,t);ts={F(0),F(1)}
        for c,z in zip(u,v):
            if c!=z:ts.add(c/(c-z))
        good=sorted(s for s in ts if 0<=s<=1 and min(bary(at(a,b,s),t))>=0)
        return hit(a,b,good[0],good[-1]) if good else dict(kind='none')
    if x==y:return dict(kind='none')
    q=F(x,x-y)
    return hit(a,b,q,q) if 0<=q<=1 and min(bary(at(a,b,q),t))>=0 else dict(kind='none')
def nearest_on(p,a,b):
    u=sub(b,a);v=norm(u);q=F(dot(sub(p,a),u),v) if v else F(0);return max(F(0),min(F(1),q))
def nearest(d):
    p,t=d['point'],d['triangle'];n=cross(sub(t[1],t[0]),sub(t[2],t[0]));weights=bary(p,t);candidates=[at(a,b,nearest_on(p,a,b)) for a,b in zip(t,t[1:]+t[:1])]
    if min(weights)>=0:candidates.append(sub(p,mul(n,F(dot(n,sub(p,t[0])),norm(n)))))
    q=min(candidates,key=lambda x:dist(p,x));return dict(point=wire(q),distance_squared=str(dist(p,q)),barycentric=wire(bary(q,t)))
def segments(d):
    a,b,c,z=[d[k] for k in 'abcd'];u,v,w=sub(b,a),sub(z,c),sub(c,a)
    pairs={(s,nearest_on(at(a,b,s),c,z)) for s in (F(0),F(1))}|{(nearest_on(at(c,z,t),a,b),t) for t in (F(0),F(1))}
    n=cross(u,v)
    if norm(n):
        # Independent cross-product line parameters.
        s=F(dot(cross(w,v),n),norm(n));t=F(dot(cross(w,u),n),norm(n))
        if 0<=s<=1 and 0<=t<=1:pairs.add((s,t))
    value,s,t=min((dist(at(a,b,s),at(c,z,t)),s,t) for s,t in pairs)
    return dict(left=wire(at(a,b,s)),right=wire(at(c,z,t)),s=str(s),t=str(t),distance_squared=str(value))
def boxes(d):
    cells=set()
    for r in d['boxes']:cells.update(product(*(range(a,b) for a,b in zip(r['min'],r['max']))))
    return dict(volume=str(len(cells)))
def moments(d):
    p=d['vertices'];mu=tuple(sum(v[i] for v in p)*F(1,4) for i in range(3));V=abs(F(det(sub(p[1],p[0]),sub(p[2],p[0]),sub(p[3],p[0])),6))
    # Integrate quadratic monomials in barycentric coordinates: diagonal
    # lambda_i^2=1/10 and distinct lambda_i lambda_j=1/20.
    raw=[[sum(F(p[a][i]*p[b][j],10 if a==b else 20) for a,b in product(range(4),repeat=2)) for j in range(3)] for i in range(3)]
    cov=[[raw[i][j]-mu[i]*mu[j] for j in range(3)] for i in range(3)]
    inertia=[[sum(cov[k][k] for k in range(3))*(i==j)-cov[i][j] for j in range(3)] for i in range(3)]
    return dict(volume=str(V),centroid=wire(mu),raw_second_moment=list(map(wire,raw)),centroidal_covariance=list(map(wire,cov)),unit_mass_centroidal_inertia=list(map(wire,inertia)))
def projection(n):
    i=next(i for i,x in enumerate(n) if x);return (i+1)%3,(i+2)%3
def turn(a,b,c,x,y):return (b[x]-a[x])*(c[y]-a[y])-(b[y]-a[y])*(c[x]-a[x])
def section(d):
    n,p,k=d['normal'],d['vertices'],d['offset'];q=set()
    for a,b in combinations(p,2):
        h=plane(dict(a=a,b=b,normal=n,offset=k))
        if h['kind']=='point':q.add(tuple(map(F,h['point'])))
        elif h['kind']=='segment':q.update(tuple(map(F,h[x])) for x in ('first','last'))
    x,y=projection(n);q=sorted(q,key=lambda p:(p[x],p[y]))
    if len(q)>2:
        # Exhaustive cyclic order with strictly positive turns, not monotone chain.
        q=list(next((q[0],)+v for v in permutations(q[1:]) if all(turn(((q[0],)+v)[i-2],((q[0],)+v)[i-1],((q[0],)+v)[i],x,y)>0 for i in range(len(q)))))
    area=(0,0,0)
    if len(q)>2:
        for i in range(len(q)):area=add(area,cross(q[i-1],q[i]))
    return dict(kind=['none','point','segment','polygon','polygon'][len(q)],vertices=list(map(wire,q)),area_squared=str(F(norm(area),4)))
def hull(d):
    p=d['points'];n=len(p);facets={}
    for i,j,k in combinations(range(n),3):
        v=cross(sub(p[j],p[i]),sub(p[k],p[i]))
        if not norm(v):continue
        sides=[dot(v,sub(x,p[i])) for x in p]
        if min(sides)<0<max(sides) or not any(sides):continue
        ids=tuple(i for i,s in enumerate(sides) if not s)
        if ids in facets:continue
        # Non-extreme iff in a segment or triangle of other coplanar points.
        extreme=[]
        for h in ids:
            others=[j for j in ids if j!=h];inside=False
            for a,b in combinations(others,2):
                if dist(p[h],at(p[a],p[b],nearest_on(p[h],p[a],p[b])))==0:inside=True
            for a,b,c in combinations(others,3):
                if norm(cross(sub(p[b],p[a]),sub(p[c],p[a]))) and min(bary(p[h],[p[a],p[b],p[c]]))>=0:inside=True
            if not inside:extreme.append(h)
        facets[ids]=dict(vertices=extreme,coplanar_points=list(ids))
    return dict(facets=[facets[k] for k in sorted(facets,key=lambda x:sum(1<<i for i in x))])
def circum(p):
    a=p[0]
    if len(p)==1:return tuple(map(F,a)),F(0)
    u=sub(p[1],a)
    if len(p)==2:c=add(a,mul(u,F(1,2)))
    elif len(p)==3:
        v=sub(p[2],a);n=cross(u,v)
        if not norm(n):return None
        c=add(a,mul(add(mul(cross(v,n),norm(u)),mul(cross(n,u),norm(v))),F(1,2*norm(n))))
    else:
        v,w=sub(p[2],a),sub(p[3],a);D=det(u,v,w)
        if not D:return None
        c=add(a,mul(add(add(mul(cross(v,w),norm(u)),mul(cross(w,u),norm(v))),mul(cross(u,v),norm(w))),F(1,2*D)))
    return c,dist(c,a)
def sphere(d):
    p=d['points'];valid=[]
    for k in range(1,min(4,len(p))+1):
        for ids in combinations(range(len(p)),k):
            s=circum([p[i] for i in ids])
            if s and all(dist(s[0],v)<=s[1] for v in p):valid.append((s[1],sum(1<<i for i in ids),s[0],ids))
    r,_,c,ids=min(valid);return dict(center=wire(c),radius_squared=str(r),support=list(ids))
def delaunay(d):
    p=d['points'];out=[]
    for ids in combinations(range(len(p)),4):
        c,r=circum([p[i] for i in ids]);others=[dist(c,v) for i,v in enumerate(p) if i not in ids]
        assert r not in others
        if all(x>r for x in others):out.append(ids)
    return dict(tetrahedra=[list(x) for x in sorted(out,key=lambda x:sum(1<<i for i in x))])
def voxel(d):
    shape=d['dimensions'];occupied=set(map(tuple,d['occupied']));empty=set(product(*(range(n) for n in shape)))-occupied
    dirs=[(1,0,0),(-1,0,0),(0,1,0),(0,-1,0),(0,0,1),(0,0,-1)]
    exterior=sum(add(p,v) not in empty and add(p,v) not in occupied for p in occupied for v in dirs)
    cav=[];inter=0
    while empty:
        start=min(empty);component={start};queue=[start];empty.remove(start);face=0;boundary=False
        while queue:
            a=queue.pop();boundary|=any(x==0 or x==shape[i]-1 for i,x in enumerate(a))
            for v in dirs:
                b=add(a,v)
                if b in occupied:face+=1
                if b in empty:component.add(b);empty.remove(b);queue.append(b)
        if boundary:exterior+=face
        else:inter+=face;cav.append(dict(first=list(start),cells=len(component),faces=face))
    return dict(exterior_faces=exterior,cavity_faces=inter,cavities=cav,occupied_count=len(occupied))
ORACLE=dict(plane=plane,triangle=triangle,nearest=nearest,segments=segments,boxes=boxes,moments=moments,section=section,hull=hull,sphere=sphere,delaunay=delaunay,voxel=voxel)
T=[[0,0,0],[2,0,0],[0,2,0],[0,0,2]]
TR=T[:3]
def cases():
    rng=random.Random(100)
    for i in range(9):
        a=[rng.randint(-2,3) for _ in range(3)];b=[rng.randint(-2,3) for _ in range(3)]
        yield 'plane',dict(a=a,b=b,normal=[0,0,1],offset=i%3-1)
        yield 'triangle',dict(a=a,b=b,triangle=TR)
        yield 'nearest',dict(point=a,triangle=TR)
        yield 'segments',dict(a=a,b=b,c=[0,0,1],d=[2,i%3,1])
        yield 'boxes',dict(boxes=[dict(min=[0,0,0],max=[2,2,2]),dict(min=[i%3,1,1],max=[i%3+2,3,3])])
        p=[add(t,[i-4,0,i%2]) for t in T];p=[list(x) for x in p]
        yield 'moments',dict(vertices=p);yield 'section',dict(vertices=p,normal=[1,1,1],offset=i%4+i-4+i%2)
        yield 'hull',dict(points=p+[[i-4+1,0,i%2]]) # non-extreme point on an edge
        yield 'sphere',dict(points=p)
        # Four independent tetra vertices; additional general-position case below.
        yield 'delaunay',dict(points=p)
        occ=[[x,y,z] for x,y,z in product(range(3),repeat=3) if rng.randrange(3)!=0]
        yield 'voxel',dict(dimensions=[3,3,3],occupied=occ)
    yield 'triangle',dict(a=[-1,1,0],b=[3,1,0],triangle=TR)
    yield 'segments',dict(a=[0,0,0],b=[2,0,0],c=[1,0,0],d=[3,0,0])
    yield 'segments',dict(a=[0,0,0],b=[0,0,0],c=[1,0,0],d=[1,0,0])
    yield 'section',dict(vertices=T,normal=[0,0,1],offset=0)
    yield 'sphere',dict(points=[[0,0,0],[2,0,0],[1,0,0]])
    yield 'delaunay',dict(points=T+[[2,2,3]])
BAD=[
 ('plane',dict(a=[0,0,0],b=[1,0,0],normal=[0,0,0],offset=0)),
 ('triangle',dict(a=[0,0,0],b=[1,0,0],triangle=[[0,0,0],[1,0,0],[2,0,0]])),
 ('nearest',dict(point=[0,0,0],triangle=[[0,0,0],[0,0,0],[1,0,0]])),
 ('segments',dict(a=[0,0,0],b=[1000001,0,0],c=[0,0,0],d=[1,0,0])),
 ('boxes',dict(boxes=[dict(min=[0,0,0],max=[0,1,1])])),
 ('moments',dict(vertices=[[0,0,0],[1,0,0],[0,1,0],[1,1,0]])),
 ('section',dict(vertices=T,normal=[0,0,0],offset=0)),
 ('hull',dict(points=[[0,0,0],[1,0,0],[0,1,0],[1,1,0]])),
 ('sphere',dict(points=[[0,0,0],[0,0,0]])),
 ('delaunay',dict(points=T+[[2,2,2]])),
 ('voxel',dict(dimensions=[2,2,2],occupied=[[0,0,0],[0,0,0]])),
]
def fixture():
    d=json.loads((root/'input.json').read_bytes());e=json.loads((root/'expected.json').read_bytes())
    for key,_,ports,_ in OPS:exact(ORACLE[key]({k:d[key+'_'+k] for k in ports}),e[key])
    exact(e['boxes']['volume'],'15');exact(e['voxel']['cavity_faces'],6)
def run():
    fixture();positive=list(cases())
    for key,d in positive:ORACLE[key](d)
    if sys.argv[1:]==['--oracle-only']:print(f'PASS independent spatial CAD fixture and {len(positive)} reference cases; native not executed');return
    binary=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(binary.read_bytes()).hexdigest()==sys.argv[2]
    def cli(cmd,f,i,ok):
        p=subprocess.run([str(binary),cmd,str(f),'--input',str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
        if ok:assert p.returncode==0 and not p.stderr,(p.returncode,p.stderr);return p.stdout
        assert p.returncode!=0 and not p.stdout,(p.returncode,p.stdout)
    a,b=[cli(c,root/f,root/'input.json',True) for c,f in [('run','formula.json'),('run-text','formula.loom')]];assert a==b;exact(json.loads(a),json.loads((root/'expected.json').read_bytes()))
    defs={k:(op,ps) for k,op,ps,_ in OPS}
    with tempfile.TemporaryDirectory(prefix='atomloom-spatial-cad100-') as t:
        p=Path(t);j=p/'f.json';l=p/'f.loom';i=p/'input.json'
        def check(key,d,ok):
            op,ps=defs[key];j.write_text(json.dumps(dict(schema=1,name='spatial_cad_demo',inputs=ps,steps=[dict(id='answer',use=op+'@1.0.0',**{'with':{k:{'ref':'inputs.'+k} for k in ps}})],outputs={'answer':{'ref':'steps.answer'}})))
            l.write_text('loom 1; formula spatial_cad_demo; '+' '.join(f'input {k}: {v};' for k,v in ps.items())+' let answer = '+op+'@1.0.0('+','.join(k+'=$inputs.'+k for k in ps)+'); output answer=$steps.answer;')
            i.write_text(json.dumps(d));a,b=[cli(c,f,i,ok) for c,f in [('run',j),('run-text',l)]]
            if ok:assert a==b;exact(json.loads(a),dict(answer=ORACLE[key](d)))
        for key,d in positive:check(key,d,True)
        for key,d in BAD:check(key,d,False)
    print(f'PASS exact 11-op fixture, {len(positive)} dual-DSL positive and {len(BAD)} whole refusals')
if __name__=='__main__':run()
