"""Independent exact synthetic tensor and pixel sample fixture oracle."""
import base64,hashlib,json,struct,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
b64=lambda b:base64.b64encode(b).decode()
with tempfile.TemporaryDirectory(prefix="sample-audit-proof-") as tmp:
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
        check(f"loom 1;\nformula saved;\ninput data:string;\nlet v={name}@1.0.0(data=$inputs.data);\noutput value=$steps.v;\n",{"data":b64(raw)},{"value":want},reject)
    h=json.dumps(dict(a=dict(dtype="U8",shape=[1],data_offsets=[0,1]),b=dict(dtype="I64",shape=[2],data_offsets=[1,17])),separators=(",",":")).encode()
    safe=struct.pack("<Q",len(h))+h+b"\xff"+struct.pack("<qq",-2**63,2**63-1)
    text="loom 1;\nformula saved;\ninput data:string;\ninput name:string;\nlet result=file.decode_safetensors_integer_tensor@1.0.0(data=$inputs.data,name=$inputs.name);\noutput result=$steps.result;\n"
    check(text,dict(data=b64(safe),name="b"),dict(result=dict(name="b",dtype="I64",shape=[2],values=[-2**63,2**63-1])))
    check(text,dict(data=b64(safe),name="missing"),reject=True)
    vals=[-2**31,0,2**31-1,-1]
    mat=struct.pack("<IIIII",20,2,2,0,2)+b"x\0"+struct.pack("<iiii",*vals)
    atom("file.decode_mat_v4_integer_matrix",mat,dict(name="x",kind="int32",endian="little",rows=2,columns=2,values=vals))
    atom("file.decode_mat_v4_integer_matrix",mat+b"x",reject=True)
    idx=bytes([0,0,12,2])+struct.pack(">IIiiii",2,2,*vals)
    check((here/"idx.loom").read_text(),dict(kind="int32",shape=[2,2],values=vals),dict(data=b64(idx)))
    check((here/"idx.loom").read_text(),dict(kind="int8",shape=[1],values=[128]),reject=True)
    rgba=[0,1,32768,65535]
    ff=b"farbfeld"+struct.pack(">II4H",1,1,*rgba)
    ftext="loom 1;\nformula saved;\ninput width:int64;\ninput height:int64;\ninput rgba16:array;\nlet data=image.encode_farbfeld_rgba16@1.0.0(width=$inputs.width,height=$inputs.height,rgba16=$inputs.rgba16);\noutput data=$steps.data;\n"
    check(ftext,dict(width=1,height=1,rgba16=rgba),dict(data=b64(ff)))
    check(ftext,dict(width=1,height=1,rgba16=[0,1,2,-1]),reject=True)
    xtext="loom 1;\nformula saved;\ninput width:int64;\ninput height:int64;\ninput rgba_base64:string;\nlet text=image.encode_xpm2_rgba@1.0.0(width=$inputs.width,height=$inputs.height,rgba_base64=$inputs.rgba_base64);\noutput text=$steps.text;\n"
    pixels=bytes.fromhex("aabbccff00000000aabbccff")
    check(xtext,dict(width=3,height=1,rgba_base64=b64(pixels)),dict(text="! XPM2\n3 1 2 2\nAA c #aabbcc\nAB c None\nAAABAA\n"))
    check(xtext,dict(width=1,height=1,rgba_base64=b64(bytes([0,0,0,127]))),reject=True)
    raw=b"P5\n# raw saved sample\n2 1\n255\n"+bytes([32,35])
    check((here/"netpbm.loom").read_text(),dict(data=b64(raw)),dict(image=dict(width=2,height=1,channels=1,max_sample=255,samples=[32,35])))
    check((here/"netpbm.loom").read_text(),dict(data=b64(raw+b"\n")),reject=True)
print("PASS 6 exact and 6 refusals both DSL forms")
