"""Independent synthetic interchange fixtures and reference text codec checks."""
import base64,binascii,hashlib,json,struct,subprocess,sys,tempfile
from fractions import Fraction
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
b64=lambda b:base64.b64encode(b).decode()
with tempfile.TemporaryDirectory(prefix="interchange-audit-proof-") as tmp:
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
    proto=bytes([0x09])+struct.pack("<Q",2**64-1)+bytes([0x15])+struct.pack("<I",2**32-1)+bytes([0x1a,2,0,255])
    fields=[dict(ordinal=0,offset=0,field=1,kind="fixed64",value=str(2**64-1)),dict(ordinal=1,offset=9,field=2,kind="fixed32",value=str(2**32-1)),dict(ordinal=2,offset=14,field=3,kind="bytes",value="AP8=")]
    check((here/"protobuf.loom").read_text(),dict(data=b64(proto)),dict(fields=fields))
    check((here/"protobuf.loom").read_text(),dict(data=b64(proto[:-1])),reject=True)
    points=[(-0.0,0.5),(1.25,-2.0)]
    raw=b"\0"+struct.pack(">II",2,len(points))+b"".join(struct.pack(">dd",*p) for p in points)
    def coord(v):
        f=Fraction(v);return dict(bits_hex=struct.pack(">d",v).hex(),numerator=str(f.numerator),denominator=str(f.denominator))
    atom("file.decode_wkb_geometry",raw,dict(type="LineString",coordinates=[[coord(v) for v in p] for p in points]))
    atom("file.decode_wkb_geometry",raw[:-1],reject=True)
    rtf=r"{\rtf1\ansi {\i hi}\tab \u-10179?\u-8576?\line bye}"
    check((here/"rtf.loom").read_text(),dict(text=rtf),dict(plain="hi\t🚀\nbye"))
    check((here/"rtf.loom").read_text(),dict(text=r"{\rtf1\ansi {\field x}}"),reject=True)
    hdr=b"NRRD0005\r\n# synthetic\r\ntype: int32\r\ndimension: 2\r\nsizes: 2 1\r\nencoding: raw\r\nendian: little\r\n\r\n"
    data=hdr+struct.pack("<ii",-2**31,2**31-1)
    atom("file.decode_nrrd_integer_tensor",data,dict(kind="int32",shape=[2,1],values=[-2**31,2**31-1]))
    atom("file.decode_nrrd_integer_tensor",data+b"x",reject=True)
    raw=b"A"*75+b" \xff\r\n"
    qp="A"*75+"=\r\n=20=FF=0D=0A"
    atom("encoding.quoted_printable_encode_bytes",raw,qp)
    raw=b"abc\0\xff"
    uu="begin 600 data\n"+binascii.b2a_uu(raw,backtick=True).decode()+"`\nend\n"
    atom("encoding.uu_encode_bytes",raw,uu)
    # Canonical Base64 refusal at both encoders; use direct textual port input.
    for name in ("encoding.quoted_printable_encode_bytes","encoding.uu_encode_bytes"):
        check(f"loom 1;\nformula saved;\ninput data:string;\nlet v={name}@1.0.0(data=$inputs.data);\noutput value=$steps.v;\n",dict(data="AA==\n"),reject=True)
print("PASS 6 exact and 6 refusals both DSL forms")
