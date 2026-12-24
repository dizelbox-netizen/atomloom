"""Independent byte oracle for strict supplied ASCII/ASN.1 profiles."""
import base64,hashlib,json,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
def b64(data):return base64.b64encode(data).decode()
with tempfile.TemporaryDirectory(prefix="ascii-asn1-proof-") as tmp:
 root=Path(tmp)
 def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
 def check(loom,inputs,want=None,reject=False):
    p=root/"flow.loom";p.write_text(loom,encoding="utf8")
    j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
    i=root/"input.json";i.write_text(json.dumps(inputs,ensure_ascii=False),encoding="utf8")
    a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
    if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
    else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
 z=(here/"z85.loom").read_text()
 for raw,expected in [(bytes.fromhex("864fd26fb559f75b"),"HelloWorld"),(bytes(4),"00000"),(b"","")]:
    check(z,dict(data=b64(raw)),dict(data=b64(raw),text=expected))
 check(z,dict(data=b64(b"x")),reject=True)
 check("loom 1; formula saved; input text:string; let value=encoding.z85_decode_bytes@1.0.0(text=$inputs.text); output value=$steps.value;",dict(text="#####"),reject=True)
 p=(here/"netpbm.loom").read_text()
 img=dict(width=2,height=1,channels=3,max_sample=65535,samples=[0,1,65535,255,0,1234])
 raw=b"P3\n2 1\n65535\n0 1 65535\n255 0 1234\n"
 check(p,dict(image=img),dict(data=b64(raw),image=img))
 check(p,dict(image={**img,"samples":[0,1,65536,255,0,1234]}),reject=True)
 read="loom 1; formula saved; input data:string; let value=image.decode_netpbm_ascii_samples@1.0.0(data=$inputs.data); output value=$steps.value;"
 gray=dict(width=2,height=1,channels=1,max_sample=9,samples=[0,9])
 check(read,dict(data=b64(b"P2 # comment\r\n2 1\n9\n0 9\n")),dict(value=gray))
 check(read,dict(data=b64(b"P2\n1 1\n9\n0 9\n")),reject=True)
 tlv=(here/"asn1.loom").read_text()
 payload=bytes(range(128))
 rows=[dict(**{"class":2},constructed=True,tag=128,data_base64=b64(payload)),dict(**{"class":0},constructed=False,tag=4,data_base64="")]
 raw=bytes.fromhex("bf81008180")+payload+bytes.fromhex("0400")
 check(tlv,dict(records=rows),dict(data=b64(raw),records=rows))
 check(tlv,dict(records=[]),dict(data="",records=[]))
 check(tlv,dict(records=rows+[dict(**{"class":0},constructed=False,tag=0,data_base64="")]),reject=True)
 read="loom 1; formula saved; input data:string; let rows=file.decode_asn1_definite_tlv_records@1.0.0(data=$inputs.data); output records=$steps.rows;"
 for bad in [bytes.fromhex("0480"),bytes.fromhex("04810100"),bytes.fromhex("9f801f00"),bytes.fromhex("0402ff")]:
    check(read,dict(data=b64(bad)),reject=True)
print("PASS seven exact and nine full refusals both DSL across six supplied codec operations")
