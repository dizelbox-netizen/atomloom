"""Independent stdlib and integer-radix oracle for strict byte codecs."""
import base64,hashlib,json,random,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
b64=lambda b:base64.b64encode(b).decode()
alphabet="123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"
def b58(raw):
    n=int.from_bytes(raw,"big")
    digits=[]
    while n:
        n,r=divmod(n,58)
        digits.append(alphabet[r])
    return "1"*(len(raw)-len(raw.lstrip(b"\0")))+"".join(reversed(digits))
with tempfile.TemporaryDirectory(prefix="radix-audit-proof-") as tmp:
    root=Path(tmp)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=20)
    def check(text,inputs,want=None,reject=False):
        p=root/"flow.loom";p.write_text(text,encoding="utf8")
        j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=root/"input.json";i.write_text(json.dumps(inputs),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
        else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
    def atom(name,port,raw,want=None,reject=False):
        check(f"loom 1;\nformula saved;\ninput {port}:string;\nlet v={name}@1.0.0({port}=$inputs.{port});\noutput value=$steps.v;\n",{port:raw},{"value":want},reject)
    rng=random.Random(12341)
    raw_cases=[b"",b"\0",b"\0\0\x01",bytes(range(256)),b"\xff"*31]+[rng.randbytes(i) for i in (1,2,3,5,7,16,33,128)]
    for raw in raw_cases:
        check((here/"base32.loom").read_text(),dict(data=b64(raw)),dict(encoded=base64.b32encode(raw).decode(),restored=b64(raw)))
        check((here/"base58.loom").read_text(),dict(data=b64(raw)),dict(encoded=b58(raw),restored=b64(raw)))
    raw=bytes(v for v in range(256) if v not in (0x81,0x8d,0x8f,0x90,0x9d));decoded=raw.decode("cp1252")
    atom("encoding.windows1252_decode","data",b64(raw),decoded)
    atom("encoding.windows1252_encode","text",decoded,b64(decoded.encode("cp1252")))
    for s in ("mzxw6===","MZXW7===","MZXW6","MZXW6===\n"):
        atom("encoding.base32_decode_bytes","text",s,reject=True)
    atom("encoding.base32_encode_bytes","data","AA==\n",reject=True)
    for s in ("0","O","I","l","1 ","1"*4097):
        atom("encoding.base58btc_decode_bytes","text",s,reject=True)
    atom("encoding.base58btc_encode_bytes","data","AA=",reject=True)
    for v in (0x81,0x8d,0x8f,0x90,0x9d):
        atom("encoding.windows1252_decode","data",b64(bytes([v])),reject=True)
    atom("encoding.windows1252_encode","text","😀",reject=True)
print("PASS 28 exact (26 two-step round-trips) and 18 refusals both DSL forms")
