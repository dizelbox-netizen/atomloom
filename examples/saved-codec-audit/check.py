"""Exact independent byte-and-geometry fixtures for six portable codecs."""
import base64,hashlib,json,struct,subprocess,sys,tempfile
from fractions import Fraction
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
b64=lambda b:base64.b64encode(b).decode()
with tempfile.TemporaryDirectory(prefix="codec-audit-proof-") as tmp:
    root=Path(tmp)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(text,inputs,want=None,reject=False):
        p=root/"flow.loom";p.write_text(text,encoding="utf8")
        j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=root/"input.json";i.write_text(json.dumps(inputs),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
        else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
    def atom(name,raw,want=None,reject=False):
        check(f"loom 1;\nformula saved;\ninput data: string;\nlet v = {name}@1.0.0(data=$inputs.data);\noutput value=$steps.v;\n",{"data":b64(raw)},{"value":want},reject)
    pixels=bytes([1,2,3,4])*2
    qoi=b"qoif"+struct.pack(">II",2,1)+bytes([4,0,0xff,1,2,3,4,0xc0])+b"\0"*7+b"\1"
    check((here/"qoi.loom").read_text(),dict(width=2,height=1,rgba_base64=b64(pixels)),dict(data=b64(qoi)))
    check((here/"qoi.loom").read_text(),dict(width=2,height=1,rgba_base64=""),reject=True)
    npytext="loom 1;\nformula encode;\ninput descr:string;\ninput shape:array;\ninput values:array;\nlet data=file.encode_npy_integer_tensor@1.0.0(descr=$inputs.descr,shape=$inputs.shape,values=$inputs.values);\noutput data=$steps.data;\n"
    h=repr(dict(descr="<i8",fortran_order=False,shape=(2,))).replace("}",", }").encode();h+=b" "*((-(10+len(h)+1))%16)+b"\n"
    npy=b"\x93NUMPY\x01\x00"+struct.pack("<H",len(h))+h+struct.pack("<qq",-2**63,2**63-1)
    check(npytext,dict(descr="<i8",shape=[2],values=[-2**63,2**63-1]),dict(data=b64(npy)))
    check(npytext,dict(descr="|u1",shape=[1],values=[-1]),reject=True)
    cbortext="loom 1;\nformula encode;\ninput document:object;\nlet data=file.encode_cbor_value@1.0.0(document=$inputs.document);\noutput data=$steps.data;\n"
    check(cbortext,dict(document=dict(value=[2**63-1,-2**63,True,None])),dict(data=b64(b"\x84\x1b"+struct.pack(">Q",2**63-1)+b"\x3b"+struct.pack(">Q",2**63-1)+b"\xf5\xf6")))
    check(cbortext,dict(document=dict(value=dict(map=[dict(key="x",value=1),dict(key="x",value=2)]))),reject=True)
    tga=struct.pack("<BBBHHBHHHHBB",0,0,2,0,0,0,0,0,1,2,24,0)+bytes([3,2,1,6,5,4])
    atom("image.decode_tga_rgba",tga,dict(width=1,height=2,rgba_base64=b64(bytes([4,5,6,255,1,2,3,255]))))
    atom("image.decode_tga_rgba",tga[:-1],reject=True)
    header=json.dumps(dict(x=dict(dtype="I16",shape=[2],data_offsets=[0,4])),separators=(",",":")).encode()
    safe=struct.pack("<Q",len(header))+header+struct.pack("<hh",-32768,32767)
    atom("file.inspect_safetensors_manifest",safe,dict(header_bytes=len(header),payload_bytes=4,tensors=[dict(name="x",dtype="I16",shape=[2],offset=0,bytes=4)]))
    atom("file.inspect_safetensors_manifest",safe+b"x",reject=True)
    values=[-0.0,0.5,-2.0]+[0.0]*9
    stl=b"\0"*80+struct.pack("<I12fH",1,*values,0)
    coords=[]
    for v in values:
        f=Fraction(v)
        coords.append(dict(bits_hex=struct.pack(">f",v).hex(),numerator=str(f.numerator),denominator=str(f.denominator)))
    check((here/"stl.loom").read_text(),dict(data=b64(stl)),dict(result=dict(triangles=[dict(ordinal=0,normal=coords[:3],vertices=[coords[3:6],coords[6:9],coords[9:]],attribute=0)])))
    check((here/"stl.loom").read_text(),dict(data=b64(stl[:-1])),reject=True)
print("PASS 6 exact and 6 refusals both DSL forms")
