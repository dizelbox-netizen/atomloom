"""Independent finite A1 worksheet and layout references; no real workbook."""
import ast,itertools as it,json,random,re,subprocess,sys,tempfile
from fractions import Fraction as F
from pathlib import Path
OPS=["worksheet.translate_a1_formula_copy","worksheet.rewrite_a1_formula_axis_edit","worksheet.audit_a1_formula_dependencies","worksheet.evaluate_exact_a1_workbook","worksheet.plan_incremental_a1_recalculation","worksheet.discover_relative_a1_formula_families","worksheet.audit_transitive_a1_formula_input_leaves","worksheet.audit_merged_cell_regions","worksheet.materialize_multilevel_merged_header_paths","worksheet.discover_sparse_occupied_cell_regions","worksheet.plan_vertical_row_block_pagination_int"]
PORTS=[dict(formula="string",source="string",target="string"),dict(formula="string",axis="string",kind="string",index="int64",count="int64")]+[dict(cells="records") for _ in range(5)]+[dict(merges="array",occupied="array"),dict(rows="int64",columns="int64",cells="records",merges="array"),dict(occupied="array"),dict(heights="array",header_rows="int64",page_height="int64",keep_together="records")]
PORTS[4]=dict(cells="records",changed="array");PORTS[6]=dict(cells="records",targets="array")
REFPAT=r"(\$?[A-Z]{1,3}\$?[1-9][0-9]{0,6})"
PAIR=re.compile(REFPAT+r"(?:([ \t]*:[ \t]*)"+REFPAT+r")?")
def ref(s):
 m=re.fullmatch(r"(\$?)([A-Z]+)(\$?)([0-9]+)",s);ac,c,ar,r=m.groups();n=0
 for v in c:n=n*26+ord(v)-64
 return int(r),n,bool(ar),bool(ac)
def col(n):
 s=""
 while n:n,r=divmod(n-1,26);s=chr(65+r)+s
 return s
def name(p):return col(p[1])+str(p[0])
def refstr(p):r,c,ar,ac=p;return ("$" if ac else "")+col(c)+("$" if ar else "")+str(r)
def coord(s):return ref(s)[:2]
def copy(formula,source,target):
 a,b=coord(source),coord(target);dr,dc=b[0]-a[0],b[1]-a[1]
 def change(s):r,c,ar,ac=ref(s);return refstr((r if ar else r+dr,c if ac else c+dc,ar,ac))
 return dict(formula=PAIR.sub(lambda m:change(m[1])+(m[2]+change(m[3]) if m[2] else ""),formula))
def axis(formula,axis,kind,index,count):
 k=0 if axis=="row" else 1
 def change(m):
  a=list(ref(m[1]));b=list(ref(m[3])) if m[3] else list(a);lo,hi=a[k],b[k]
  if kind=="insert":
   if index<=lo:lo+=count;hi+=count
   elif index<=hi:hi+=count
  else:
   # Explicit surviving original coordinates (small fixture ranges).
   survivor=[x if x<index else x-count for x in range(lo,hi+1) if x<index or x>=index+count];assert survivor;lo,hi=survivor[0],survivor[-1]
  a[k]=lo;b[k]=hi
  return refstr(a)+(m[2]+refstr(b) if m[2] else "")
 return dict(formula=PAIR.sub(change,formula))
def parse(s):
 return ast.parse(PAIR.sub(lambda m:f'RANGE({m[1]!r},{m[3]!r})' if m[2] else f'REF({m[1]!r})',s[1:]).strip(),mode="eval").body
def expand(a,b):
 x,y=coord(a);u,v=coord(b);return [name((i,j)) for i in range(x,u+1) for j in range(y,v+1)]
def dependencies(s):
 out=set()
 for m in PAIR.finditer(s):
  if m[2]:out.update(expand(m[1],m[3]))
  else:out.add(name(coord(m[1])))
 return sorted(out,key=coord)
