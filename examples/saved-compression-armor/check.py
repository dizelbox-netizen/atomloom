"""Independent zlib raw DEFLATE, LZW code-bit and CRC24 oracles, synthetic."""
import base64,hashlib,json,subprocess,sys,tempfile,zlib
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="compression-armor-proof-") as tmp:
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
    def b64(b):return base64.b64encode(b).decode()
    for data in [b"",bytes(range(256)),b"ABCD"*2000+b"end"]:
        raw=zlib.compress(data,wbits=-15)
        out=check((here/"deflate.loom").read_text(),dict(bytes_base64=b64(raw),expected_size=len(data)))
        assert out["raw_base64"]==b64(data)
        enc=base64.b64decode(out["bytes_base64"]);d=zlib.decompressobj(wbits=-15)
        assert d.decompress(enc)+d.flush()==data and d.eof and not d.unused_data
    check((here/"deflate.loom").read_text(),dict(bytes_base64=b64(raw+b"\0"),expected_size=len(data)),reject=True)
    check("loom 1; formula saved; input bytes_base64:string; let v=encoding.deflate_raw_encode_bytes@1.0.0(bytes_base64=$inputs.bytes_base64,level=10); output value=$steps.v;",dict(bytes_base64="QQ=="),reject=True)
    decode="loom 1; formula saved; input bytes_base64:string; input expected_size:int64; input bit_order:string; input literal_width:int64; let v=encoding.lzw_raw_decode_bytes@1.0.0(bytes_base64=$inputs.bytes_base64,expected_size=$inputs.expected_size,bit_order=$inputs.bit_order,literal_width=$inputs.literal_width); output value=$steps.v;"
    encode="loom 1; formula saved; input bytes_base64:string; input bit_order:string; input literal_width:int64; let v=encoding.lzw_raw_encode_bytes@1.0.0(bytes_base64=$inputs.bytes_base64,bit_order=$inputs.bit_order,literal_width=$inputs.literal_width); output value=$steps.v;"
    # Independently pack a clear, two literal codes, and end-of-information.
    for order in ["lsb","msb"]:
        codes=[256,65,66,257];bits=""
        if order=="msb":bits="".join(f"{c:09b}" for c in codes);bits+="0"*((-len(bits))%8);raw=bytes(int(bits[i:i+8],2) for i in range(0,len(bits),8))
        else:
            v=sum(c<<(9*i) for i,c in enumerate(codes));raw=v.to_bytes((9*len(codes)+7)//8,"little")
        opts=dict(bit_order=order,literal_width=8)
        check(decode,dict(bytes_base64=b64(raw),expected_size=2,**opts),dict(value=b64(b"AB")))
        check(encode,dict(bytes_base64=b64(b"AB"),**opts),dict(value=b64(raw)))
        check(decode,dict(bytes_base64=b64(raw+b"\0"),expected_size=2,**opts),reject=True)
        check(encode,dict(bytes_base64="QQ==",bit_order=order,literal_width=2),reject=True)
    def crc24(data):
        crc=0xb704ce
        for x in data:
            crc^=x<<16
            for _ in range(8):crc=((crc<<1)^ (0x1864cfb if crc&0x800000 else 0))&0xffffff
        return crc.to_bytes(3,"big")
    for label in ["PGP MESSAGE","PGP SIGNATURE","PGP PUBLIC KEY BLOCK"]:
        data=bytes(range(100));s=b64(data)
        headers=[dict(name="Version",value="fixture"),dict(name="Comment",value="opaque only")]
        text="-----BEGIN "+label+"-----\n"+"".join(h["name"]+": "+h["value"]+"\n" for h in headers)+"\n"+"\n".join(s[i:i+64] for i in range(0,len(s),64))+"\n="+b64(crc24(data))+"\n-----END "+label+"-----\n"
        doc=dict(label=label,headers=headers,body_base64=s)
        check((here/"armor.loom").read_text(),dict(text=text.replace("\n","\r\n")),dict(document=doc,text=text))
        damaged=text.replace("="+b64(crc24(data)),"=AAAA")
        check((here/"armor.loom").read_text(),dict(text=damaged),reject=True)
    print("PASS independent raw DEFLATE/LZW bits/CRC24 byte oracles and nine whole refusals both DSL")
