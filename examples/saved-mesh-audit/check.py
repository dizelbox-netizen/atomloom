"""Independent synthetic fixtures for portable encoders and decimal mesh parsers."""
import base64,hashlib,json,struct,subprocess,sys,tempfile
from fractions import Fraction
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
b64=lambda b:base64.b64encode(b).decode()
with tempfile.TemporaryDirectory(prefix="mesh-audit-proof-") as tmp:
    root=Path(tmp)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(text,inputs,want=None,reject=False):
        p=root/"flow.loom";p.write_text(text,encoding="utf8")
        j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=root/"input.json";i.write_text(json.dumps(inputs),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
        else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
    def image_encoder(name,port,raw,w,h,want,reject=False):
        check(f"loom 1;\nformula saved;\ninput {port}:string;\ninput width:int64;\ninput height:int64;\nlet data={name}@1.0.0({port}=$inputs.{port},width=$inputs.width,height=$inputs.height);\noutput data=$steps.data;\n",{port:b64(raw),"width":w,"height":h},dict(data=b64(want)),reject)
    raw=bytes([1,2,3,4,5,6]);body=bytes([6,5,4,0,3,2,1,0]);bmp=b"BM"+struct.pack("<III",54+len(body),0,54)+struct.pack("<IiiHHIIiiII",40,1,2,1,24,0,len(body),0,0,0,0)+body
    image_encoder("image.encode_bmp_rgb24","rgb_base64",raw,1,2,bmp)
    image_encoder("image.encode_bmp_rgb24","rgb_base64",raw[:-1],1,2,bmp,True)
    raw=bytes([1,2,3,4])*2+bytes([5,6,7,8]);tga=struct.pack("<BBBHHBHHHHBB",0,0,10,0,0,0,0,0,3,1,32,40)+bytes([129,3,2,1,4,0,7,6,5,8])
    image_encoder("image.encode_tga_rgba","rgba_base64",raw,3,1,tga)
    image_encoder("image.encode_tga_rgba","rgba_base64",raw[:-1],3,1,tga,True)
    bdoc=dict(value=dict(dictionary=[dict(key_base64=b64(b"z"),value=-2**63),dict(key_base64=b64(b"a"),value=dict(bytes_base64=b64(b"\0\xff")))]))
    check((here/"bencode.loom").read_text(),dict(document=bdoc),dict(data=b64(b"d1:a2:\0\xff1:zi-9223372036854775808ee")))
    check((here/"bencode.loom").read_text(),dict(document=dict(value=True)),reject=True)
    mtext="loom 1;\nformula saved;\ninput document:object;\nlet data=file.encode_messagepack_value@1.0.0(document=$inputs.document);\noutput data=$steps.data;\n"
    mdoc=dict(value=[2**63-1,-2**63,False,dict(bytes_base64=b64(b"\xff"))])
    msg=bytes([0x94,0xcf])+struct.pack(">Q",2**63-1)+bytes([0xd3])+struct.pack(">q",-2**63)+bytes([0xc2,0xc4,1,255])
    check(mtext,dict(document=mdoc),dict(data=b64(msg)))
    check(mtext,dict(document=dict(value=dict(map=[dict(key="a",value=1),dict(key="a",value=2)]))),reject=True)
    def point(values):
        out=[]
        for s in values:
            v=Fraction(s);out.append(dict(numerator=str(v.numerator),denominator=str(v.denominator)))
        return out
    coords=[["-0.125","1e-3","0"],["2","0","0"],["0","3","0"]]
    geo=dict(vertices=[point(v) for v in coords],faces=[[0,1,2]])
    obj="\n".join("v "+" ".join(v) for v in coords)+"\nf 1 2 -1\n"
    check((here/"obj.loom").read_text(),dict(text=obj),dict(mesh=geo))
    check((here/"obj.loom").read_text(),dict(text=obj+"usemtl foo"),reject=True)
    ply="ply\nformat ascii 1.0\nelement vertex 3\nproperty double x\nproperty double y\nproperty double z\nelement face 1\nproperty list uchar int vertex_indices\nend_header\n"+"\n".join(" ".join(v) for v in coords)+"\n3 0 1 2\n"
    ptext="loom 1;\nformula saved;\ninput text:string;\nlet mesh=file.decode_ply_ascii_mesh@1.0.0(text=$inputs.text);\noutput mesh=$steps.mesh;\n"
    check(ptext,dict(text=ply),dict(mesh=geo))
    check(ptext,dict(text=ply.replace("3 0 1 2","3 0 1 3")),reject=True)
print("PASS 6 exact and 6 refusals both DSL forms")
