"""Independent synthetic format checksum, bit and exact sample fixtures."""
import base64,hashlib,json,struct,subprocess,sys,tempfile
from fractions import Fraction
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
b64=lambda b:base64.b64encode(b).decode()
with tempfile.TemporaryDirectory(prefix="formats-audit-proof-") as tmp:
    root=Path(tmp)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(text,inputs,want=None,reject=False):
        p=root/"flow.loom";p.write_text(text,encoding="utf8")
        j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=root/"input.json";i.write_text(json.dumps(inputs),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
        else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
    def atom(name,raw,want=None,reject=False,text=False):
        port="text" if text else "data"
        check(f"loom 1;\nformula saved;\ninput {port}:string;\nlet result={name}@1.0.0({port}=$inputs.{port});\noutput value=$steps.result;\n",{port:raw if text else b64(raw)},{"value":want},reject)
    def ihex(addr,kind,payload):
        r=bytes([len(payload)])+struct.pack(">H",addr)+bytes([kind])+payload
        return ":"+(r+bytes([-sum(r)&255])).hex().upper()
    hx="\n".join([ihex(0,4,b"\xff\xff"),ihex(65534,0,b"\x00\xff"),ihex(0,5,b"\xff\xff\xff\xfe"),ihex(0,1,b"")])
    expected=[dict(address=2**32-2,bytes=2,data_base64="AP8=")]
    atom("file.decode_intel_hex_segments",hx,dict(segments=expected,entry=dict(kind="linear",address=2**32-2)),text=True)
    atom("file.decode_intel_hex_segments",hx[:-1]+"0",reject=True,text=True)
    def srec(kind,width,addr,payload):
        r=bytes([width+len(payload)+1])+addr.to_bytes(width,"big")+payload
        return "S"+kind+(r+bytes([255-(sum(r)&255)])).hex().upper()
    sr="\n".join([srec("3",4,2**32-2,b"\x00\xff"),srec("5",2,1,b""),srec("7",4,2**32-2,b"")])
    atom("file.decode_motorola_srec_segments",sr,dict(segments=expected,entry_address=2**32-2),text=True)
    atom("file.decode_motorola_srec_segments",sr+"\n"+srec("7",4,0,b""),reject=True,text=True)
    body="GNGGA,opaque,,1";xor=0
    for c in body.encode():xor^=c
    nmea=f"${body}*{xor:02X}"
    check((here/"nmea.loom").read_text(),dict(text=nmea),dict(sentences=[dict(ordinal=0,talker="GN",sentence="GGA",fields=["opaque","","1"])]))
    check((here/"nmea.loom").read_text(),dict(text=nmea+"x"),reject=True)
    bits=[1,0,1,0,1,0,1,0,1]
    pbm=b"P4\n# saved\n9 1\n"+bytes([0xaa,0xff])
    atom("image.decode_pbm_bitmap",pbm,dict(width=9,height=1,bits=bits))
    atom("image.decode_pbm_bitmap",pbm[:-1],reject=True)
    vals=[-0.0,0.25,-1.5];pfm=b"PF\n1 1\n2.0\n"+struct.pack(">fff",*vals)
    samples=[]
    for v in vals:
        x=Fraction(v)*2;samples.append(dict(bits_hex=struct.pack(">f",v).hex(),numerator=str(x.numerator),denominator=str(x.denominator)))
    check((here/"pfm.loom").read_text(),dict(data=b64(pfm)),dict(result=dict(width=1,height=1,channels=3,endian="big",scale=dict(numerator="2",denominator="1"),samples=samples)))
    check((here/"pfm.loom").read_text(),dict(data=b64(pfm[:-1])),reject=True)
    au=b".snd"+struct.pack(">IIIII",28,8,3,16000,2)+b"note"+struct.pack(">hhhh",-32768,32767,-1,0)
    atom("file.decode_au_pcm16_samples",au,dict(rate_hz=16000,channels=2,frames=[[-32768,32767],[-1,0]]))
    atom("file.decode_au_pcm16_samples",au+b"x",reject=True)
print("PASS 6 exact and 6 refusals both DSL forms")
