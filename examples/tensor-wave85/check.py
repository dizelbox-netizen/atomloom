"""Independent Python exact coordinate enumerations for finite tensor operations."""
import itertools as it,json,math,random,subprocess,sys,tempfile
from collections import defaultdict
from pathlib import Path
OPS=["tensor.audit_signed_strided_view_int","tensor.materialize_signed_strided_view_int","tensor.contract_labeled_dense_int","tensor.coalesce_sparse_coordinates_int","tensor.contract_labeled_sparse_int","tensor.plan_rectangular_chunks_with_halo_int","tensor.stitch_rectangular_chunk_cores_int","tensor.scatter_coordinate_reduce_int","tensor.scan_axis_exact_int","tensor.reduce_ragged_offset_segments_int","tensor.query_summed_rectangles_int"]
PORTS=[dict(shape="array",strides="array",offset="int64",storage_count="int64"),dict(shape="array",strides="array",offset="int64",storage="array"),dict(left="object",right="object",output_labels="array"),dict(shape="array",entries="array"),dict(left="object",right="object",output_labels="array"),dict(shape="array",chunk_shape="array",halo="array"),dict(shape="array",chunks="array"),dict(shape="array",entries="array",reducer="string"),dict(shape="array",values="array",axis="int64"),dict(offsets="array",values="array",reducer="string"),dict(shape="array",values="array",queries="array")]
def coords(s):return list(it.product(*(range(x) for x in s)))
def addresses(shape,strides,offset):return [(c,offset+sum(x*y for x,y in zip(c,strides))) for c in coords(shape)]
def audit(shape,strides,offset,storage_count):
 p=addresses(shape,strides,offset);valid=all(0<=v<storage_count for _,v in p)
 if not valid:return dict(in_bounds=False,non_aliasing=False,minimum_index=None,maximum_index=None,alias=None)
 pairs=[(j,i) for j in range(len(p)) for i in range(j) if p[i][1]==p[j][1]]
 alias=None
 if pairs:
  j,i=min(pairs);alias=dict(first=list(p[i][0]),second=list(p[j][0]),storage_index=p[i][1])
 return dict(in_bounds=True,non_aliasing=alias is None,minimum_index=min(v for _,v in p),maximum_index=max(v for _,v in p),alias=alias)
def materialize(shape,strides,offset,storage):return dict(shape=shape,values=[str(storage[v]) for _,v in addresses(shape,strides,offset)])
def entry(c,v):return dict(coordinate=list(c),value=v)
def groups(entries):
 d=defaultdict(list)
 for x in entries:d[tuple(x["coordinate"])].append(int(x["value"]))
 return d
def coalesce(shape,entries):
 d={k:sum(v) for k,v in groups(entries).items()}
 return dict(shape=shape,entries=[entry(c,str(v)) for c,v in sorted(d.items()) if v])
def contract(left,right,output_labels,sparse=False):
 dims=dict(zip(left["labels"],left["shape"]));dims.update(zip(right["labels"],right["shape"]))
 shape=[dims[k] for k in output_labels];total={c:0 for c in coords(shape)}
 def table(t):
  if sparse:return {tuple(e["coordinate"]):int(e["value"]) for e in coalesce(t["shape"],t["entries"])["entries"]}
  return dict(zip(coords(t["shape"]),map(int,t["values"])))
 for a,x in table(left).items():
  ea=dict(zip(left["labels"],a))
  for b,y in table(right).items():
   eb=dict(zip(right["labels"],b))
   if any(ea[k]!=eb[k] for k in ea.keys()&eb.keys()):continue
   z=dict(ea,**eb);total[tuple(z[k] for k in output_labels)]+=x*y
 out=dict(shape=shape,labels=output_labels)
 if sparse:out["entries"]=[entry(c,str(v)) for c,v in sorted(total.items()) if v]
 else:out["values"]=[str(total[c]) for c in coords(shape)]
 return out
def dense(left,right,output_labels):return contract(left,right,output_labels)
def sparse(left,right,output_labels):return contract(left,right,output_labels,True)
def chunks(shape,chunk_shape,halo):
 r=[]
 for start in it.product(*(range(0,n,c) for n,c in zip(shape,chunk_shape))):
  stop=[min(n,i+c) for n,i,c in zip(shape,start,chunk_shape)]
  r.append(dict(core_start=list(start),core_end=stop,halo_start=[max(0,i-h) for i,h in zip(start,halo)],halo_end=[min(n,j+h) for n,j,h in zip(shape,stop,halo)]))
 return dict(shape=shape,chunks=r)
