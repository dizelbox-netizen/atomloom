"""Independent geometric and optimization oracles, both DSLs, synthetic planar data."""
from fractions import Fraction as F
from itertools import combinations
from math import comb
from functools import lru_cache
from pathlib import Path
import heapq,json,random,subprocess,sys,tempfile
cli=Path(sys.argv[1]).resolve();rng=random.Random(1118);lo,hi=-(1<<63),(1<<63)-1
def rat(x):return {"numerator":str(x.numerator),"denominator":str(x.denominator)}
def rp(p):return dict(x=rat(p[0]),y=rat(p[1]))
def pt(p):return dict(x=p[0],y=p[1])
def pts(p):return list(map(pt,p))
def sub(a,b):return a[0]-b[0],a[1]-b[1]
def cross(a,b):return a[0]*b[1]-a[1]*b[0]
def orient(a,b,c):return cross(sub(b,a),sub(c,a))
def sides(p):return list(zip(p,p[1:]+p[:1]))
def area(p):return abs(F(sum(cross(a,b) for a,b in sides(p)),2))
def on(a,b,p):return orient(a,b,p)==0 and all(min(u,v)<=x<=max(u,v) for u,v,x in zip(a,b,p))
def inside(p,x):
 if any(on(a,b,x) for a,b in sides(p)):return "boundary"
 crossings=sum((a[1]>x[1])!=(b[1]>x[1]) and F(b[0]-a[0],b[1]-a[1])*(x[1]-a[1])+a[0]>x[0] for a,b in sides(p))
 return "inside" if crossings%2 else "outside"
def hull(points):
 pts0=sorted(set(points))
 if len(pts0)<2:return pts0
 def half(values):
  out=[]
  for p in values:
   while len(out)>1 and orient(out[-2],out[-1],p)<=0:out.pop()
   out.append(p)
  return out
 return half(pts0)[:-1]+half(reversed(pts0))[:-1]
def cut_intersection(a,b,c,d):
 x,y=sub(b,a),sub(d,c);den=cross(x,y)
 if not den:return []
 t=F(cross(sub(c,a),y),den);u=F(cross(sub(c,a),x),den)
 return [tuple(F(v)+t*w for v,w in zip(a,x))] if 0<=t<=1 and 0<=u<=1 else []
def convex_intersection_area(a,b):
 candidates=[x for x in a if inside(b,x)!="outside"]+[x for x in b if inside(a,x)!="outside"]
 candidates+=[q for x,y in sides(a) for u,v in sides(b) for q in cut_intersection(x,y,u,v)]
 return area(hull(candidates))
def clip(a,b,rect):
 d=sub(b,a);ts={F(0),F(1)}
 for i in range(2):
  if d[i]:
   for x in (rect[i],rect[i+2]):ts.add(F(x-a[i],d[i]))
 def at(t):return tuple(F(x)+t*v for x,v in zip(a,d))
 valid=sorted(t for t in ts if 0<=t<=1 and all(rect[i]<=at(t)[i]<=rect[i+2] for i in range(2)))
 if not valid:return dict(kind="none",t_start=None,t_end=None,start=None,end=None)
 l,h=valid[0],valid[-1];s,e=at(l),at(h)
 return dict(kind="point" if s==e else "segment",t_start=rat(l),t_end=rat(h),start=rp(s),end=rp(e))
@lru_cache(maxsize=None)
def optimal_huffman_cost(w):
 if len(w)<=1:return 0
 return min(w[i]+w[j]+optimal_huffman_cost(tuple(sorted([v for k,v in enumerate(w) if k not in (i,j)]+[w[i]+w[j]]))) for i,j in combinations(range(len(w)),2))
