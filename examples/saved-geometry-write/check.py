"""Independent exact finite decimal/struct/checksum oracles, synthetic only."""
import base64,fractions,hashlib,json,struct,subprocess,sys,tempfile
from functools import reduce
from operator import xor
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="geometry-write-proof-") as tmp:
    root=Path(tmp)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(loom,port,value,want=None,reject=False):
        p=root/"flow.loom";p.write_text(loom,encoding="utf8")
        j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=root/"input.json";i.write_text(json.dumps({port:value}),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
        else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
    def atom(name,port,typ,value):
        check(f"loom 1;\nformula saved;\ninput {port}:{typ};\nlet v={name}@1.0.0({port}=$inputs.{port});\noutput value=$steps.v;\n",port,value,reject=True)
    def roundtrip(enc,dec,port,typ,value,text):
        check(f"loom 1;\nformula saved;\ninput {port}:{typ};\nlet t={enc}@1.0.0({port}=$inputs.{port});\nlet v={dec}@1.0.0(text=$steps.t);\noutput text=$steps.t;\noutput value=$steps.v;\n",port,value,dict(text=text,value=value))
    def rat(v):
        q=fractions.Fraction(v);return dict(numerator=str(q.numerator),denominator=str(q.denominator))
    vertices=[["0","0","0"],["1.25","0","0"],["0","-0.5","0"]];faces=[[0,1,2]]
    mesh=dict(vertices=[[rat(v) for v in p] for p in vertices],faces=faces)
    pointlines="".join(" ".join(p)+"\n" for p in vertices);obj="".join("v "+" ".join(p)+"\n" for p in vertices)+"f 1 2 3\n"
    check((here/"obj.loom").read_text(),"mesh",mesh,dict(text=obj,mesh=mesh))
    ply="ply\nformat ascii 1.0\nelement vertex 3\nproperty double x\nproperty double y\nproperty double z\nelement face 1\nproperty list uchar int vertex_indices\nend_header\n"+pointlines+"3 0 1 2\n"
    roundtrip("file.encode_ply_ascii_mesh","file.decode_ply_ascii_mesh","mesh","object",mesh,ply)
    vtk="# vtk DataFile Version 3.0\nAtomLoom saved mesh\nASCII\nDATASET POLYDATA\nPOINTS 3 double\n"+pointlines+"POLYGONS 1 4\n3 0 1 2\n"
    roundtrip("file.encode_vtk_legacy_mesh","file.decode_vtk_legacy_mesh","mesh","object",mesh,vtk)
    for name in ["file.encode_obj_mesh","file.encode_ply_ascii_mesh","file.encode_vtk_legacy_mesh"]:
        atom(name,"mesh","object",dict(vertices=mesh["vertices"],faces=[[0,1,3]]))
    vals=[-0.,.5,1.25,-2.];scale=fractions.Fraction(1,8)
    samples=[dict(bits_hex=struct.pack(">f",v).hex(),**rat(fractions.Fraction(struct.unpack(">f",struct.pack(">f",v))[0])*scale)) for v in vals]
    image=dict(width=2,height=2,channels=1,endian="little",scale=rat(scale),samples=samples)
    raw=b"Pf\n2 2\n-0.125\n"+struct.pack("<4f",*(vals[2:]+vals[:2]))
    check((here/"pfm.loom").read_text(),"image",image,dict(bytes_base64=base64.b64encode(raw).decode(),image=image))
    atom("image.encode_pfm_samples","image","object",{**image,"samples":[{**samples[0],"numerator":"1"}]+samples[1:]})
    rows=[dict(ordinal=0,talker="GP",sentence="TXT",fields=["fixture","", "Ω".encode().hex()])]
    body="GPTXT,"+",".join(rows[0]["fields"]);nmea=f"${body}*{reduce(xor,body.encode(),0):02X}\n"
    roundtrip("file.encode_nmea_sentences","file.decode_nmea_sentences","records","records",rows,nmea)
    atom("file.encode_nmea_sentences","records","records",[{**rows[0],"fields":["a,b"]}])
    def ihex(kind,address,data):
        v=bytes([len(data)])+struct.pack(">HB",address,kind)+data
        return ":"+(v+bytes([-sum(v)&255])).hex().upper()+"\n"
    doc=dict(segments=[dict(address=65535,bytes=2,data_base64="QUI="),dict(address=2**32-1,bytes=1,data_base64="eA==")],entry=dict(kind="linear",address=7))
    txt=ihex(0,65535,b"A")+ihex(4,0,b"\0\1")+ihex(0,0,b"B")+ihex(4,0,b"\xff\xff")+ihex(0,65535,b"x")+ihex(5,0,struct.pack(">I",7))+ihex(1,0,b"")
    roundtrip("file.encode_intel_hex_segments","file.decode_intel_hex_segments","document","object",doc,txt)
    atom("file.encode_intel_hex_segments","document","object",{**doc,"segments":[doc["segments"][0],dict(address=65536,bytes=1,data_base64="QQ==")]})
print("PASS six exact serializers and six decoder roundtrips plus six whole refusals both DSL")
