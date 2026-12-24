"""Independent string-bit and list codecs. Synthetic bytes only."""
import argparse,base64,json,random,subprocess,tempfile
from pathlib import Path
HERE=Path(__file__).resolve().parent
B=lambda b:base64.b64encode(bytes(b)).decode()
U=lambda s:base64.b64decode(s,validate=True)
OPS=[
("book","encoding.canonical_prefix_codebook_int",dict(lengths="array")),
("prefix_encode","encoding.canonical_prefix_encode_bytes",dict(lengths="array",data_base64="string")),
("prefix_decode","encoding.canonical_prefix_decode_bytes",dict(lengths="array",stream="object")),
("rice_encode","encoding.signed_rice_encode_int",dict(values="array",remainder_bits="int64")),
("rice_decode","encoding.signed_rice_decode_int",dict(stream="object",remainder_bits="int64")),
("lz_encode","encoding.lz77_greedy_tokenize_bytes",dict(data_base64="string",window="int64",maximum_match="int64")),
("lz_decode","encoding.lz77_reconstruct_tokens_bytes",dict(tokens="records",expected_size="int64")),
("delta_encode","encoding.signed_delta2_encode_int",dict(values="array")),
("delta_decode","encoding.signed_delta2_decode_int",dict(stream="object")),
("mtf_encode","encoding.byte_move_to_front_encode",dict(data_base64="string")),
("mtf_decode","encoding.byte_move_to_front_decode",dict(indices_base64="string"))]
def stream(s,n):
 t=s+"0"*((-len(s))%8)
 return dict(payload_base64=B(int(t[i:i+8],2) for i in range(0,len(t),8)),bit_count=len(s),count=n)
def unstream(x):return "".join(f"{v:08b}" for v in U(x["payload_base64"]))[:x["bit_count"]]
def book(lengths):
 # Assign first lexicographic binary string that is not under a prior prefix.
 codes=[];limit=1<<24;offset=0
 for n,i in sorted((n,i) for i,n in enumerate(lengths) if n):
  span=1<<(24-n);assert offset%span==0 and offset+span<=limit
  c=f"{offset//span:0{n}b}";codes.append(dict(symbol=i,length=n,bits=c));offset+=span
 return codes
