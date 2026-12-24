"""Independent exact binary transfer oracles and dual-DSL native runner."""
import base64
import hashlib
import itertools as it
import json
import random
import subprocess
import sys
import tempfile
from pathlib import Path

OPS=["encoding.build_systematic_erasure_shards","encoding.recover_systematic_erasure_shards",
 "encoding.encode_hamming_secded_words","encoding.decode_hamming_secded_words",
 "digest.build_saved_merkle_leaf_proof","digest.verify_saved_merkle_leaf_proof",
 "binary.locate_rolling_block_matches","binary.plan_content_defined_chunks"]
PORTS=[dict(data="array",parity_count="int64"),dict(shards="array",data_count="int64",parity_count="int64"),
 dict(data_base64="string"),dict(code_base64="string"),dict(leaves="array",index="int64"),
 dict(leaf_base64="string",index="int64",count="int64",siblings="array",expected_root="string"),
 dict(reference_base64="string",target_base64="string",block_size="int64"),dict(data_base64="string",min_size="int64",max_size="int64",mask_bits="int64")]
def b64(x):return base64.b64encode(x).decode()
def dec(s):return base64.b64decode(s,validate=True)
def sha(b):return hashlib.sha256(b).digest()
def xor(xs):
 v=0
 for x in xs:v^=x
 return v
# Multiply as polynomial, then explicit long division by field polynomial.
def mul(a,b):
 v=xor(a<<i for i in range(8) if b&(1<<i))
 for i in range(14,7,-1):
  if v&(1<<i):v^=0x11d<<(i-8)
 return v
def inv(a):
 assert a
 return next(i for i in range(1,256) if mul(a,i)==1)
def coefficients(i,k):
 return [int(j==i) if i<k else inv(j^(16+i-k)) for j in range(k)]
def build(data,parity_count):
 raw=list(map(dec,data));k=len(raw);n=len(raw[0])
 out=raw+[bytes(xor(mul(c[j],raw[j][p]) for j in range(k)) for p in range(n)) for i in range(k,k+parity_count) for c in [coefficients(i,k)]]
 return dict(recoverable=True,data_count=k,parity_count=parity_count,shard_bytes=n,shards=list(map(b64,out)))
def recover(shards,data_count,parity_count):
 # Independent Cramer's rule using GF determinant expansion via minors;
 # used only on small synthetic matrices (k<=4) or fixture known input.
 known=[(i,dec(x)) for i,x in enumerate(shards) if x is not None];n=len(known[0][1]) if known else 0;k=data_count
 if len(known)<k:return dict(recoverable=False,data_count=k,parity_count=parity_count,shard_bytes=n,shards=None)
 matrix=[coefficients(i,k) for i,b in known[:k]]
 def det(m):
  if len(m)==1:return m[0][0]
  return xor(mul(m[0][j],det([r[:j]+r[j+1:] for r in m[1:]])) for j in range(len(m)))
 d=inv(det(matrix));out=[]
 for col in range(k):
  row=[]
  for p in range(n):
   m=[r[:col]+[known[i][1][p]]+r[col+1:] for i,r in enumerate(matrix)]
   row.append(mul(det(m),d))
  out.append(b64(bytes(row)))
 result=build(out,parity_count)
 assert all(result["shards"][i]==b64(b) for i,b in known)
 return result
