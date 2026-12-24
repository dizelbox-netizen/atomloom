"""Independent Python struct/BER oracle. No network or media execution."""
import base64,hashlib,json,struct,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
def b64(b):return base64.b64encode(b).decode()
def riff(kind,chunks):
    body=kind.encode("ascii")+b"".join(struct.pack("<4sI",i.encode("ascii"),len(p))+p+b"\0"*(len(p)%2) for i,p in chunks)
    return struct.pack("<4sI",b"RIFF",len(body))+body
def ber(n):
    if n<128:return bytes([n])
    v=n.to_bytes((n.bit_length()+7)//8,"big")
    return bytes([128+len(v)])+v
def klv(v):return b"".join(bytes.fromhex(k)+ber(len(p))+p for k,p in v)
def frames(v):return b"".join(struct.pack(">H",len(p))+p for p in v)
def rows(v):return [dict(data_base64=b64(p)) for p in v]
def kr(v):return [dict(key_hex=k,data_base64=b64(p)) for k,p in v]
def rr(kind,v):return dict(form_type=kind,chunks=[dict(id=i,data_base64=b64(p)) for i,p in v])
assert riff("TEST",[("JUNK",b"abc")]).hex()=="5249464610000000544553544a554e4b0300000061626300"
key="060e2b34010101010d01020101010000"
key2="060e2b34010101010d01020101020000"
assert klv([(key,b"abc")]).hex()==key+"03616263"
rtp=bytes.fromhex("800000010000000000000001")
assert frames([b"",rtp]).hex()=="0000000c800000010000000000000001"
exact=refusals=0
with tempfile.TemporaryDirectory(prefix="saved45-proof-") as tmp:
    p=Path(tmp);root=p/"flow.loom";portable=p/"flow.json";inp=p/"input.json"
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=20,stdin=subprocess.DEVNULL)
    def check(loom,inputs,want=None,reject=False):
        global exact,refusals
        root.write_text(loom);c=call("compile-text",root);assert c.returncode==0 and not c.stderr,c.stderr;portable.write_bytes(c.stdout)
        inp.write_text(json.dumps(inputs));a,b=call("run-text",root,"--input",inp),call("run",portable,"--input",inp)
        if reject:
            assert a.returncode==b.returncode==1 and not a.stdout and not b.stdout and a.stderr==b.stderr,(a,b);refusals+=1
        else:
            assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a,b,want);exact+=1
    def reader(name):return f"loom 1; formula saved; input data:string; let v=file.decode_{name}@1.0.0(data=$inputs.data); output value=$steps.v;"
    rif=(here/"riff.loom").read_text()
    for kind,v in [("TEST",[]),("TEST",[("JUNK",b"abc"),("LIST",b"\0\xff"),("JUNK",b"")]),("AVI ",[("idx1",bytes(range(256)))]),("TEST",[("JUNK",b"x"*(262144-20))])]:
        o=rr(kind,v);check(rif,dict(document=o),dict(document=o,data=b64(riff(kind,v))))
    data=riff("TEST",[("JUNK",b"abc")]);read=reader("riff_form_chunks")
    for bad in [data[:-1],data+b"\0",data[:-1]+b"\1",b"RIFX"+data[4:],data[:12]+b"\0UNK"+data[16:],data[:16]+struct.pack("<I",0xffffffff)+data[20:],riff("TEST",[("JUNK",b"x"*(262144-19))])]:
        check(read,dict(data=b64(bad)),reject=True)
    for bad in [dict(form_type="BAD",chunks=[]),rr("TEST",[("JUNK",b"x"*(262144-19))]),dict(form_type="TEST",chunks=[],extra=0)]:
        check(rif,dict(document=bad),reject=True)
    k=(here/"smpte.loom").read_text()
    for v in [[],[(key,b"")],[(key,bytes(127)),(key2,bytes(128)),(key,b"")],[(key,bytes(255)),(key,bytes(256)),(key2,bytes(65536))],[(key,bytes(262144-20))]]:
        o=kr(v);check(k,dict(triplets=o),dict(triplets=o,data=b64(klv(v))))
    raw=bytes.fromhex(key);read=reader("smpte_klv_triplets")
    for bad in [raw,raw+b"\x80",raw+b"\x81\x7f"+bytes(127),raw+b"\x82\0\x80"+bytes(128),raw+b"\x85"+bytes(5),raw+b"\x03ab",b"\x01"+raw[1:]+b"\0",raw+ber(262145),klv([(key,b"")]*4097)]:
        check(read,dict(data=b64(bad)),reject=True)
    for bad in [[dict(key_hex=key.upper(),data_base64="")],kr([("00"*16,b"")]),kr([(key,bytes(262144-19))]),[dict(key_hex=key,data_base64="AB==")]]:
        check(k,dict(triplets=bad),reject=True)
    f=(here/"rfc4571.loom").read_text()
    for v in [[],[b""],[b"",rtp,b"",rtp],[bytes(65535),bytes(65534)], [bytes(65534)]*4]:
        o=rows(v);check(f,dict(frames=o),dict(frames=o,data=b64(frames(v))))
    read=reader("rfc4571_frames")
    for bad in [b"\0",b"\0\x02x",b"\xff\xff"+bytes(65534),b"\0\0"*4097]:
        check(read,dict(data=b64(bad)),reject=True)
    for bad in [rows([bytes(65536)]),rows([bytes(65535)]*4),rows([b""]*4097),[dict(data_base64="AA",extra=0)]]:
        check(f,dict(frames=bad),reject=True)
print(f"PASS {exact} exact roundtrip vectors and {refusals} whole refusals across six codecs, both DSL")