def box(a,b):return list(it.product(*(range(i,j) for i,j in zip(a,b))))
def stitch(shape,chunks):
 d={}
 for c in chunks:
  for p,x in zip(box(c["start"],c["end"]),c["values"]):assert p not in d;d[p]=str(x)
 return dict(shape=shape,values=[d[c] for c in coords(shape)])
def scatter(shape,entries,reducer):
 d=groups(entries);op=dict(sum=sum,min=min,max=max,error=lambda x:x[0])[reducer]
 return dict(shape=shape,values=[str(op(d[c])) if c in d else None for c in coords(shape)],touched=len(d))
def scan(shape,values,axis):
 a=dict(zip(coords(shape),map(int,values)));r=[]
 for p in coords(shape):r.append(str(sum(v for c,v in a.items() if all(c[i]==p[i] for i in range(len(shape)) if i!=axis) and c[axis]<=p[axis])))
 return dict(shape=shape,values=r)
def ragged(offsets,values,reducer):
 r=[];op=dict(sum=sum,min=min,max=max)[reducer]
 for i,j in zip(offsets,offsets[1:]):r.append(str(op(list(map(int,values[i:j])))) if i!=j or reducer=="sum" else None)
 return dict(values=r)
def rect(shape,values,queries):
 d=dict(zip(coords(shape),map(int,values)))
 return dict(sums=[str(sum(d[c] for c in box(q["start"],q["end"]))) for q in queries])
REF=[audit,materialize,dense,coalesce,sparse,chunks,stitch,scatter,scan,ragged,rect]
L=dict(shape=[2,2],labels=["x","k"],values=[1,2,3,4]);R=dict(shape=[2,2],labels=["k","y"],values=[5,6,7,8])
LS=dict(shape=[2,2],labels=["x","k"],entries=[entry([0,0],1),entry([1,1],4)])
RS=dict(shape=[2,2],labels=["k","y"],entries=[entry([0,1],6),entry([1,0],7)])
S=[dict(shape=[2,2],strides=[0,1],offset=0,storage_count=2),dict(shape=[2,2],strides=[-2,1],offset=2,storage=[10,11,12,13]),dict(left=L,right=R,output_labels=["x","y"]),dict(shape=[2,2],entries=[entry([0,1],5),entry([0,1],-2),entry([1,0],0)]),dict(left=LS,right=RS,output_labels=["x","y"]),dict(shape=[3,4],chunk_shape=[2,3],halo=[1,2]),dict(shape=[2],chunks=[dict(start=[1],end=[2],values=[3]),dict(start=[0],end=[1],values=[2])]),dict(shape=[2],entries=[entry([1],-4),entry([1],-2)],reducer="max"),dict(shape=[2,2],values=[2**63-1,2,2**63-1,4],axis=0),dict(offsets=[0,0,2],values=[-3,8],reducer="min"),dict(shape=[2,2],values=[1,2,3,4],queries=[dict(start=[0,1],end=[2,2])])]
def strict(a,b):
 assert type(a)==type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:strict(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):strict(x,y)
 else:assert a==b,(a,b)
def bundle():
 ports={};data={};steps=[];lines=[];outputs={};want={}
 for i,(op,p,d) in enumerate(zip(OPS,PORTS,S)):
  name="r"+str(i);args={}
  for k,kind in p.items():
   key=f"i{i}_{k}";ports[key]=kind;data[key]=d[k];args[k]=dict(ref="inputs."+key)
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":args}));lines.append("let "+name+"="+op+"@1.0.0("+",".join(k+"=$"+v["ref"] for k,v in args.items())+");");outputs[name]=dict(ref="steps."+name);want[name]=REF[i](**d)
  if i==1:
   steps.extend([dict(id="view_values",use="object.get_array@1.0.0",**{"with":dict(object=dict(ref="steps.r1"),field=dict(value="values"))}),dict(id="view_scan",use=OPS[8]+"@1.0.0",**{"with":dict(shape=dict(ref="inputs.i1_shape"),values=dict(ref="steps.view_values"),axis=dict(value=0))})]);lines.extend(['let view_values=object.get_array@1.0.0(object=$steps.r1,field="values");',f'let view_scan={OPS[8]}@1.0.0(shape=$inputs.i1_shape,values=$steps.view_values,axis=0);']);outputs["view_scan"]=dict(ref="steps.view_scan");want["view_scan"]=scan(d["shape"],want[name]["values"],0)
 return dict(schema=1,name="tensor85",inputs=ports,steps=steps,outputs=outputs),"loom 1;\nformula tensor85;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+"\n".join(lines)+"\n"+"".join(f"output {k}=$steps.{k};\n" for k in outputs),data,want