def book(cells):
 c={r["cell"]:r for r in cells};keys=sorted(c,key=coord);d={k:dependencies(c[k]["formula"]) if "formula" in c[k] else [] for k in keys}
 return c,keys,d
def audit(cells):
 c,keys,d=book(cells);direct=[dict(cell=k,dependencies=d[k]) for k in keys if "formula" in c[k]];missing=[dict(cell=k,missing=x) for k in keys for x in d[k] if x not in c]
 reach={k:set(d[k])&set(c) for k in keys}
 for k in keys:
  for i in keys:
   if k in reach[i]:reach[i]|=reach[k]
 cycles=[];seen=set()
 for k in keys:
  if k in reach[k] and k not in seen:
   group=[x for x in keys if x in reach[k] and k in reach[x]];cycles.append(group);seen.update(group)
 order=[]
 if not missing and not cycles:
  while len(order)<len(keys):order.append(next(k for k in keys if k not in order and all(x in order for x in d[k])))
 return dict(dependencies=direct,missing=missing,cycles=cycles,evaluation_order=order)
def evaluate(cells):
 c,keys,d=book(cells);order=audit(cells)["evaluation_order"];v={}
 def ev(x):
  if isinstance(x,ast.Constant):return F(x.value)
  if isinstance(x,ast.UnaryOp):return ev(x.operand)*(1 if isinstance(x.op,ast.UAdd) else -1)
  if isinstance(x,ast.BinOp):
   a,b=ev(x.left),ev(x.right)
   if isinstance(x.op,ast.Add):return a+b
   if isinstance(x.op,ast.Sub):return a-b
   if isinstance(x.op,ast.Mult):return a*b
   return a/b
  f=x.func.id
  if f=="REF":return v[name(coord(x.args[0].value))]
  if f=="RANGE":return [v[k] for k in expand(x.args[0].value,x.args[1].value)]
  args=[]
  for q in x.args:
   y=ev(q);args.extend(y if isinstance(y,list) else [y])
  return {"SUM":lambda:sum(args),"MIN":lambda:min(args),"MAX":lambda:max(args),"COUNT":lambda:F(len(args))}[f]()
 for k in order:v[k]=F(c[k]["value"]) if "value" in c[k] else ev(parse(c[k]["formula"]))
 return dict(values=[dict(cell=k,value=str(v[k])) for k in keys],evaluation_order=order)
def incremental(cells,changed):
 c,keys,d=book(cells);reach=set(changed)
 while True:
  n=reach|{k for k in keys if any(x in reach for x in d[k])}
  if n==reach:break
  reach=n
 return dict(recalculate=[k for k in audit(cells)["evaluation_order"] if k in reach and "formula" in c[k]])
def families(cells):
 c,keys,d=book(cells);groups={}
 def pattern(x,p):
  def R(s):
   r,c,ar,ac=ref(s);return ("R"+str(r) if ar else "r"+str(r-p[0]))+("C"+str(c) if ac else "c"+str(c-p[1]))
  if isinstance(x,ast.Constant):return "n"+str(x.value)
  if isinstance(x,ast.UnaryOp):return ("u+" if isinstance(x.op,ast.UAdd) else "u-")+"("+pattern(x.operand,p)+")"
  if isinstance(x,ast.BinOp):
   op={ast.Add:"+",ast.Sub:"-",ast.Mult:"*",ast.Div:"/"}[type(x.op)];return op+"("+pattern(x.left,p)+","+pattern(x.right,p)+")"
  f=x.func.id
  if f=="REF":return R(x.args[0].value)
  if f=="RANGE":return "range("+R(x.args[0].value)+","+R(x.args[1].value)+")"
  return f+"("+",".join(pattern(a,p) for a in x.args)+")"
 for k in keys:
  if "formula" in c[k]:groups.setdefault(pattern(parse(c[k]["formula"]),coord(k)),[]).append(k)
 return dict(families=[dict(pattern=k,cells=v) for k,v in sorted(groups.items())])
