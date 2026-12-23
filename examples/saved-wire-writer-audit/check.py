"""Independent struct/varint byte oracle for offline wire transforms."""
import base64,hashlib,json,struct,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
b64=lambda b:base64.b64encode(b).decode()
with tempfile.TemporaryDirectory(prefix="wire-writer-audit-proof-") as tmp:
    root=Path(tmp)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(text,inputs,want=None,reject=False):
        p=root/"flow.loom";p.write_text(text,encoding="utf8")
        j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=root/"input.json";i.write_text(json.dumps(inputs),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
        else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
    schema=[dict(field="n",kind="int64"),dict(field="b",kind="bytes"),dict(field="ok",kind="bool")]
    values=dict(n=-2**63,b=b64(b"abc"),ok=True)
    xdr=struct.pack(">qI",-2**63,3)+b"abc\0"+struct.pack(">I",1)
    check((here/"xdr.loom").read_text(),dict(schema=schema,values=values),dict(data=b64(xdr)))
    check((here/"xdr.loom").read_text(),dict(schema=schema,values=dict(n=0,b="!",ok=True)),reject=True)
    def zig(n):
        v=(n<<1)^(n>>63);out=bytearray()
        while v>=128:out.append((v&127)|128);v>>=7
        out.append(v);return bytes(out)
    text="loom 1;\nformula saved;\ninput schema:records;\ninput values:object;\nlet data=file.encode_avro_primitive_record@1.0.0(schema=$inputs.schema,values=$inputs.values);\noutput data=$steps.data;\n"
    sch=[dict(field="n",kind="long"),dict(field="s",kind="string"),dict(field="ok",kind="bool"),dict(field="missing",kind="null")]
    raw=zig(2**63-1)+zig(3)+b"abc"+b"\0"
    check(text,dict(schema=sch,values=dict(n=2**63-1,s="abc",ok=False,missing=None)),dict(data=b64(raw)))
    check(text,dict(schema=sch,values=dict(n=1,s="abc",ok=1,missing=None)),reject=True)
    text="loom 1;\nformula saved;\ninput document:object;\nlet data=file.encode_resp2_value@1.0.0(document=$inputs.document);\noutput data=$steps.data;\n"
    resp=b"*3\r\n+OK\r\n$2\r\n\0\xff\r\n*-1\r\n"
    check(text,dict(document=dict(value=dict(array=[dict(simple_base64=b64(b"OK")),dict(bulk=b64(b"\0\xff")),dict(array=None)]))),dict(data=b64(resp)))
    check(text,dict(document=dict(value=dict(simple_base64=b64(b"bad\n")))),reject=True)
    text="loom 1;\nformula saved;\ninput fields:records;\nlet data=file.encode_sqlite_record_payload@1.0.0(fields=$inputs.fields);\noutput data=$steps.data;\n"
    fields=[dict(serial=3,kind="integer",value=-2),dict(serial=7,kind="real",value=dict(bits_hex="bfe0000000000000",numerator="-1",denominator="2")),dict(serial=15,kind="text",value="x")]
    sqlite=bytes([4,3,7,15])+bytes.fromhex("fffffe")+struct.pack(">d",-0.5)+b"x"
    check(text,dict(fields=fields),dict(data=b64(sqlite)))
    check(text,dict(fields=[dict(serial=1,kind="integer",value=128)]),reject=True)
    pg=b"PGCOPY\n\xff\r\n\0"+bytes(8)+struct.pack(">hi",2,2)+b"\0\xff"+struct.pack(">i",-1)+struct.pack(">hii",2,0,1)+b"z"+struct.pack(">h",-1)
    rows=[[b64(b"\0\xff"),None],["",b64(b"z")]]
    check((here/"copy.loom").read_text(),dict(rows=rows,columns=2),dict(data=b64(pg),decoded=dict(columns=2,rows=rows)))
    check((here/"copy.loom").read_text(),dict(rows=[[""]],columns=2),reject=True)
    text="loom 1;\nformula saved;\ninput data:string;\ninput columns:int64;\nlet v=file.decode_postgresql_copy_binary@1.0.0(data=$inputs.data,columns=$inputs.columns);\noutput result=$steps.v;\n"
    check(text,dict(data=b64(pg),columns=2),dict(result=dict(columns=2,rows=rows)))
    check(text,dict(data=b64(pg+b"x"),columns=2),reject=True)
print("PASS 6 exact (one two-atom COPY roundtrip) and 6 refusals both DSL forms")