def hamming_encode(data_base64):
 data=dec(data_base64);out=[]
 for at in range(0,len(data),8):
  bitstring="".join(format(x,"08b") for x in data[at:at+8]);itbits=iter(bitstring)
  pos={i:(0 if i in (1,2,4,8,16,32,64) else int(next(itbits))) for i in range(1,72)}
  for p in (1,2,4,8,16,32,64):pos[p]=sum(v for i,v in pos.items() if i&p)%2
  pos[72]=sum(pos.values())%2
  out.extend(int("".join(str(pos[i]) for i in range(j,j+8)),2) for j in range(1,73,8))
 return dict(word_count=len(data)//8,code_base64=b64(bytes(out)))
def hamming_decode(code_base64):
 code=dec(code_base64);data=[];reports=[]
 for at in range(0,len(code),9):
  bits_=[int(v) for x in code[at:at+9] for v in format(x,"08b")]
  syndrome=sum(p for p in (1,2,4,8,16,32,64) if sum(bits_[i-1] for i in range(1,72) if i&p)%2)
  parity=sum(bits_)%2;bit=None;state="clean"
  if syndrome or parity:
   if not parity or syndrome>71:state="uncorrectable"
   else:
    state="corrected";bit=syndrome or 72;bits_[bit-1]^=1
  if state!="uncorrectable":
   payload="".join(str(bits_[i-1]) for i in range(1,72) if i not in (1,2,4,8,16,32,64))
   data.extend(int(payload[i:i+8],2) for i in range(0,64,8))
  reports.append(dict(word=at//9,state=state,corrected_bit=bit))
 ok=all(r["state"]!="uncorrectable" for r in reports)
 return dict(decodable=ok,data_base64=b64(bytes(data)) if ok else None,words=reports)
def leaf(i,b):return sha(b"\0"+i.to_bytes(8,"big")+len(b).to_bytes(8,"big")+b)
def node(a,b):return sha(b"\1"+a+b)
def root(n,b):return sha(b"\2"+n.to_bytes(8,"big")+b).hex()
def merkle_build(leaves,index):
 hashes=[leaf(i,dec(x)) for i,x in enumerate(leaves)]
 def direct(values,idx):
  if len(values)==1:return values[0],[]
  m=len(values)//2
  a,pa=direct(values[:m],idx) if idx<m else direct(values[:m],-1)
  b,pb=direct(values[m:],idx-m) if idx>=m else direct(values[m:],-1)
  proof=[] if idx<0 else pa+[b] if idx<m else pb+[a]
  return node(a,b),proof
 r,s=direct(hashes,index);return dict(root=root(len(leaves),r),count=len(leaves),index=index,siblings=[x.hex() for x in s])
def merkle_verify(leaf_base64,index,count,siblings,expected_root):
 # Independent recursive reconstruction consumes a reversed proof.
 proof=list(reversed([bytes.fromhex(x) for x in siblings]))
 def walk(n,i):
  if n==1:return leaf(index,dec(leaf_base64))
  sibling=proof.pop(0);m=n//2
  return node(walk(m,i),sibling) if i<m else node(sibling,walk(n-m,i-m))
 result=root(count,walk(count,index));assert not proof
 return result==expected_root
def rolling(reference_base64,target_base64,block_size):
 ref,tgt=dec(reference_base64),dec(target_base64);n=block_size;matches=[]
 for i in range(len(tgt)-n+1):
  for j in range(len(ref)//n):
   if ref[j*n:(j+1)*n]==tgt[i:i+n]:matches.append(dict(reference_block=j,reference_start=j*n,target_start=i,sha256=sha(tgt[i:i+n]).hex()))
 return dict(block_size=n,reference_blocks=len(ref)//n,ignored_reference_tail_bytes=len(ref)%n,matches=matches)
def chunks(data_base64,min_size,max_size,mask_bits):
 b=dec(data_base64);out=[];start=0
 for i in range(len(b)):
  # Recompute from scratch for each position, independent of rolling state.
  h=sum((c+1)*257**power for power,c in enumerate(reversed(b[max(start,i-31):i+1])))%(1<<64)
  n=i-start+1
  reason="max" if n>=max_size else "hash" if n>=min_size and h&((1<<mask_bits)-1)==0 else "end" if i+1==len(b) else None
  if reason:out.append(dict(start=start,end=i+1,sha256=sha(b[start:i+1]).hex(),reason=reason));start=i+1
 return out
ORACLES=[build,recover,hamming_encode,hamming_decode,merkle_build,merkle_verify,rolling,chunks]
data=[b64(b"12345678"),b64(b"ABCDabcd"),b64(b"0000zzzz")];built=build(data,2);damaged=built["shards"].copy();damaged[0]=None;damaged[4]=None
code=hamming_encode(data[0]);proof=merkle_build(data,1)
SAMPLES=[dict(data=data,parity_count=2),dict(shards=damaged,data_count=3,parity_count=2),dict(data_base64=data[0]),
 dict(code_base64=code["code_base64"]),dict(leaves=data,index=1),dict(leaf_base64=data[1],index=1,count=3,siblings=proof["siblings"],expected_root=proof["root"]),
 dict(reference_base64=b64(b"abcdefghABCDEFGHabcdefgh!"),target_base64=b64(b"xabcdefghABCDEFGHabcdefgh"),block_size=8),
 dict(data_base64=b64(bytes((i*31+7)%256 for i in range(401))),min_size=32,max_size=64,mask_bits=4)]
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
 inp={};data={};steps=[];lines=[];out={};expected={}
 def input_(k,t,v):inp[k]=t;data[k]=v;return "inputs."+k
 def add(id,op,bindings,want):
  ref=lambda x:isinstance(x,str) and x.startswith(("steps.","inputs."))
  args={k:dict(ref=v) if ref(v) else dict(value=v) for k,v in bindings.items()}
  steps.append(dict(id=id,use=op+"@1.0.0",**{"with":args}));out[id]=dict(ref="steps."+id);expected[id]=want
  lines.append("let "+id+"="+op+"@1.0.0("+",".join(k+"="+("$"+v if ref(v) else json.dumps(v)) for k,v in bindings.items())+");")
 a=SAMPLES[0];add("build",OPS[0],dict(data=input_("data","array",a["data"]),parity_count=input_("parity","int64",a["parity_count"])),built)
 add("shards","object.get_array",dict(object="steps.build",field="shards"),built["shards"])
 # Exact checked splice intentionally removes two known shards in the
 # synthetic loss scenario. The actual native build is its checked base.
 damage=SAMPLES[1]["shards"]
 add("loss_patch","array.splice_diff",dict(before="steps.shards",after=input_("loss_scenario","array",damage)),dict(index=0,remove=built["shards"],insert=damage,before_sha256=sha(json.dumps(built["shards"],separators=(",",":")).encode()).hex(),after_sha256=sha(json.dumps(damage,separators=(",",":")).encode()).hex()))
 add("damaged","array.splice_apply",dict(base="steps.shards",patch="steps.loss_patch"),damage)
 add("recover",OPS[1],dict(shards="steps.damaged",data_count=input_("data_count","int64",3),parity_count="inputs.parity"),built)
 add("encode",OPS[2],dict(data_base64=input_("word","string",SAMPLES[2]["data_base64"])),code)
 add("code","object.get_string",dict(object="steps.encode",field="code_base64"),code["code_base64"])
 add("decode",OPS[3],dict(code_base64="steps.code"),hamming_decode(code["code_base64"]))
 add("proof",OPS[4],dict(leaves="inputs.data",index=input_("index","int64",1)),proof)
 add("siblings","object.get_array",dict(object="steps.proof",field="siblings"),proof["siblings"])
 add("verify",OPS[5],dict(leaf_base64=input_("reviewed_leaf","string",SAMPLES[5]["leaf_base64"]),index="inputs.index",count="inputs.data_count",siblings="steps.siblings",expected_root=input_("trusted_root","string",proof["root"])),True)
 for i,id in [(6,"matches"),(7,"chunks")]:
  args={k:input_(id+"_"+k,PORTS[i][k],v) for k,v in SAMPLES[i].items()}
  add(id,OPS[i],args,ORACLES[i](**SAMPLES[i]))
 text="loom 1;\nformula transfer59;\n"+"".join(f"input {k}: {v};\n" for k,v in inp.items())+"\n".join(lines)+"\n"+"".join(f"output {k}=$steps.{k};\n" for k in out)
 return dict(schema=1,name="transfer59",inputs=inp,steps=steps,outputs=out),text,data,expected
def main():
 only=sys.argv[1]=="--oracle-only";cli=None if only else Path(sys.argv[1]).resolve(strict=True);rng=random.Random(592065);good=bad=0
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);fj=p/"f.json";ft=p/"f.loom";fi=p/"input.json"
  def run(i,data,reject=False,want=None):
   nonlocal good,bad
   if only:
    if reject:return
    expected=ORACLES[i](**data) if want is None else want
    if want is not None and i!=1:strict(ORACLES[i](**data),want)
    good+=1;return expected
   op=OPS[i]+"@1.0.0";ports=PORTS[i]
   fj.write_text(json.dumps(dict(schema=1,name="probe",inputs=ports,steps=[dict(id="r",use=op,**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.r")))))
   ft.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+"let r="+op+"("+",".join(k+"=$inputs."+k for k in ports)+");\noutput result=$steps.r;\n")
   fi.write_text(json.dumps(data))
   rs=[subprocess.run([cli,cmd,fp,"--input",fi],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,fp in [("run",fj),("run-text",ft)]]
   if reject:
    assert all(x.returncode==1 and not x.stdout.strip() for x in rs),(i,[(x.returncode,x.stderr) for x in rs]);bad+=1;return
   assert all(x.returncode==0 and not x.stderr for x in rs),(i,[(x.returncode,x.stderr) for x in rs]);assert rs[0].stdout==rs[1].stdout
   got=json.loads(rs[0].stdout)["result"];strict(got,ORACLES[i](**data) if want is None else want);good+=1;return got
  for i,s in enumerate(SAMPLES):run(i,s)
  # All erasure patterns up to redundancy for small independently built sets.
  for k,p in [(2,1),(2,2),(3,2),(4,2)]:
   data=[b64(bytes(rng.randrange(256) for _ in range(3))) for _ in range(k)]
   want=build(data,p);run(0,dict(data=data,parity_count=p))
   for n in range(p+1):
    for missing in it.combinations(range(k+p),n):
     ds=[None if i in missing else x for i,x in enumerate(want["shards"])]
     strict(recover(ds,k,p),want);run(1,dict(shards=ds,data_count=k,parity_count=p),want=want)
   run(1,dict(shards=[None]* (p+1)+want["shards"][p+1:],data_count=k,parity_count=p))
  # Validate all single and double errors independently; dispatch only selected
  # representatives in CLI (Go tests cover all pairs natively).
  for data in [bytes(8),bytes(range(8)),bytes([255]*8)]:
   enc=run(2,dict(data_base64=b64(data)));wire=dec(enc["code_base64"])
   for n in (1,2):
    for flip in it.combinations(range(72),n):
     b=bytearray(wire)
     for bit in flip:b[bit//8]^=1<<(7-bit%8)
     result=hamming_decode(b64(b))
     assert result["decodable"]==(n==1)
     if n==1:assert result["data_base64"]==b64(data) and result["words"][0]["corrected_bit"]==flip[0]+1
     if flip[0] in (0,7,15,31,63,70,71) and (n==1 or flip[1] in (1,8,32,64,71)):
      run(3,dict(code_base64=b64(b)))
  for n in [1,2,3,5,7,16,17,128]:
   leaves=[b64(bytes(rng.randrange(256) for _ in range(i%4))) for i in range(n)]
   for i in sorted({0,n//2,n-1}):
    m=run(4,dict(leaves=leaves,index=i))
    args=dict(leaf_base64=leaves[i],index=i,count=n,siblings=m["siblings"],expected_root=m["root"])
    run(5,args);run(5,dict(args,leaf_base64=b64(b"not in leaf")))
  for _ in range(12):
   ref=bytes(rng.randrange(4) for _ in range(rng.randrange(8,100)));target=ref[::-1]+ref[:20]+ref[8:40]
   run(6,dict(reference_base64=b64(ref),target_base64=b64(target),block_size=rng.randrange(8,17)))
   raw=bytes(rng.randrange(256) for _ in range(rng.randrange(0,500)))
   run(7,dict(data_base64=b64(raw),min_size=32,max_size=rng.randrange(32,100),mask_bits=rng.randrange(4,8)))
  # Bounds and exact bytes. Large shard cap tested with known original data,
  # avoiding unnecessary determinant oracle per-column.
  cap=[b64(bytes([i])*8192) for i in range(2)];cap_expected=build(cap,1)
  run(0,dict(data=cap,parity_count=1),want=cap_expected)
  run(1,dict(shards=[None,cap_expected["shards"][1],cap_expected["shards"][2]],data_count=2,parity_count=1),want=cap_expected)
  for i,x in [(2,dict(data_base64="")),(3,dict(code_base64="")),(6,dict(reference_base64="",target_base64="",block_size=8)),(7,dict(data_base64="",min_size=32,max_size=32,mask_bits=4))]:run(i,x)
  badsh=built["shards"].copy();badsh[-1]=b64(b"XXXXXXXX")
  for i,x in [
   (0,dict(data=["YQ==",""],parity_count=1)),(0,dict(data=["YR==","YQ=="],parity_count=1)),(0,dict(data=[b64(bytes(8193)),b64(bytes(8193))],parity_count=1)),
   (1,dict(shards=badsh,data_count=3,parity_count=2)),(1,dict(shards=[None,None],data_count=2,parity_count=1)),
   (2,dict(data_base64="YQ==")),(2,dict(data_base64=b64(bytes(8200)))),(3,dict(code_base64="YQ==")),
   (4,dict(leaves=[],index=0)),(4,dict(leaves=[""]*129,index=0)),(4,dict(leaves=[b64(bytes(4097))],index=0)),
   (5,dict(SAMPLES[5],siblings=[])),(5,dict(SAMPLES[5],expected_root="ABC")),
   (6,dict(reference_base64="",target_base64="",block_size=7)),(6,dict(reference_base64=b64(bytes(8*1025)),target_base64="",block_size=8)),
   (6,dict(reference_base64=b64(bytes(8*65)),target_base64=b64(bytes(100)),block_size=8)),
   (7,dict(data_base64="",min_size=31,max_size=64,mask_bits=4)),(7,dict(data_base64=b64(bytes(262145)),min_size=32,max_size=64,mask_bits=4))
  ]:run(i,x,True)
  here=Path(__file__).parent;j,t,d,e=bundle()
  strict(json.loads((here/"formula.json").read_text()),j);assert (here/"formula.loom").read_text()==t
  strict(json.loads((here/"input.json").read_text()),d);strict(json.loads((here/"expected.json").read_text()),e)
  if only:
   print(f"{good} planned positive reference cases; exhaustive 3x2628 single/double checks; fixture exact; no native execution");return
  rs=[subprocess.run([cli,cmd,here/f,"--input",here/"input.json"],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,f in [("run","formula.json"),("run-text","formula.loom")]]
  assert all(x.returncode==0 and not x.stderr for x in rs) and rs[0].stdout==rs[1].stdout
  strict(json.loads(rs[0].stdout),e)
 print(f"{good} positive, {bad} whole refusals, both DSL; 13-step actual dataflow; all 7884 independent single/double checks")
if __name__=="__main__":main()
