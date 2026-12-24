"""Independent byte-level profiles, exact outputs in both DSL via pinned CLI."""
import hashlib,json,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
digest=hashlib.sha256(b"synthetic").hexdigest()
raw=['{"amount":9223372036854775807,"amount":1}',"42","[\ntrue,false\n]",'"Ω"']
cases=[
("json-sequence","rfc7464_json_sequence",[dict(json=x) for x in raw],b"".join(bytes([30])+x.encode()+b"\n" for x in raw),"\x1e{}\n\x1e[",dict(json="NaN")),
("sha256sum","sha256sum_manifest",[dict(sha256=digest,binary=True,filename="Ω file"),dict(sha256=digest,binary=False,filename=" second")],f"{digest} *Ω file\n{digest}   second\n".encode(),f"{digest}  bad\\file\n",dict(sha256=digest,binary=True,filename="bad\nname")),
("properties","java_properties_literal",[dict(key="a.b",value="Ω=x "),dict(key="empty",value="")],"a.b=Ω=x \nempty=\n".encode(),"a=x\na=y\n",dict(key="x",value=" leading"))]
with tempfile.TemporaryDirectory(prefix="saved-line-proof-") as tmp:
 root=Path(tmp)
 def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
 def check(loom,inputs,want=None,reject=False):
    p=root/"flow.loom";p.write_text(loom,encoding="utf8")
    j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
    i=root/"input.json";i.write_text(json.dumps(inputs,ensure_ascii=False),encoding="utf8")
    a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
    if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
    else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
 for name,profile,rows,encoded,bad_text,bad_row in cases:
    text=encoded.decode()
    loom=(here/(name+".loom")).read_text()
    check(loom,dict(records=rows),dict(text=text,records=rows))
    check(loom,dict(records=[]),dict(text="",records=[]))
    check(loom,dict(records=rows+[bad_row]),reject=True)
    read=f"loom 1; formula saved; input text:string; let rows=file.decode_{profile}@1.0.0(text=$inputs.text); output records=$steps.rows;"
    check(read,dict(text=text),dict(records=rows))
    check(read,dict(text=bad_text),reject=True)
    check(read,dict(text="x"*(256*1024+1)),reject=True)
print("PASS 9 exact and 9 full refusals across six transformations, both DSL")
