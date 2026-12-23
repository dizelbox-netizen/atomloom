"""Independent exact synthetic scientific interchange and pixel fixtures."""
import base64,hashlib,json,struct,subprocess,sys,tempfile
from fractions import Fraction
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
b64=lambda b:base64.b64encode(b).decode()
with tempfile.TemporaryDirectory(prefix="science-audit-proof-") as tmp:
    root=Path(tmp)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(text,inputs,want=None,reject=False):
        p=root/"flow.loom";p.write_text(text,encoding="utf8")
        j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=root/"input.json";i.write_text(json.dumps(inputs),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
        else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
    fields=[dict(field=1,kind="fixed64",value=str(2**64-1)),dict(field=2,kind="fixed32",value=str(2**32-1)),dict(field=3,kind="bytes",value="AP8=")]
    proto=bytes([9])+struct.pack("<Q",2**64-1)+bytes([21])+struct.pack("<I",2**32-1)+bytes([26,2,0,255])
    check((here/"protobuf.loom").read_text(),dict(fields=fields),dict(data=b64(proto)))
    check((here/"protobuf.loom").read_text(),dict(fields=[dict(field=0,kind="varint",value="0")]),reject=True)
    def coord(v):
        f=Fraction(v);return dict(bits_hex=struct.pack(">d",v).hex(),numerator=str(f.numerator),denominator=str(f.denominator))
    geom=dict(type="LineString",coordinates=[[coord(-0.0),coord(0.5)],[coord(1.25),coord(-2.0)]])
    wkb=bytes([1])+struct.pack("<IIdddd",2,2,-0.0,0.5,1.25,-2.0)
    wtext="loom 1;\nformula saved;\ninput geometry:object;\nlet data=file.encode_wkb_geometry@1.0.0(geometry=$inputs.geometry);\noutput data=$steps.data;\n"
    check(wtext,dict(geometry=geom),dict(data=b64(wkb)))
    geom["coordinates"][0][0]["numerator"]="1";check(wtext,dict(geometry=geom),reject=True)
    ntext="loom 1;\nformula saved;\ninput kind:string;\ninput shape:array;\ninput values:array;\ninput endian:string;\nlet data=file.encode_nrrd_integer_tensor@1.0.0(kind=$inputs.kind,shape=$inputs.shape,values=$inputs.values,endian=$inputs.endian);\noutput data=$steps.data;\n"
    raw=b"NRRD0005\ntype: int32\ndimension: 2\nsizes: 2 1\nencoding: raw\nendian: little\n\n"+struct.pack("<ii",-2**31,2**31-1)
    check(ntext,dict(kind="int32",shape=[2,1],values=[-2**31,2**31-1],endian="little"),dict(data=b64(raw)))
    check(ntext,dict(kind="uint8",shape=[1],values=[256],endian="none"),reject=True)
    xtext="loom 1;\nformula saved;\ninput text:string;\nlet image=image.decode_xpm2_rgba@1.0.0(text=$inputs.text);\noutput result=$steps.image;\n"
    xpm="! XPM2\n2 2 2 2\nAA c #ABCDEF\nBB c None\nAABB\nBBAA\n"
    px=bytes.fromhex("abcdefff0000000000000000abcdefff")
    check(xtext,dict(text=xpm),dict(result=dict(width=2,height=2,rgba_base64=b64(px))))
    check(xtext,dict(text=xpm.replace("BBAA","BBXX")),reject=True)
    ftext="loom 1;\nformula saved;\ninput data:string;\nlet image=image.decode_farbfeld_rgba16@1.0.0(data=$inputs.data);\noutput result=$steps.image;\n"
    vals=[0,1,32768,65535,65535,2,3,4];ff=b"farbfeld"+struct.pack(">II8H",2,1,*vals)
    check(ftext,dict(data=b64(ff)),dict(result=dict(width=2,height=1,rgba16=vals)))
    check(ftext,dict(data=b64(ff+b"x")),reject=True)
    coords=[["-0.125","1e-3","0"],["2","0","0"],["0","3","0"]]
    def point(values):
        return [dict(numerator=str(Fraction(s).numerator),denominator=str(Fraction(s).denominator)) for s in values]
    vtk="# vtk DataFile Version 3.0\nfixture\nASCII\nDATASET POLYDATA\nPOINTS 3 double\n"+"\n".join(" ".join(v) for v in coords)+"\nPOLYGONS 1 4\n3 0 1 2\n"
    check((here/"vtk.loom").read_text(),dict(text=vtk),dict(mesh=dict(vertices=[point(p) for p in coords],faces=[[0,1,2]])))
    check((here/"vtk.loom").read_text(),dict(text=vtk.replace("POLYGONS 1 4","POLYGONS 1 5")),reject=True)
print("PASS 6 exact and 6 refusals both DSL forms")