def leaves(cells,targets):
 c,keys,d=book(cells)
 def leaf(k):return {k} if "value" in c[k] else set().union(*(leaf(x) for x in d[k]))
 return dict(targets=[dict(cell=k,input_leaves=sorted(leaf(k),key=coord)) for k in sorted(targets,key=coord)])
def rect(s):a,b=s.split(":");return coord(a),coord(b)
def has(r,p):a,b=r;return a[0]<=p[0]<=b[0] and a[1]<=p[1]<=b[1]
def merged(merges,occupied):
 rs=list(map(rect,merges));over=[];cov=[]
 for i,(a,b) in enumerate(rs):
  for j,(x,y) in enumerate(rs[i+1:],i+1):
   if max(a[0],x[0])<=min(b[0],y[0]) and max(a[1],x[1])<=min(b[1],y[1]):over.append(dict(left=i,right=j))
  for k in sorted(occupied,key=coord):
   p=coord(k)
   if p!=a and has((a,b),p):cov.append(dict(merge=i,cell=k))
 return dict(valid=not over and not cov,overlaps=over,covered_occupied=cov)
def headers(rows,columns,cells,merges):
 m={coord(v["cell"]):v["text"] for v in cells};rs=list(map(rect,merges));out=[]
 for x in range(1,columns+1):
  path=[];seen=set()
  for y in range(1,rows+1):
   p=next((r[0] for r in rs if has(r,(y,x))),(y,x))
   if p not in seen and m.get(p,""):path.append(m[p])
   seen.add(p)
  out.append(dict(column=col(x),path=path))
 return dict(columns=out)
def regions(occupied):
 todo=set(map(coord,occupied));out=[]
 while todo:
  p=min(todo);c={p};todo.remove(p)
  while True:
   n={v for v in todo if any(abs(v[0]-x[0])+abs(v[1]-x[1])==1 for x in c)}
   if not n:break
   c|=n;todo-=n
  ys,xs=zip(*c);lo=(min(ys),min(xs));hi=(max(ys),max(xs));out.append(dict(first=name(p),top_left=name(lo),bottom_right=name(hi),occupied_count=len(c),bounding_noncomponent_count=(hi[0]-lo[0]+1)*(hi[1]-lo[1]+1)-len(c)))
 return dict(regions=out)
def pages(heights,header_rows,page_height,keep_together):
 h=header_rows;header=sum(heights[:h]);n=len(heights)
 if h==n:return dict(pages=[dict(start=h,end=h,used_height=header)] if h else [])
 cuts={i for i in range(h+1,n+1) if not any(g["start"]<i<g["end"] for g in keep_together)};out=[];p=h
 while p<n:
  end=max(i for i in cuts if i>p and header+sum(heights[p:i])<=page_height);out.append(dict(start=p,end=end,used_height=header+sum(heights[p:end])));p=end
 # Verify minimal number using independent all feasible cut DP.
 dp={h:0}
 for q in sorted(cuts):dp[q]=1+min(dp[p] for p in dp if p<q and header+sum(heights[p:q])<=page_height)
 assert dp[n]==len(out);return dict(pages=out)
