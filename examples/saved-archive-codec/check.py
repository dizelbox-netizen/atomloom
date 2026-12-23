"""Independent synthetic ar/PSD bytes and LZ4 literal/match oracle."""
import base64,hashlib,json,struct,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="archive-codec-proof-") as tmp:
    root=Path(tmp)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(loom,inputs,want=None,reject=False):
        p=root/"flow.loom";p.write_text(loom,encoding="utf8")
        j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=root/"input.json";i.write_text(json.dumps(inputs),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr;return None
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a.stdout,a.stderr,b.stderr)
        result=json.loads(a.stdout)
        if want is not None:assert result==want,(result,want)
        return result
    def atom(name,port,typ,value,want=None,reject=False):
        return check(f"loom 1;\nformula saved;\ninput {port}:{typ};\nlet v={name}@1.0.0({port}=$inputs.{port});\noutput value=$steps.v;\n",{port:value},None if want is None else {"value":want},reject)
    def b64(b):return base64.b64encode(b).decode()
    items=[("x",0,1,2,0o644,b"\0\xff"),("x",123,0,0,0o600,b"A")]
    ar=b"!<arch>\n";rows=[]
    for name,mtime,uid,gid,mode,data in items:
        ar+=f"{name+'/':<16}{mtime:<12}{uid:<6}{gid:<6}{mode:<8o}{len(data):<10}`\n".encode()+data+(b"\n" if len(data)%2 else b"")
        rows.append(dict(name=name,mtime=mtime,uid=uid,gid=gid,mode=mode,data_base64=b64(data)))
    check((here/"ar.loom").read_text(),dict(bytes_base64=b64(ar)),dict(records=rows,bytes_base64=b64(ar)))
    atom("archive.decode_ar_members","bytes_base64","string",b64(ar[:-1]),reject=True)
    atom("archive.encode_ar_members","records","records",[{**rows[0],"name":"../x"}],reject=True)
    for ch in [1,3]:
        w,h=2,2;samples=bytes(range(w*h*ch));planar=b"".join(samples[c::ch] for c in range(ch))
        psd=struct.pack(">4sH6sHIIHHIIIH",b"8BPS",1,bytes(6),ch,h,w,8,ch,0,0,0,0)+planar
        im=dict(width=w,height=h,channels=ch,samples_base64=b64(samples))
        atom("image.decode_psd_raw_samples","bytes_base64","string",b64(psd),im)
        atom("image.encode_psd_raw_samples","image","object",im,b64(psd))
        atom("image.decode_psd_raw_samples","bytes_base64","string",b64(psd[:-1]),reject=True)
        atom("image.encode_psd_raw_samples","image","object",{**im,"samples_base64":""},reject=True)
    raw=b"A"*20;compressed=b"\x1aA\x01\0\x50AAAAA"
    check((here/"lz4.loom").read_text(),dict(bytes_base64=b64(compressed),expected_size=len(raw)),dict(raw_base64=b64(raw),bytes_base64=b64(compressed)))
    def independent_decode(b):
        at=0;out=bytearray()
        def length(n):
            nonlocal at
            if n==15:
                while True:
                    v=b[at];at+=1;n+=v
                    if v!=255:break
            return n
        while at<len(b):
            t=b[at];at+=1;n=length(t>>4);out+=b[at:at+n];at+=n
            if at==len(b):break
            off=int.from_bytes(b[at:at+2],"little");at+=2;n=length(t&15)+4
            for _ in range(n):out.append(out[-off])
        return bytes(out)
    for raw in [b"",bytes(range(256)),b"ABCD"*10000+b"final"]:
        encoded=atom("encoding.lz4_block_encode_bytes","bytes_base64","string",b64(raw))
        compressed=base64.b64decode(encoded["value"]);assert independent_decode(compressed)==raw
        check("loom 1;\nformula saved;\ninput bytes_base64:string;\ninput expected_size:int64;\nlet v=encoding.lz4_block_decode_bytes@1.0.0(bytes_base64=$inputs.bytes_base64,expected_size=$inputs.expected_size);\noutput value=$steps.v;\n",dict(bytes_base64=b64(compressed),expected_size=len(raw)),dict(value=b64(raw)))
    check((here/"lz4.loom").read_text(),dict(bytes_base64=b64(b"\0\0\0"),expected_size=4),reject=True)
    atom("encoding.lz4_block_encode_bytes","bytes_base64","string","AA=",reject=True)
print("PASS fourteen exact byte/independent codec outcomes and eight full refusals both DSL")