ports={
 "math.planar_polygon_lattice_counts_int":{"points":"records"},
 "math.planar_clip_segment_rectangle_int":{"a":"object","b":"object","rectangle":"object"},
 "math.planar_convex_intersection_area_int":{"left":"records","right":"records"},
 "math.bezier_evaluate_rational_int":{"points":"records","numerator":"int64","denominator":"int64"},
 "optimization.huffman_code_lengths_int":{"weights":"array"},
 "optimization.maximum_bounded_subarray_int":{"samples":"array","min_length":"int64","max_length":"int64"},
}
with tempfile.TemporaryDirectory(prefix="exact-geometry-opt-") as tmp:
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
  w,h=rng.randrange(2,7),rng.randrange(2,7);s,t=rng.randrange(1,w),rng.randrange(1,h)
  p0=[(0,0),(w,0),(w,t),(s,t),(s,h),(0,h)]
  if rng.randrange(2):p0.reverse()
  x,y=rng.randrange(-3,4),rng.randrange(-3,4);p0=[(a+x,b+y) for a,b in p0]
  counts={k:0 for k in ("inside","boundary","outside")}
  for a in range(x,x+w+1):
   for b in range(y,y+h+1):counts[inside(p0,(a,b))]+=1
  assert run("math.planar_polygon_lattice_counts_int",dict(points=pts(p0)))==dict(twice_area=str(int(2*area(p0))),boundary_points=str(counts["boundary"]),interior_points=str(counts["inside"]))
  a,b=[tuple(rng.choice([lo,hi,-3,0,3]) for i in range(2)) for j in range(2)]
  rect=(-2,-2,2,2);rd=dict(zip(["x1","y1","x2","y2"],rect))
  assert run("math.planar_clip_segment_rectangle_int",dict(a=pt(a),b=pt(b),rectangle=rd))==clip(a,b,rect)
  def polygon():
   while True:
    p=hull([(rng.randrange(-5,6),rng.randrange(-5,6)) for j in range(6)])
    if len(p)>=3 and area(p)>0:
     if rng.randrange(2):p.reverse()
     return p
  a,b=polygon(),polygon();overlap=convex_intersection_area(a,b)
  assert run("math.planar_convex_intersection_area_int",dict(left=pts(a),right=pts(b)))==dict(intersection_area=rat(overlap),union_area=rat(area(a)+area(b)-overlap))
  a=[tuple(rng.choice([lo,hi,-1,0,2]) for i in range(2)) for j in range(rng.randrange(1,7))];den=rng.choice([1,2,3,hi]);num=rng.randrange(den+1);t=F(num,den);degree=len(a)-1
  expected=tuple(sum(F(v[i])*comb(degree,j)*t**j*(1-t)**(degree-j) for j,v in enumerate(a)) for i in range(2))
  assert run("math.bezier_evaluate_rational_int",dict(points=pts(a),numerator=num,denominator=den))==rp(expected)
  weights=[rng.choice([1,2,3,hi]) for j in range(rng.randrange(1,7))]
  heap=[(w,j,[j]) for j,w in enumerate(weights)];heapq.heapify(heap);lengths=[0]*len(weights)
  while len(heap)>1:
   w1,i,a=heapq.heappop(heap);w2,j,b=heapq.heappop(heap)
   for k in a+b:lengths[k]+=1
   heapq.heappush(heap,(w1+w2,min(i,j),a+b))
  cost=sum(w*l for w,l in zip(weights,lengths));assert cost==optimal_huffman_cost(tuple(sorted(weights)))
  assert run("optimization.huffman_code_lengths_int",dict(weights=weights))==dict(lengths=lengths,weighted_length=str(cost))
  a=[rng.choice([lo,hi,-1,0,2]) for j in range(rng.randrange(1,15))];minlen=rng.randrange(1,len(a)+1);maxlen=rng.randrange(minlen,len(a)+1)
  neg,s,e=min((-sum(a[i:j]),i,j) for i in range(len(a)) for j in range(i+minlen,min(len(a),i+maxlen)+1))
  assert run("optimization.maximum_bounded_subarray_int",dict(samples=a,min_length=minlen,max_length=maxlen))==dict(start=s,end=e,sum=str(-neg))
 # Actual caps and extreme geometry.
 assert run("math.bezier_evaluate_rational_int",dict(points=pts([(hi,lo)]*32),numerator=hi,denominator=hi))==rp((F(hi),F(lo)))
 assert run("optimization.huffman_code_lengths_int",dict(weights=[hi]*128))==dict(lengths=[7]*128,weighted_length=str(7*128*hi))
 assert run("optimization.maximum_bounded_subarray_int",dict(samples=[hi]*4096,min_length=1,max_length=4096))==dict(start=0,end=4096,sum=str(4096*hi))
 w=[(lo,lo),(hi,lo),(hi,hi),(lo,hi)]
 result=run("math.planar_polygon_lattice_counts_int",dict(points=pts(w)));d=hi-lo
 assert result==dict(twice_area=str(2*d*d),boundary_points=str(4*d),interior_points=str((d-1)**2))
 assert run("math.planar_convex_intersection_area_int",dict(left=pts(w),right=pts(w)))==dict(intersection_area=rat(F(d*d)),union_area=rat(F(d*d)))
 for name,inp in [
  ("math.planar_polygon_lattice_counts_int",dict(points=pts([(0,0),(2,2),(0,2),(2,0)]))),
  ("math.planar_polygon_lattice_counts_int",dict(points=pts([(0,0)]*257))),
  ("math.planar_clip_segment_rectangle_int",dict(a=pt((0,0)),b=pt((1,1)),rectangle=dict(x1=1,y1=0,x2=0,y2=1))),
  ("math.planar_convex_intersection_area_int",dict(left=pts([(0,0),(2,0),(1,1),(2,2),(0,2)]),right=pts([(0,0),(2,0),(2,2),(0,2)]))),
  ("math.bezier_evaluate_rational_int",dict(points=pts([(0,0)]),numerator=2,denominator=1)),
  ("math.bezier_evaluate_rational_int",dict(points=pts([(0,0)]*33),numerator=1,denominator=2)),
  ("optimization.huffman_code_lengths_int",dict(weights=[1,0])),
  ("optimization.huffman_code_lengths_int",dict(weights=[1]*129)),
  ("optimization.maximum_bounded_subarray_int",dict(samples=[1,2],min_length=2,max_length=1)),
 ]:run(name,inp,reject=True)
 print(f"PASS {count} independent exact geometry and optimization cases/{refusals} refusals both DSL")