REF=[copy,axis,audit,evaluate,incremental,families,leaves,merged,headers,regions,pages]
def V(c,v):return dict(cell=c,value=v)
def Q(c,f):return dict(cell=c,formula=f)
def T(c,t):return dict(cell=c,text=t)
CELLS=[V("A1",2),V("A2",3),Q("B1","=SUM(A1:A2)/2"),Q("B2","=B1+A2")]
S=[dict(formula="=SUM(A1:$B$2) + $A1 + B$1",source="C3",target="D4"),dict(formula="=SUM($A$1:B4)+C7",axis="row",kind="delete",index=2,count=2),dict(cells=CELLS),dict(cells=CELLS),dict(cells=CELLS,changed=["A1"]),dict(cells=[Q("B1","=A1+1"),Q("B2","= A2 + 1")]),dict(cells=CELLS,targets=["B2"]),dict(merges=["A1:B2","B2:C3"],occupied=["B2"]),dict(rows=2,columns=2,cells=[T("A1","Group"),T("A2","X"),T("B2","Y")],merges=["A1:B1"]),dict(occupied=["A1","B1","B2","D4"]),dict(heights=[2,3,3,2],header_rows=1,page_height=8,keep_together=[dict(start=1,end=3)])]
def strict(a,b):
 assert type(a)==type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys(),(a,b)
  for k in a:strict(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b),(a,b)
  for x,y in zip(a,b):strict(x,y)
 else:assert a==b,(a,b)
def bundle():
 ports={};data={};steps=[];lines=[];outputs={};want={}
 for i,(op,p,d) in enumerate(zip(OPS,PORTS,S)):
  name="r"+str(i);args={}
  for k,kind in p.items():
   key=f"i{i}_{k}";ports[key]=kind;data[key]=d[k];args[k]=dict(ref="inputs."+key)
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":args}));lines.append("let "+name+"="+op+"@1.0.0("+",".join(k+"=$"+v["ref"] for k,v in args.items())+");");outputs[name]=dict(ref="steps."+name);want[name]=REF[i](**d)
  if i==3:
   steps.extend([dict(id="values",use="object.get_records@1.0.0",**{"with":dict(object=dict(ref="steps.r3"),field=dict(value="values"))}),dict(id="value_count",use="records.count@1.0.0",**{"with":dict(rows=dict(ref="steps.values"))})]);lines.extend(['let values=object.get_records@1.0.0(object=$steps.r3,field="values");','let value_count=records.count@1.0.0(rows=$steps.values);']);outputs["value_count"]=dict(ref="steps.value_count");want["value_count"]=len(want[name]["values"])
 return dict(schema=1,name="worksheet77",inputs=ports,steps=steps,outputs=outputs),"loom 1;\nformula worksheet77;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+"\n".join(lines)+"\n"+"".join(f"output {k}=$steps.{k};\n" for k in outputs),data,want
