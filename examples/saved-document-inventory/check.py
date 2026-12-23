"""Independent stock CLI oracle on synthetic supplied bytes; no document execution."""
import base64
import hashlib
import json
from pathlib import Path
import struct
import subprocess
import sys
import tempfile

cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
b64=lambda b:base64.b64encode(b).decode()
sha=lambda b:hashlib.sha256(b).hexdigest()
def ar_member(name,content):
    header=f"{name+'/':16}{0:<12}{0:<6}{0:<6}{'100644':8}{len(content):<10}`\n".encode('ascii')
    assert len(header)==60
    return header+content+(b"\n" if len(content)%2 else b"")
def dbf():
    h=bytearray(65)
    struct.pack_into("<B3xIHH",h,0,3,1,65,4)
    h[32:35]=b"ABC";h[43]=ord("C");h[48]=3;h[64]=13
    return bytes(h)+b" xyz\x1a"
with tempfile.TemporaryDirectory(prefix="saved-document-proof-") as d:
    d=Path(d)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(text,inputs,want=None,reject=False):
        p=d/"flow.loom";p.write_text(text,encoding="utf8")
        j=d/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=d/"input.json";i.write_text(json.dumps(inputs,separators=(",",":")),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
        else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stderr,b.stderr)
    def atom(name,port,kind,inputs,want=None,reject=False):
        check(f"loom 1;\nformula supplied;\ninput {port}: {kind};\nlet v = {name}@1.0.0({port}=$inputs.{port});\noutput value=$steps.v;\n",inputs,{"value":want},reject)
    parts=[("alpha",b"x"),("beta",b"x"),("other",b"zz")]
    raw=b"!<arch>\n"+b"".join(ar_member(*p) for p in parts)
    manifest=[dict(path=p,kind="file",bytes=len(b),sha256=sha(b)) for p,b in parts]
    check((here/"archive.loom").read_text(),{"data":b64(raw)},dict(manifest=manifest,duplicates=[dict(bytes=1,sha256=sha(b"x"),paths=["alpha","beta"],count=2)]))
    check((here/"archive.loom").read_text(),{"data":b64(raw[:-1])},reject=True)
    atom("encoding.utf32_decode","data","string",{"data":b64("\ufeff🚀\0A".encode("utf-32-be"))},"🚀\0A")
    atom("encoding.utf32_decode","data","string",{"data":b64(b"\x00\x00\xfe\xff\x00\x00\xd8\x00")},reject=True)
    raw=b"\xef\xbb\xbf\x00\r\n\r\n\r\xff"
    atom("encoding.inspect_text_bytes","data","string",{"data":b64(raw)},dict(bytes=len(raw),bom="utf8",valid_utf8=False,nul_bytes=1,crlf=2,cr=1,lf=0))
    atom("encoding.inspect_text_bytes","data","string",{"data":"AA==\n"},reject=True)
    atom("worksheet.inspect_dbf_schema","data","string",{"data":b64(dbf())},dict(record_count=1,header_bytes=65,record_bytes=4,fields=[dict(name="ABC",type="C",width=3,decimals=0,offset=1)]))
    atom("worksheet.inspect_dbf_schema","data","string",{"data":b64(dbf()[:-3])},reject=True)
    sylk='ID;P\nC;X1;Y1;K9223372036854775807\nC;X2;Y1;K"literal;""quote"\nC;X3;Y1;KFALSE\nE\n'
    check((here/"sylk.loom").read_text(),{"text":sylk},dict(cells=[dict(row=1,column=1,value=2**63-1),dict(row=1,column=2,value='literal;"quote'),dict(row=1,column=3,value=False)],count=3))
    check((here/"sylk.loom").read_text(),{"text":sylk.replace("KFALSE","KFALSE;E1+1")},reject=True)
print("PASS 5 exact and 5 refusals, both stock DSL forms")
