"""Independent synthetic binary record fixtures; never connect to a service."""
import base64,hashlib,json,struct,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
b64=lambda b:base64.b64encode(b).decode()
with tempfile.TemporaryDirectory(prefix="record-audit-proof-") as tmp:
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
        check(f"loom 1;\nformula saved;\ninput data:string;\nlet v={name}@1.0.0(data=$inputs.data);\noutput result=$steps.v;\n",dict(data=b64(raw)),dict(result=want),reject)
    def bson(body):return struct.pack("<I",len(body)+5)+body+b"\0"
    nested=bson(b"\x10"+b"0\0"+struct.pack("<i",-1)+b"\x0a1\0")
    raw=bson(b"\x12n\0"+struct.pack("<q",2**63-1)+b"\x04a\0"+nested)
    doc=dict(document=[dict(key="n",value=dict(int64=2**63-1)),dict(key="a",value=[dict(int32=-1),None])])
    check((here/"bson.loom").read_text(),dict(document=doc),dict(data=b64(raw),restored=doc))
    check((here/"bson.loom").read_text(),dict(document=dict(document=[dict(key="x",value=1)])),reject=True)
    atom("file.decode_bson_document",raw,doc)
    atom("file.decode_bson_document",raw+b"x",reject=True)
    def schema_atom(name,raw,schema,want=None,reject=False):
        check(f"loom 1;\nformula saved;\ninput data:string;\ninput schema:records;\nlet v={name}@1.0.0(data=$inputs.data,schema=$inputs.schema);\noutput result=$steps.v;\n",dict(data=b64(raw),schema=schema),dict(result=want),reject)
    xdr=struct.pack(">qI", -2**63,3)+b"abc\0"+struct.pack(">I",1)
    schema=[dict(field="n",kind="int64"),dict(field="b",kind="bytes"),dict(field="ok",kind="bool")]
    schema_atom("file.decode_xdr_record",xdr,schema,dict(n=-2**63,b=b64(b"abc"),ok=True))
    schema_atom("file.decode_xdr_record",xdr[:-1]+b"\2",schema,reject=True)
    def zig(n):
        v=(n<<1)^(n>>63);out=bytearray()
        while v>=128:out.append((v&127)|128);v>>=7
        out.append(v);return bytes(out)
    raw=zig(2**63-1)+zig(3)+b"abc"+b"\0"
    schema=[dict(field="n",kind="long"),dict(field="s",kind="string"),dict(field="ok",kind="bool"),dict(field="missing",kind="null")]
    schema_atom("file.decode_avro_primitive_record",raw,schema,dict(n=2**63-1,s="abc",ok=False,missing=None))
    schema_atom("file.decode_avro_primitive_record",raw+b"\0",schema,reject=True)
    sqlite=bytes([4,3,7,15])+bytes.fromhex("fffffe")+struct.pack(">d",-0.5)+b"x"
    atom("file.decode_sqlite_record_payload",sqlite,dict(fields=[dict(serial=3,kind="integer",value=-2),dict(serial=7,kind="real",value=dict(bits_hex="bfe0000000000000",numerator="-1",denominator="2")),dict(serial=15,kind="text",value="x")]))
    atom("file.decode_sqlite_record_payload",sqlite[:-1],reject=True)
    resp=b"*3\r\n+OK\r\n-ERR\r\n*-1\r\n"
    check((here/"resp.loom").read_text(),dict(data=b64(resp)),dict(message=dict(value=dict(array=[dict(simple_base64=b64(b"OK")),dict(error_base64=b64(b"ERR")),dict(array=None)]))))
    check((here/"resp.loom").read_text(),dict(data=b64(resp[:-1])),reject=True)
print("PASS 6 exact (one two-atom BSON round-trip) and 6 refusals both DSL forms")