def main():
 only=sys.argv[1]=="--oracle-only";cli=sys.argv[1];rng=random.Random(77);good=bad=0
 with tempfile.TemporaryDirectory() as tmp:
  p=Path(tmp);fj=p/"probe.json";ft=p/"probe.loom";fi=p/"input.json"
  def run(i,d,reject=False):
   nonlocal good,bad
   if only:
    if reject:return
    good+=1;return REF[i](**d)
   op=OPS[i]+"@1.0.0";ports=PORTS[i]
   fj.write_text(json.dumps(dict(schema=1,name="probe",inputs=ports,steps=[dict(id="r",use=op,**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.r")))))
   ft.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+"let r="+op+"("+",".join(k+"=$inputs."+k for k in ports)+");\noutput result=$steps.r;\n")
   fi.write_text(json.dumps(d));rs=[subprocess.run([cli,cmd,fp,"--input",fi],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,fp in [("run",fj),("run-text",ft)]]
   if reject:
    assert all(x.returncode==1 and not x.stdout.strip() for x in rs),(i,[(x.returncode,x.stderr) for x in rs]);bad+=1;return
   assert all(x.returncode==0 and not x.stderr for x in rs),(i,[(x.returncode,x.stderr) for x in rs]);assert rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout)["result"],REF[i](**d));good+=1
  for i,s in enumerate(S):run(i,s)
  count=0
  for lo in range(1,6):
   for hi in range(lo,6):
    for start in range(1,6):
     for n in range(1,7-start):
      d=dict(formula=f"=SUM(A{lo}:A{hi})",axis="row",kind="delete",index=start,count=n);survive=[x for x in range(lo,hi+1) if x<start or x>=start+n];count+=1
      if survive:axis(**d)
      if count%5==0:run(1,d,not survive)
  for _ in range(20):
   d=dict(formula="=SUM(A1:$D$5)+$B2+C$4",source="E5",target=name((rng.randint(5,7),rng.randint(5,7))))
   # mixed anchored upper endpoint can invert; here lower shift <=2 remains within range.
   run(0,d);run(1,dict(formula="=SUM($A$1:C5)+B7",axis=rng.choice(["row","column"]),kind="insert",index=rng.randint(1,4),count=rng.randint(1,3)))
   c=[V("A1",rng.randint(-9,9)),V("A2",rng.randint(1,9)),Q("B1","=SUM(A1:A2)/A2"),Q("B2","=MAX(A1,A2)-MIN(A1,A2)"),Q("C1","=B1*B2+COUNT(A1:A2)")]
   rng.shuffle(c)
   for i in (2,3,5):run(i,dict(cells=c))
   run(4,dict(cells=c,changed=[rng.choice(["A1","A2","B1"])]));run(6,dict(cells=c,targets=["C1","B2"]))
   occ=[name(p) for p in it.product(range(1,5),repeat=2) if rng.randrange(2)];run(9,dict(occupied=occ));run(7,dict(merges=["A1:B2","B2:C3","D1:D2"],occupied=occ))
   h=[rng.randint(1,4) for _ in range(7)];run(10,dict(heights=h,header_rows=1,page_height=12,keep_together=[dict(start=1,end=3),dict(start=4,end=6)]))
  run(2,dict(cells=[Q("A1","=B1"),Q("B1","=A1"),Q("C1","=D1"),Q("E1","=E1")]))
  run(3,dict(cells=[V("A1",-2**63),V("A2",2**63-1),Q("B1","=SUM(A1:A2)/2"),Q("B2","=(A1*A2)/3")]))
  run(8,dict(rows=3,columns=2,cells=[T("A1","Vertical"),T("B1","Group"),T("B2","Group"),T("B3","Leaf")],merges=["A1:A3"]))
  run(10,dict(heights=[2**63-1,1],header_rows=0,page_height=2**63-1,keep_together=[]))
  for i,d in [(0,dict(formula="=A1",source="B2",target="A1")),(1,dict(formula="=A1",axis="row",kind="delete",index=1,count=1)),(2,dict(cells=[Q("A1","=SUM(A1:XFD1048576)")])),(3,dict(cells=[Q("A1","=1/0")])),(3,dict(cells=[Q("A1","=B1")])),(4,dict(cells=[Q("A1","=A1")],changed=["A1"])),(5,dict(cells=[Q("A1","=INDIRECT(1)")])),(6,dict(cells=[V("A1",1)],targets=["B1"])),(7,dict(merges=["A1:B2","A1:B2"],occupied=[])),(8,dict(rows=2,columns=2,cells=[T("B1","covered")],merges=["A1:B1"])),(9,dict(occupied=["A1","A1"])),(10,dict(heights=[2,3,3],header_rows=1,page_height=7,keep_together=[dict(start=1,end=3)]))]:run(i,d,True)
  here=Path(__file__).parent;j,t,d,e=bundle();strict(json.loads((here/"formula.json").read_text()),j);assert (here/"formula.loom").read_text()==t;strict(json.loads((here/"input.json").read_text()),d);strict(json.loads((here/"expected.json").read_text()),e)
  if only:print(f"{good} planned positive references; {count} structural deletion cases; exact 13-step fixture; no native");return
  rs=[subprocess.run([cli,cmd,here/f,"--input",here/"input.json"],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,f in [("run","formula.json"),("run-text","formula.loom")]]
  assert all(x.returncode==0 and not x.stderr for x in rs) and rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout),e)
 print(f"{good} positive, {bad} whole refusals both DSL; 13-step worksheet lab")
if __name__=="__main__":main()