def main():
 only=sys.argv[1]=="--oracle-only";cli=sys.argv[1];rng=random.Random(85);good=bad=0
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
  for strides in it.product(range(-2,3),repeat=2):
   for offset in range(-1,4):
    d=dict(shape=[2,2],strides=list(strides),offset=offset,storage_count=5);a=run(0,d)
    if audit(**d)["in_bounds"]:run(1,dict(shape=d["shape"],strides=d["strides"],offset=offset,storage=[-2,0,4,1,9]))
  for _ in range(12):
   shape=[rng.randrange(1,4) for _ in range(rng.randrange(1,4))];cs=coords(shape);values=[rng.randrange(-4,5) for c in cs];entries=[entry(rng.choice(cs),rng.randrange(-5,6)) for _ in range(8)]
   run(3,dict(shape=shape,entries=entries));run(7,dict(shape=shape,entries=entries,reducer=rng.choice(["min","max","sum"])))
   run(8,dict(shape=shape,values=values,axis=rng.randrange(len(shape))))
   q=[dict(start=[rng.randrange(x) for x in shape],end=shape) for _ in range(4)];run(10,dict(shape=shape,values=values,queries=q))
   p=dict(shape=shape,chunk_shape=[rng.randrange(1,3) for _ in shape],halo=[rng.randrange(3) for _ in shape]);run(5,p)
   d=dict(zip(cs,values));pieces=[dict(start=c["core_start"],end=c["core_end"],values=[d[x] for x in box(c["core_start"],c["core_end"])]) for c in chunks(**p)["chunks"]];rng.shuffle(pieces);run(6,dict(shape=shape,chunks=pieces))
   run(9,dict(values=values,offsets=sorted([0,len(values),rng.randrange(len(values)+1),rng.randrange(len(values)+1)]),reducer=rng.choice(["sum","max","min"])))
   l=dict(L,values=[rng.randrange(-2,3) for _ in range(4)]);r=dict(R,values=[rng.randrange(-2,3) for _ in range(4)]);out=rng.choice([[],["k"],["y","x"],["x","k","y"]])
   run(2,dict(left=l,right=r,output_labels=out));run(4,dict(left=dict(shape=l["shape"],labels=l["labels"],entries=[entry(c,v) for c,v in zip(coords(l["shape"]),l["values"])]),right=dict(shape=r["shape"],labels=r["labels"],entries=[entry(c,v) for c,v in zip(coords(r["shape"]),r["values"])]),output_labels=out))
  run(2,dict(left=dict(shape=[],labels=[],values=[2**63-1]),right=dict(shape=[],labels=[],values=[2**63-1]),output_labels=[]))
  run(0,dict(shape=[2],strides=[2**63-1],offset=1,storage_count=2));run(9,dict(offsets=[0,0],values=[],reducer="sum"))
  for i,d in [(0,dict(S[0],shape=[16385])),(1,dict(S[1],offset=-1)),(2,dict(S[2],output_labels=["x","x"])),(3,dict(S[3],entries=[entry([2,0],1)])),(4,dict(S[4],output_labels=["absent"])),(5,dict(S[5],halo=[-1,0])),(6,dict(S[6],chunks=S[6]["chunks"][:1])),(7,dict(S[7],reducer="error")),(8,dict(S[8],axis=2)),(9,dict(S[9],offsets=[0,3,2])),(10,dict(S[10],queries=[dict(start=[1,1],end=[1,2])]))]:run(i,d,True)
  here=Path(__file__).parent;j,t,d,e=bundle();strict(json.loads((here/"formula.json").read_text()),j);assert (here/"formula.loom").read_text()==t;strict(json.loads((here/"input.json").read_text()),d);strict(json.loads((here/"expected.json").read_text()),e)
  if only:print(f"{good} planned positive references including 125 exhaustive signed stride audits; exact13-step fixture; no native");return
  rs=[subprocess.run([cli,cmd,here/f,"--input",here/"input.json"],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,f in [("run","formula.json"),("run-text","formula.loom")]]
  assert all(x.returncode==0 and not x.stderr for x in rs) and rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout),e)
 print(f"{good} positive, {bad} whole refusals both DSL; 13-step tensor lab")
if __name__=="__main__":main()