def zz(x):return 2*x if x>=0 else -2*x-1
def unzz(x):return x//2 if x%2==0 else -(x//2)-1
WIDTHS=[0,8,16,32,64,66]
def reference(k,x):
 if k=="book":return dict(codes=book(x["lengths"]))
 if k=="prefix_encode":
  m={r["symbol"]:r["bits"] for r in book(x["lengths"])};b=U(x["data_base64"]);return stream("".join(m[v] for v in b),len(b))
 if k=="prefix_decode":
  m={r["bits"]:r["symbol"] for r in book(x["lengths"])};t=unstream(x["stream"]);out=[];s=""
  for v in t:
   s+=v
   if s in m:out.append(m[s]);s=""
  assert not s and len(out)==x["stream"]["count"];return dict(data_base64=B(out))
 if k=="rice_encode":
  p=2**x["remainder_bits"];s=""
  for v in x["values"]:
   q,r=divmod(zz(v),p);s+="0"*q+"1"+(f"{r:0{x['remainder_bits']}b}" if p>1 else "")
  return stream(s,len(x["values"]))
 if k=="rice_decode":
  t=unstream(x["stream"]);out=[];k=x["remainder_bits"]
  while t:
   q=t.index("1");r=int(t[q+1:q+1+k] or "0",2);out.append(unzz(q*(2**k)+r));t=t[q+1+k:]
  assert len(out)==x["stream"]["count"];return dict(values=out)
 if k=="lz_encode":
  b=U(x["data_base64"]);out=[];i=0
  while i<len(b):
   # Independent repeated-prefix test, not index-by-index matcher.
   candidates=[]
   for d in range(1,min(i,x["window"])+1):
    p=b[i-d:i];q=(p*((x["maximum_match"]+d-1)//d))[:x["maximum_match"]]
    for n in range(min(len(b)-i,len(q)),2,-1):
     if b[i:i+n]==q[:n]:candidates.append((n,-d));break
   if candidates:
    n,neg=max(candidates);out.append(dict(distance=-neg,length=n));i+=n
   else:out.append(dict(literal=b[i]));i+=1
  return dict(tokens=out,size=len(b))
 if k=="lz_decode":
  b=b""
  for r in x["tokens"]:
   if "literal"in r:b+=bytes([r["literal"]])
   else:
    p=b[-r["distance"]:];b+=(p*((r["length"]+len(p)-1)//len(p)))[:r["length"]]
  assert len(b)==x["expected_size"];return dict(data_base64=B(b))
 if k=="delta_encode":
  a=x["values"];d=[a[0]]+[v-u for u,v in zip(a,a[1:])] if a else [];dd=d[:2]+[d[i]-d[i-1] for i in range(2,len(d))]
  s=""
  for v in dd:
   y=zz(v);i=next(i for i,w in enumerate(WIDTHS) if y<2**w);w=WIDTHS[i];s+=f"{i:03b}"+(f"{y:0{w}b}" if w else "")
  return stream(s,len(a))
 if k=="delta_decode":
  t=unstream(x["stream"]);d=[]
  while t:
   w=WIDTHS[int(t[:3],2)];d.append(unzz(int(t[3:3+w] or "0",2)));t=t[3+w:]
  assert len(d)==x["stream"]["count"]
  for i in range(2,len(d)):d[i]+=d[i-1]
  for i in range(1,len(d)):d[i]+=d[i-1]
  return dict(values=d)
 if k=="mtf_encode":
  a=list(range(256));out=[]
  for v in U(x["data_base64"]):out.append(a.index(v));a=[v]+[w for w in a if w!=v]
  return dict(indices_base64=B(out))
 if k=="mtf_decode":
  a=list(range(256));out=[]
  for j in U(x["indices_base64"]):v=a[j];out.append(v);a=[v]+[w for w in a if w!=v]
  return dict(data_base64=B(out))
 raise ValueError(k)
FIX={"book":dict(lengths=[1,2,3,3]),"prefix_encode":dict(lengths=[1,2,3,3],data_base64=B([3,0,1,3,2,0])),"rice_encode":dict(values=[0,-1,1,-4,5],remainder_bits=2),"lz_encode":dict(data_base64=B(b"abcabcabcabcabcdabcabc"),window=16,maximum_match=12),"delta_encode":dict(values=[-2**63,2**63-1,-2**63,-2**63+1,0,0]),"mtf_encode":dict(data_base64=B([255,0,255,3,3,0]))}
def with_dec(x):
 y=dict(x)
 for k in ("prefix","rice","delta"):
  v=x[k+"_encode"];y[k+"_decode"]={p:v[p] for p in ("lengths","remainder_bits") if p in v};y[k+"_decode"]["stream"]=reference(k+"_encode",v)
 v=reference("lz_encode",x["lz_encode"]);y["lz_decode"]=dict(tokens=v["tokens"],expected_size=v["size"])
 y["mtf_decode"]=reference("mtf_encode",x["mtf_encode"]);return y
FIX=with_dec(FIX)
def bundle():
 ins={};data={};steps=[];outs={};want={}
 for k,op,ps in OPS:
  x=FIX[k];args={}
  if k=="lz_decode":
   for name,use,field in [("lz_tokens","object.get_records","tokens"),("lz_size","object.get_int64","size")]:
    steps.append(dict(id=name,use=use+"@1.0.0",**{"with":dict(object=dict(ref="steps.lz_encode"),field=dict(value=field))}))
  if k=="mtf_decode":
   steps.append(dict(id="mtf_indices",use="object.get_string@1.0.0",**{"with":dict(object=dict(ref="steps.mtf_encode"),field=dict(value="indices_base64"))}))
  for p,t in ps.items():
   if k in ("prefix_decode","rice_decode","delta_decode") and p=="stream":args[p]=dict(ref="steps."+k.replace("decode","encode"))
   elif k=="lz_decode":args[p]=dict(ref="steps."+("lz_tokens" if p=="tokens" else "lz_size"))
   elif k=="mtf_decode":args[p]=dict(ref="steps.mtf_indices")
   elif k=="prefix_decode" and p=="lengths":args[p]=dict(ref="inputs.prefix_encode_lengths")
   elif k=="rice_decode" and p=="remainder_bits":args[p]=dict(ref="inputs.rice_encode_remainder_bits")
   else:key=k+"_"+p;ins[key]=t;data[key]=x[p];args[p]=dict(ref="inputs."+key)
  steps.append(dict(id=k,use=op+"@1.0.0",**{"with":args}));outs[k]=dict(ref="steps."+k);want[k]=reference(k,x)
 return dict(schema=1,name="codec_lab",inputs=ins,steps=steps,outputs=outs),data,want
def loom(d):
 s="loom 1;\nformula "+d["name"]+";\n"
 for p,t in d["inputs"].items():s+=f"input {p}: {t};\n"
 for st in d["steps"]:
  a=", ".join(p+" = "+("$"+v["ref"] if "ref" in v else json.dumps(v["value"])) for p,v in st["with"].items());s+=f"let {st['id']} = {st['use']}({a});\n"
 return s+"".join(f"output {k} = ${v['ref']};\n" for k,v in d["outputs"].items())
def cases():
 yield from FIX.items();rng=random.Random(94)
 for i in range(10):
  lengths=rng.choice([[1,2,3,3],[0,2,2,2],[3,0,3,3,3],[1]])
  syms=[j for j,n in enumerate(lengths) if n]
  x=dict(book=dict(lengths=lengths),prefix_encode=dict(lengths=lengths,data_base64=B(rng.choices(syms,k=i))),rice_encode=dict(values=[rng.randint(-100,100) for _ in range(i)],remainder_bits=rng.randrange(8)),lz_encode=dict(data_base64=B(rng.choices(range(3),k=i*5)),window=rng.randint(1,16),maximum_match=rng.randint(3,16)),delta_encode=dict(values=[rng.choice([-2**63,2**63-1,0,rng.randint(-500,500)]) for _ in range(i)]),mtf_encode=dict(data_base64=B(rng.choices(range(256),k=i*3))))
  yield from with_dec(x).items()
 for x in [dict(values=[-2**63,2**63-1],remainder_bits=63),dict(values=[0,1,-1],remainder_bits=0)]:
  yield "rice_encode",x;yield "rice_decode",dict(stream=reference("rice_encode",x),remainder_bits=x["remainder_bits"])
def strict(a,b):
 assert type(a)is type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys()
  for k in a:strict(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b)
  for x,y in zip(a,b):strict(x,y)
 else:assert a==b,(a,b)
def main():
 p=argparse.ArgumentParser();p.add_argument("--oracle-only",action="store_true");p.add_argument("--binary",type=Path);p.add_argument("--write-fixture",action="store_true");a=p.parse_args();d,x,y=bundle()
 if a.write_fixture:
  for n,v in (("formula.json",d),("input.json",x),("expected.json",y)):(HERE/n).write_text(json.dumps(v,indent=2)+"\n")
  (HERE/"formula.loom").write_text(loom(d));return
 for n,v in (("formula.json",d),("input.json",x),("expected.json",y)):strict(json.loads((HERE/n).read_text()),v)
 assert (HERE/"formula.loom").read_text()==loom(d)
 checks=list(cases())
 for k,x in checks:
  y=reference(k,x)
  if k.endswith("_encode") and k!="lz_encode":
   dec=k.replace("encode","decode");arg={"stream":y}
   if k=="prefix_encode":arg["lengths"]=x["lengths"]
   if k=="rice_encode":arg["remainder_bits"]=x["remainder_bits"]
   if k=="mtf_encode":arg=y
   strict(reference(dec,arg),{p:x[p] for p in ("values","data_base64") if p in x})
 if a.oracle_only:print("PASS independent fixture and",len(checks),"positive references; native not run");return
 assert a.binary
 ops={k:(op,p) for k,op,p in OPS};binary=str(a.binary.resolve(strict=True))
 bad=[("book","lengths",[1,1,1]),("prefix_encode","data_base64",B([4])),("prefix_decode","stream",dict(payload_base64="gQ==",count=1,bit_count=1)),("rice_encode","values",[2**63-1]),("rice_decode","stream",stream("00",1)),("lz_encode","window",0),("lz_decode","tokens",[dict(distance=1,length=3)]),("delta_encode","values",[True]),("delta_decode","stream",stream("111",1)),("mtf_encode","data_base64","AA"),("mtf_decode","indices_base64","A A=")]
 with tempfile.TemporaryDirectory() as td:
  root=Path(td)
  def one(k):
   op,p=ops[k];return dict(schema=1,name="codec_case",inputs=p,steps=[dict(id="r",use=op+"@1.0.0",**{"with":{f:dict(ref="inputs."+f) for f in p}})],outputs=dict(result=dict(ref="steps.r")))
  def run(d,x,y,refuse=False):
   p=root/"formula.json";l=root/"formula.loom";i=root/"input.json";p.write_text(json.dumps(d));l.write_text(loom(d));i.write_text(json.dumps(x))
   rs=[subprocess.run([binary,cmd,str(f),"--input",str(i)],capture_output=True,stdin=subprocess.DEVNULL,timeout=30) for cmd,f in (("run",p),("run-text",l))]
   if refuse:assert all(r.returncode==1 and not r.stdout.strip() for r in rs);return
   assert all(r.returncode==0 and not r.stderr for r in rs),[(r.returncode,r.stderr) for r in rs];assert rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout),y)
  d,x,y=bundle();run(d,x,y)
  for k,x in checks:run(one(k),x,dict(result=reference(k,x)))
  for k,p,v in bad:run(one(k),dict(FIX[k],**{p:v}),None,True)
 print("PASS",len(checks),"dual positives",len(bad),"whole refusals and 14-step fixture")
if __name__=="__main__":main()
