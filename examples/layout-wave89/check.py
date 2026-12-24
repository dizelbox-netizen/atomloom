"""Independent exact references for supplied page metadata, no actual document read."""
from pathlib import Path
from fractions import Fraction as F
from itertools import combinations,product
import argparse,json,random,subprocess,tempfile,math
HERE=Path(__file__).resolve().parent
OPS=[
("lines","layout.group_baseline_token_lines_int",dict(tokens="records",tolerance="int64")),
("xy","layout.recursive_xy_whitespace_order_int",dict(boxes="records",minimum_gap="int64")),
("grid","layout.reconstruct_ruled_table_cells_int",dict(x_edges="array",y_edges="array",horizontal="records",vertical="records")),
("assign","layout.assign_boxes_to_cells_int",dict(boxes="records",cells="records",minimum_numerator="int64",minimum_denominator="int64")),
("margins","layout.repeated_margin_fingerprints_int",dict(page_heights="array",tokens="records",band_numerator="int64",band_denominator="int64",minimum_pages="int64")),
("precedence","layout.reading_order_precedence_int",dict(boxes="records")),
("captions","layout.match_adjacent_captions_int",dict(figures="records",captions="records",direction="string",maximum_gap="int64",minimum_numerator="int64",minimum_denominator="int64")),
("breaks","layout.minimum_ragged_line_breaks_int",dict(widths="array",line_width="int64",gap="int64")),
("align","layout.align_ordered_box_sequences_int",dict(left="records",right="records",minimum_numerator="int64",minimum_denominator="int64")),
("selection","layout.selection_span_boxes_int",dict(runs="records",start="int64",end="int64")),
("empty","layout.maximum_empty_page_rectangle_int",dict(page="object",obstacles="records")),
]
K=("x0","y0","x1","y1")
def box(*v):return dict(zip(K,v))
def bbox(rows):return box(min(r["x0"] for r in rows),min(r["y0"] for r in rows),max(r["x1"] for r in rows),max(r["y1"] for r in rows))
def over(a,b,c,d):return max(0,min(b,d)-max(a,c))
def inter(a,b):return over(a["x0"],a["x1"],b["x0"],b["x1"])*over(a["y0"],a["y1"],b["y0"],b["y1"])
def area(a):return (a["x1"]-a["x0"])*(a["y1"]-a["y0"])
def iou(a,b):x=inter(a,b);return F(x,area(a)+area(b)-x)
def ratio(x):return F(x["minimum_numerator"],x["minimum_denominator"])
def reference(k,x):
 if k=="lines":
  t=x["tokens"];remaining=set(range(len(t)));out=[]
  while remaining:
   b=min(t[i]["baseline"] for i in remaining);g=[i for i in remaining if t[i]["baseline"]-b<=x["tolerance"]];remaining.difference_update(g);g.sort(key=lambda i:(t[i]["x0"],t[i]["x1"],i))
   out.append(dict(members=g,box=bbox([t[i] for i in g]),baseline_min=b,baseline_max=max(t[i]["baseline"] for i in g)))
  return dict(lines=out)
 if k=="xy":
  b=x["boxes"];cuts=[];order=[]
  def visit(g):
   if not g:return
   candidates=[]
   # Brute all disjoint nonempty binary partitions induced by interval gaps.
   for ax in ("x","y"):
    lo=ax+"0";hi=ax+"1"
    for r in sorted({b[i][hi] for i in g}):
     left=[i for i in g if b[i][hi]<=r];right=[i for i in g if i not in left]
     if not left or not right:continue
     a=max(b[i][hi] for i in left);z=min(b[i][lo] for i in right)
     if z-a>=x["minimum_gap"]:candidates.append((-(z-a),ax,a,z,left,right))
   if not candidates:order.extend(sorted(g,key=lambda i:(b[i]["y0"],b[i]["x0"],i)));return
   _,ax,a,z,left,right=min(candidates);cuts.append(dict(axis=ax,gap_start=a,gap_end=z,before=left,after=right));visit(left);visit(right)
  visit(list(range(len(b))));return dict(order=order,cuts=cuts)
 if k=="grid":
  X,Y=x["x_edges"],x["y_edges"];C,R=len(X)-1,len(Y)-1
  H={(a["row"],c) for a in x["horizontal"] for c in range(a["start_col"],a["end_col"])}
  V={(a["col"],r) for a in x["vertical"] for r in range(a["start_row"],a["end_row"])}
  assert all((0,c) in H and (R,c) in H for c in range(C)) and all((0,r) in V and (C,r) in V for r in range(R))
  cells={(r,c) for r in range(R) for c in range(C)};sets=[{p} for p in sorted(cells)]
  def union(a,b):
   p=next(s for s in sets if a in s);q=next(s for s in sets if b in s)
   if p is not q:p.update(q);sets.remove(q)
  for r,c in sorted(cells):
   if r+1<R and (r+1,c) not in H:union((r,c),(r+1,c))
   if c+1<C and (c+1,r) not in V:union((r,c),(r,c+1))
  out=[]
  for s in sorted(sets,key=min):
   r0=min(r for r,c in s);r1=max(r for r,c in s)+1;c0=min(c for r,c in s);c1=max(c for r,c in s)+1
   assert s==set(product(range(r0,r1),range(c0,c1)))
   assert all((r,c) not in H for r in range(r0+1,r1) for c in range(c0,c1))
   assert all((c,r) not in V for c in range(c0+1,c1) for r in range(r0,r1))
   out.append(dict(row_start=r0,row_end=r1,col_start=c0,col_end=c1,box=box(X[c0],Y[r0],X[c1],Y[r1])))
  return dict(cells=out)
 if k=="assign":
  out=[]
  for i,b in enumerate(x["boxes"]):
   fractions=[F(inter(b,c),area(b)) for c in x["cells"]];best=max([F(0)]+fractions);ties=[j for j,v in enumerate(fractions) if v==best and v>0 and v>=ratio(x)]
   out.append(dict(ordinal=i,status="unassigned" if not ties else "assigned" if len(ties)==1 else "ambiguous",cell=ties[0] if len(ties)==1 else None,best_overlap_fraction=str(best),eligible_best_cells=ties))
  return dict(assignments=out)
 if k=="margins":
  groups={};band=F(x["band_numerator"],x["band_denominator"])
  for i,t in enumerate(x["tokens"]):
   h=x["page_heights"][t["page"]]
   for side,d in (("top",t["y1"]),("bottom",h-t["y0"])):
    if F(d,h)<=band:groups.setdefault((side,t["signature"]),[]).append(i)
  out=[]
  for (side,sig),ids in sorted(groups.items()):
   pages=sorted({x["tokens"][i]["page"] for i in ids})
   if len(pages)>=x["minimum_pages"]:out.append(dict(side=side,signature=sig,pages=pages,members=ids))
  return dict(groups=out)
 if k=="precedence":
  b=x["boxes"];edges=[]
  for i,a in enumerate(b):
   for j,c in enumerate(b):
    if i!=j and (a["y1"]<=c["y0"] and over(a["x0"],a["x1"],c["x0"],c["x1"])>0 or a["x1"]<=c["x0"] and over(a["y0"],a["y1"],c["y0"],c["y1"])>0):edges.append([i,j])
  remaining=set(range(len(b)));order=[];amb=[]
  while remaining:
   can=sorted(i for i in remaining if not any(a in remaining and c==i for a,c in edges))
   if not can:break
   if len(can)>1:amb.append(can)
   order.append(can[0]);remaining.remove(can[0])
  return dict(edges=edges,order=order,ambiguous_frontiers=amb,unresolved=sorted(remaining),acyclic=not remaining)
 if k=="captions":
  out=[]
  for i,c in enumerate(x["captions"]):
   eligible=[]
   for j,f in enumerate(x["figures"]):
    d=f["y0"]-c["y1"] if x["direction"]=="above" else c["y0"]-f["y1"]
    o=over(c["x0"],c["x1"],f["x0"],f["x1"])
    if 0<=d<=x["maximum_gap"] and o>0 and F(o,c["x1"]-c["x0"])>=ratio(x):eligible.append((d,j))
   g=min((d for d,j in eligible),default=None);ties=[j for d,j in eligible if d==g]
   out.append(dict(caption=i,status="unassigned" if not ties else "assigned" if len(ties)==1 else "ambiguous",figure=ties[0] if len(ties)==1 else None,gap=g,best_figures=ties))
  return dict(matches=out)
 if k=="breaks":
  w=x["widths"];W=x["line_width"];gap=x["gap"];n=len(w);best=None
  for mask in range(1<<max(0,n-1)):
   ends=[i for i in range(1,n) if mask&(1<<(i-1))]+([n] if n else []);s=0;rows=[];penalty=0
   for e in ends:
    d=sum(w[s:e])+gap*(e-s-1)
    if d>W:break
    if e<n:penalty+=(W-d)**2
    rows.append(dict(start=s,end=e,width=d));s=e
   else:
    key=(penalty,ends)
    if best is None or key<best[0]:best=(key,rows)
  return dict(lines=best[1],penalty=str(best[0][0]))
 if k=="align":
  a,b=x["left"],x["right"];best=None
  for n in range(min(len(a),len(b))+1):
   for L in combinations(range(len(a)),n):
    for R in combinations(range(len(b)),n):
     pairs=list(zip(L,R));v=[iou(a[i],b[j]) for i,j in pairs]
     if any(q<=0 or q<ratio(x) for q in v):continue
     score=sum(v,F(0));key=(-n,-score,pairs)
     if best is None or key<best[0]:best=key,v
  key,v=best;return dict(pairs=[dict(left=i,right=j,iou=str(q)) for (i,j),q in zip(key[2],v)],matched_count=-key[0],sum_iou=str(-key[1]))
 if k=="selection":
  g={};r=x["runs"];covered=0
  for i,t in enumerate(r):
   n=over(x["start"],x["end"],t["start"],t["end"])
   if n:g.setdefault(t["line"],[]).append((i,n));covered+=n
  return dict(groups=[dict(line=k,box=bbox([r[i] for i,n in v]),covered_length=sum(n for i,n in v),members=[i for i,n in v]) for k,v in g.items()],covered_length=covered,uncovered_length=x["end"]-x["start"]-covered)
 if k=="empty":
  page=x["page"];b=x["obstacles"];xs=sorted({v[k] for v in [page]+b for k in ("x0","x1")});ys=sorted({v[k] for v in [page]+b for k in ("y0","y1")})
  # Full four-edge enumeration independent of vertical gap sweep.
  best=None
  for (a,c),(d,e) in product(combinations(xs,2),combinations(ys,2)):
   r=box(a,d,c,e)
   if any(inter(r,v)>0 for v in b):continue
   key=(-area(r),a,d,c,e)
   if best is None or key<best[0]:best=(key,r)
  return dict(area=-best[0][0],rectangle=best[1]) if best else dict(area=0,rectangle=None)
 raise AssertionError(k)
