"""Independent struct and integer encoding oracle: saved section envelopes."""
import base64,hashlib,json,struct,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
def b64(x):return base64.b64encode(x).decode()
def apple(entries):
    # Compute offsets without the implementation under test.
    pos=26+12*len(entries);table=[]
    for ident,payload in entries:
        table.append(struct.pack(">III",ident,pos,len(payload)));pos+=len(payload)
    return struct.pack(">II16sH",0x51607,0x20000,b"",len(entries))+b"".join(table)+b"".join(x[1] for x in entries)
def uleb(n):
    digits=[]
    while n>=128: digits.append((n%128)+128);n//=128
    return bytes(digits+[n])
def wasm(sections):return b"\x00asm\x01\x00\x00\x00"+b"".join(bytes([i])+uleb(len(p))+p for i,p in sections)
def iff(kind,chunks):
    body=kind.encode("ascii")+b"".join(i.encode("ascii")+struct.pack(">I",len(p))+p+b"\x00"*(len(p)%2) for i,p in chunks)
    return b"FORM"+struct.pack(">I",len(body))+body
def entries(v):return [dict(id=i,data_base64=b64(p)) for i,p in v]

exact=refusals=0
with tempfile.TemporaryDirectory(prefix="saved44-proof-") as tmp:
    p=Path(tmp); root=p/"flow.loom";portable=p/"flow.json";inp=p/"input.json"
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=20,stdin=subprocess.DEVNULL)
    def check(loom,inputs,want=None,reject=False):
        global exact,refusals
        root.write_text(loom);c=call("compile-text",root);assert c.returncode==0 and not c.stderr,c.stderr;portable.write_bytes(c.stdout)
        inp.write_text(json.dumps(inputs));a,b=call("run-text",root,"--input",inp),call("run",portable,"--input",inp)
        if reject:
            assert a.returncode==b.returncode==1 and not a.stdout and not b.stdout and a.stderr==b.stderr,(a,b);refusals+=1
        else:
            assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a,b,want);exact+=1
    def reader(name):return f"loom 1; formula saved; input data:string; let v=file.decode_{name}@1.0.0(data=$inputs.data); output value=$steps.v;"
    for v in [[],[(2,b"abc"),(9,b""),(4294967295,bytes(range(256)))],[(3,b""),(5,b"Z")]]:
        data=apple(v);r=entries(v);check((here/"appledouble.loom").read_text(),dict(entries=r),dict(entries=r,data=b64(data)))
    data=apple([(2,b"abc"),(9,b"x")])
    read=reader("appledouble_entries")
    for bad in [data[:-1],data+b"x",data[:30]+struct.pack(">I",0)+data[34:],data[:8]+b"x"+data[9:],apple([(2,b"a"),(2,b"b")]),apple([(1,b"x")])]:
        check(read,dict(data=b64(bad)),reject=True)
    check((here/"appledouble.loom").read_text(),dict(entries=entries([(1,b"")])),reject=True)
    for v in [[],[(0,b"\0"),(1,b"\0"),(12,b"\0"),(10,b"\0"),(11,b"\0"),(0,b"\1x")],[(0,bytes([127])+bytes(127))]]:
        r=entries(v);check((here/"wasm.loom").read_text(),dict(sections=r),dict(sections=r,data=b64(wasm(v))))
    read=reader("wasm_core_sections")
    for bad in [wasm([])+b"\0\x80\0",wasm([])+b"\0\xff\xff\xff\xff\x1f",wasm([(1,b""),(1,b"")]),wasm([(10,b""),(12,b"")]),wasm([(13,b"")]),wasm([(0,b"abc")])[:-1]]:
        check(read,dict(data=b64(bad)),reject=True)
    check((here/"wasm.loom").read_text(),dict(sections=entries([(10,b""),(8,b"")])),reject=True)
    for kind,v in [("ILBM",[]),("ILBM",[("ANNO",b"abc"),("BODY",b"\x00\xff"),("ANNO",b"")]),("8SVX",[("NAME",b"X"),("AUTH",b"AB")])]:
        obj=dict(form_type=kind,chunks=entries(v));check((here/"iff.loom").read_text(),dict(document=obj),dict(document=obj,data=b64(iff(kind,v))))
    data=iff("ILBM",[("ANNO",b"abc")]);read=reader("iff_form_chunks")
    for bad in [data[:-1],data+b"\0",data[:-1]+b"\x01",data[:12]+b"\x00NNO"+data[16:],data[:16]+struct.pack(">I",0xffffffff)+data[20:]]:
        check(read,dict(data=b64(bad)),reject=True)
    check((here/"iff.loom").read_text(),dict(document=dict(form_type="BAD",chunks=[])),reject=True)
print(f"PASS {exact} exact roundtrip test vectors and {refusals} whole refusals across six codecs, both DSL")
