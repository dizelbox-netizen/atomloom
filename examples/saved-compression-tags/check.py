"""Independent raw Snappy and PackBits decoder oracles and ID3v1 byte fixtures."""
import base64,hashlib,json,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="compression-tags-proof-") as tmp:
    root=Path(tmp)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(loom,inputs,want=None,reject=False):
        p=root/"flow.loom";p.write_text(loom,encoding="utf8")
        j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=root/"input.json";i.write_text(json.dumps(inputs,ensure_ascii=False),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr;return None
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a.stdout,a.stderr,b.stderr)
        result=json.loads(a.stdout)
        if want is not None:assert result==want,(result,want)
        return result
    def atom(name,port,typ,value,want=None,reject=False):
        return check(f"loom 1;\nformula saved;\ninput {port}:{typ};\nlet v={name}@1.0.0({port}=$inputs.{port});\noutput value=$steps.v;\n",{port:value},None if want is None else {"value":want},reject)
    def b64(b):return base64.b64encode(b).decode()
    def uncompress_snappy(b):
        pos=0;size=0;shift=0
        while True:
            x=b[pos];pos+=1;size|=(x&127)<<shift;shift+=7
            if x<128:break
        out=bytearray()
        while pos<len(b):
            t=b[pos];pos+=1;k=t&3
            if not k:
                n=t>>2
                if n>=60:
                    w=n-59;n=int.from_bytes(b[pos:pos+w],"little");pos+=w
                n+=1;out+=b[pos:pos+n];pos+=n;continue
            if k==1:n=4+((t>>2)&7);off=((t&224)<<3)|b[pos];pos+=1
            else:
                n=1+(t>>2);w=2 if k==2 else 4;off=int.from_bytes(b[pos:pos+w],"little");pos+=w
            for _ in range(n):out.append(out[-off])
        assert len(out)==size
        return bytes(out)
    raw=b"A"*20;compressed=b"\x14\x00A\x4a\x01\x00"
    atom("encoding.snappy_block_encode_bytes","bytes_base64","string",b64(raw),b64(compressed))
    atom("encoding.snappy_block_decode_bytes","bytes_base64","string",b64(compressed),b64(raw))
    # Independent raw block including COPY_1 and COPY_4 forms.
    fixture=b"\x0c\x0cABCD\x01\x04\x0f\x04\0\0\0"
    assert uncompress_snappy(fixture)==b"ABCD"*3
    atom("encoding.snappy_block_decode_bytes","bytes_base64","string",b64(fixture),b64(b"ABCD"*3))
    for raw in [b"",bytes(range(256)),b"ABCD"*5000+b"suffix"]:
        result=atom("encoding.snappy_block_encode_bytes","bytes_base64","string",b64(raw))
        encoded=base64.b64decode(result["value"]);assert uncompress_snappy(encoded)==raw
        atom("encoding.snappy_block_decode_bytes","bytes_base64","string",b64(encoded),b64(raw))
    atom("encoding.snappy_block_decode_bytes","bytes_base64","string",b64(b"\x04\x02\0\0"),reject=True)
    atom("encoding.snappy_block_encode_bytes","bytes_base64","string","AA=",reject=True)
    raw=b"A"*128+b"BC"+b"D"*3
    packed=bytes([129,65,1,66,67,254,68])
    check((here/"packbits.loom").read_text(),dict(bytes_base64=b64(packed),expected_size=len(raw)),dict(raw_base64=b64(raw),bytes_base64=b64(packed)))
    check((here/"packbits.loom").read_text(),dict(bytes_base64=b64(packed[:-1]),expected_size=len(raw)),reject=True)
    atom("encoding.packbits_encode_bytes","bytes_base64","string","AA=",reject=True)
    for track in [None,7]:
        tag=dict(title="Café",artist="Artist",album="",year="2026",comment="Comment",track=track,genre=255)
        raw=b"TAG"+b"".join(tag[k].encode("latin1").ljust(30,b"\0") for k in ["title","artist","album"])+tag["year"].encode()
        raw+=tag["comment"].encode().ljust(30 if track is None else 28,b"\0")+(b"" if track is None else bytes([0,track]))+bytes([255])
        check((here/"id3.loom").read_text(),dict(bytes_base64=b64(raw)),dict(tag=tag,bytes_base64=b64(raw)))
        atom("file.decode_id3v1_tag","bytes_base64","string",b64(raw[:-1]),reject=True)
        atom("file.encode_id3v1_tag","tag","object",{**tag,"title":"Ω"},reject=True)
print("PASS exact Snappy tags/independent decode, PackBits and two ID3 versions, eight full refusals both DSL")