def grid_fixture(C,R,merge=False):
 H=[dict(row=r,start_col=0,end_col=C) for r in range(R+1)]
 V=[dict(col=c,start_row=0,end_row=R) for c in range(C+1) if not (merge and c==1)]
 if merge and R>1:V.append(dict(col=1,start_row=1,end_row=R))
 return dict(x_edges=list(range(0,10*(C+1),10)),y_edges=list(range(0,10*(R+1),10)),horizontal=H,vertical=V)
FIX={
 "lines":dict(tokens=[dict(**box(5,0,8,5),baseline=4),dict(**box(0,0,3,5),baseline=3),dict(**box(1,7,5,10),baseline=9)],tolerance=1),
 "xy":dict(boxes=[box(0,0,4,2),box(10,0,14,2),box(0,8,4,10),box(10,8,14,10)],minimum_gap=2),
 "grid":grid_fixture(2,2,True),
 "assign":dict(boxes=[box(2,1,18,8),box(8,11,12,19),box(20,20,25,25)],cells=[box(0,0,20,10),box(0,10,10,20),box(10,10,20,20)],minimum_numerator=1,minimum_denominator=3),
 "margins":dict(page_heights=[100,200,100],tokens=[dict(**box(0,1,4,9),page=0,signature="header"),dict(**box(0,3,4,18),page=1,signature="header"),dict(**box(0,90,3,99),page=0,signature="footer"),dict(**box(0,91,3,100),page=2,signature="footer"),dict(**box(0,40,3,50),page=2,signature="header")],band_numerator=1,band_denominator=10,minimum_pages=2),
 "precedence":dict(boxes=[box(0,1,4,3),box(8,1,12,3),box(0,6,5,9),box(9,5,12,7)]),
 "captions":dict(figures=[box(0,0,4,5),box(6,0,10,5)],captions=[box(0,6,10,8),box(1,6,4,7),box(10,6,12,8)],direction="below",maximum_gap=3,minimum_numerator=1,minimum_denominator=4),
 "breaks":dict(widths=[3,4,2,5,1,4],line_width=9,gap=1),
 "align":dict(left=[box(0,0,4,4),box(0,6,4,10),box(9,0,14,4)],right=[box(0,0,3,4),box(0,6,4,10),box(8,0,14,4)],minimum_numerator=1,minimum_denominator=2),
 "selection":dict(runs=[dict(**box(1,0,4,3),start=0,end=3,line=1),dict(**box(5,0,8,3),start=4,end=6,line=1),dict(**box(0,5,4,8),start=7,end=11,line=2)],start=2,end=10),
 "empty":dict(page=box(0,0,20,20),obstacles=[box(4,0,8,10),box(12,8,16,20)]),
}
def bundle():
 ins={};data={};steps=[];outputs={};code=["loom 1;","formula layout_lab;"]
 for k,op,ports in OPS:
  for p,t in ports.items():
   if k=="assign" and p=="cells":continue
   ins[k+"_"+p]=t;data[k+"_"+p]=FIX[k][p];code.append(f"input {k}_{p}: {t};")
  if k=="assign":
   steps.append(dict(id="grid_cells",use="object.get_records@1.0.0",with_={}))
   steps[-1]={"id":"grid_cells","use":"object.get_records@1.0.0","with":{"object":{"ref":"steps.grid"},"field":{"value":"cells"}}}
   steps.append({"id":"cell_boxes","use":"records.project_pointers@1.0.0","with":{"rows":{"ref":"steps.grid_cells"},"columns":{"value":{p:"/box/"+p for p in K}},"missing":{"value":"error"}}})
  args={p:{"ref":"steps.cell_boxes" if k=="assign" and p=="cells" else "inputs."+k+"_"+p} for p in ports}
  steps.append({"id":k,"use":op+"@1.0.0","with":args});outputs[k]={"ref":"steps."+k}
 for s in steps:
  args=", ".join(k+" = "+("$"+v["ref"] if "ref" in v else json.dumps(v["value"],ensure_ascii=False)) for k,v in s["with"].items())
  code.append(f"let {s['id']} = {s['use']}({args});")
 for k,v in outputs.items():code.append(f"output {k} = ${v['ref']};")
 expect={k:reference(k,FIX[k]) for k,_,_ in OPS}
 expect["assign"]=reference("assign",dict(FIX["assign"],cells=[c["box"] for c in expect["grid"]["cells"]]))
 return dict(schema=1,name="layout_lab",inputs=ins,steps=steps,outputs=outputs),"\n".join(code)+"\n",data,expect
def cases():
 for k,_,_ in OPS:yield k,FIX[k]
 rng=random.Random(8901)
 def random_box():
  a,b=rng.randint(0,10),rng.randint(0,10);return box(a,b,a+rng.randint(1,5),b+rng.randint(1,5))
 for _ in range(12):
  b=[random_box() for i in range(rng.randint(0,5))]
  yield "lines",dict(tokens=[dict(**v,baseline=rng.randint(v["y0"],v["y1"])) for v in b],tolerance=rng.randint(0,4))
  yield "xy",dict(boxes=b,minimum_gap=rng.randint(1,3))
  C,R=rng.randint(1,4),rng.randint(1,4);yield "grid",grid_fixture(C,R,C>1 and rng.choice([True,False]))
  c=[random_box() for i in range(rng.randint(0,5))];yield "assign",dict(boxes=b,cells=c,minimum_numerator=rng.randint(0,2),minimum_denominator=2)
  tokens=[]
  for i in range(8):
   p=rng.randrange(3);h=[50,100,200][p];top=rng.randint(0,h-5);tokens.append(dict(**box(0,top,5,top+5),page=p,signature=rng.choice(["A","B"])))
  yield "margins",dict(page_heights=[50,100,200],tokens=tokens,band_numerator=1,band_denominator=4,minimum_pages=rng.randint(1,3))
  yield "precedence",dict(boxes=b);yield "captions",dict(figures=b,captions=c,direction=rng.choice(["above","below"]),maximum_gap=5,minimum_numerator=1,minimum_denominator=3)
  yield "breaks",dict(widths=[rng.randint(1,6) for i in range(rng.randint(0,8))],line_width=8,gap=rng.randint(0,2))
  yield "align",dict(left=b,right=c,minimum_numerator=1,minimum_denominator=4)
  runs=[];start=0
  for v in b:
   end=start+rng.randint(1,4);runs.append(dict(**v,line=rng.randint(0,2),start=start,end=end));start=end+rng.randint(0,2)
  yield "selection",dict(runs=runs,start=0,end=rng.randint(1,18))
  yield "empty",dict(page=box(0,0,20,20),obstacles=b)
 yield "empty",dict(page=box(-10**9,-10**9,10**9,10**9),obstacles=[])
 yield "empty",dict(page=box(0,0,1,1),obstacles=[box(0,0,1,1)])
 yield "breaks",dict(widths=[1,1],line_width=10**12,gap=10**12)
 yield "align",dict(left=[box(-10**9,-10**9,10**9,10**9)],right=[box(-10**9,-10**9,10**9,10**9)],minimum_numerator=1,minimum_denominator=1)
def strict(a,b):
 assert type(a) is type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:strict(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):strict(x,y)
 else:assert a==b,(a,b)
def main():
 ap=argparse.ArgumentParser();ap.add_argument("--oracle-only",action="store_true");ap.add_argument("--binary",type=Path);ap.add_argument("--write-fixture",action="store_true");args=ap.parse_args()
 d,code,data,expected=bundle()
 if args.write_fixture:
  for n,v in (("formula.json",d),("input.json",data),("expected.json",expected)):(HERE/n).write_text(json.dumps(v,indent=2)+"\n")
  (HERE/"formula.loom").write_text(code);return
 assert args.oracle_only!=bool(args.binary);strict(json.loads((HERE/"formula.json").read_text()),d);strict(json.loads((HERE/"input.json").read_text()),data);strict(json.loads((HERE/"expected.json").read_text()),expected);assert (HERE/"formula.loom").read_text()==code
 checks=list(cases())
 for k,x in checks:
  y=reference(k,x)
  if k=="empty" and y["rectangle"]:assert all(inter(y["rectangle"],o)==0 for o in x["obstacles"])
  if k=="lines":assert sorted(i for r in y["lines"] for i in r["members"])==list(range(len(x["tokens"])))
  if k=="xy":assert sorted(y["order"])==list(range(len(x["boxes"])))
 if args.oracle_only:print(f"PASS independent page-layout fixture and {len(checks)} case oracles; native not executed");return
 binary=str(args.binary.resolve(strict=True));spec={k:(op,ports) for k,op,ports in OPS}
 def case(k,x):
  op,ports=spec[k];form={"schema":1,"name":"layout_case","inputs":ports,"steps":[{"id":"r","use":op+"@1.0.0","with":{p:{"ref":"inputs."+p} for p in ports}}],"outputs":{"result":{"ref":"steps.r"}}}
  src="loom 1;\nformula layout_case;\n"+"".join(f"input {p}: {t};\n" for p,t in ports.items())+f"let r = {op}@1.0.0("+", ".join(f"{p} = $inputs.{p}" for p in ports)+");\noutput result = $steps.r;\n"
  return form,src
 bad=[
 ("lines",dict(tokens=[dict(**box(0,0,2,2),baseline=3)],tolerance=1)),
 ("xy",dict(boxes=[],minimum_gap=0)),
 ("grid",dict(x_edges=[0,1],y_edges=[0,1],horizontal=[],vertical=[])),
 ("assign",dict(boxes=[],cells=[],minimum_numerator=2,minimum_denominator=1)),
 ("margins",dict(page_heights=[10],tokens=[],band_numerator=2,band_denominator=3,minimum_pages=1)),
 ("precedence",dict(boxes=[box(0,0,0,1)])),
 ("captions",dict(figures=[],captions=[],direction="left",maximum_gap=1,minimum_numerator=0,minimum_denominator=1)),
 ("breaks",dict(widths=[4],line_width=3,gap=1)),
 ("align",dict(left=[],right=[],minimum_numerator=1,minimum_denominator=0)),
 ("selection",dict(runs=[],start=1,end=1)),
 ("empty",dict(page=box(0,0,1,1),obstacles=[box(0,0,2,2)])),
 ]
 def execute(root,d,code,x,want,refuse=False):
  p=root/"formula.json";p.write_text(json.dumps(d));l=root/"formula.loom";l.write_text(code);i=root/"input.json";i.write_text(json.dumps(x))
  out=[subprocess.run([binary,cmd,str(f),"--input",str(i)],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for cmd,f in (("run",p),("run-text",l))]
  if refuse:assert all(r.returncode==1 and not r.stdout.strip() for r in out);return
  assert all(r.returncode==0 and not r.stderr for r in out),[(r.returncode,r.stderr) for r in out];assert out[0].stdout==out[1].stdout;strict(json.loads(out[0].stdout),want)
 with tempfile.TemporaryDirectory() as tmp:
  root=Path(tmp);execute(root,d,code,data,expected)
  for k,x in checks:p,s=case(k,x);execute(root,p,s,x,{"result":reference(k,x)})
  for k,x in bad:p,s=case(k,x);execute(root,p,s,x,None,True)
 print(f"PASS exact {len(d['steps'])}-step lab and {len(checks)} dual-DSL positives, {len(bad)} whole refusals")
if __name__=="__main__":main()
