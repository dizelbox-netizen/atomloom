"""Independent synthetic supplied-container oracle; no payload decoding except ASCII85."""
import base64,hashlib,json,struct,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
b64=lambda b:base64.b64encode(b).decode()
with tempfile.TemporaryDirectory(prefix="container-audit-proof-") as d:
    d=Path(d)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(text,inputs,want=None,reject=False):
        p=d/"flow.loom";p.write_text(text,encoding="utf8")
        j=d/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=d/"input.json";i.write_text(json.dumps(inputs),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
        else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
    def atom(name,raw,want=None,reject=False,text=False):
        port="text" if text else "data"
        check(f"loom 1;\nformula saved;\ninput {port}: string;\nlet v = {name}@1.0.0({port}=$inputs.{port});\noutput value=$steps.v;\n",{port:raw if text else b64(raw)},{"value":want},reject)
    # Known minimal GIF, add one graphics-control record (delay 7, disposal 2).
    gif=bytes.fromhex("47494638396101000100800000000000ffffff2c00000000010001000002024401003b")
    gif=gif[:19]+bytes.fromhex("21f9040807000000")+gif[19:]
    atom("image.inspect_gif_frames",gif,dict(version="89a",width=1,height=1,frames=[dict(ordinal=0,left=0,top=0,width=1,height=1,delay_centiseconds=7,disposal=2,transparent_index=None,interlaced=False,compressed_bytes=2)]))
    atom("image.inspect_gif_frames",gif+b"\0",reject=True)
    ico=struct.pack("<HHHBBBBHHII",0,1,1,0,0,0,0,1,32,8,22)+b"\x89PNG\r\n\x1a\n"
    atom("image.inspect_ico_directory",ico,[dict(ordinal=0,width=256,height=256,colors=0,planes=1,bits_per_pixel=32,offset=22,bytes=8,kind="png")])
    atom("image.inspect_ico_directory",ico[:-1],reject=True)
    # Polynomial long division independent of production's bitwise update.
    ogg=bytearray(struct.pack("<4sBBQIIIB",b"OggS",0,6,2**64-1,17,0,0,1)+b"\x03abc")
    dividend=int.from_bytes(ogg,"big")<<32;poly=0x104c11db7
    while dividend.bit_length()>32:dividend^=poly<<(dividend.bit_length()-33)
    struct.pack_into("<I",ogg,22,dividend)
    atom("file.inspect_ogg_pages",ogg,[dict(ordinal=0,offset=0,serial=17,sequence=0,granule_le_hex="ff"*8,continued=False,bos=True,eos=True,segments=1,payload_bytes=3,crc32=dividend)])
    ogg[-1]^=1;atom("file.inspect_ogg_pages",ogg,reject=True)
    pcap=struct.pack(">IHHIIII",0xa1b23c4d,2,4,0,0,20,1)+struct.pack(">IIII",2**32-1,999999999,3,4)+b"abc"
    check((here/"pcap.loom").read_text(),{"data":b64(pcap)},dict(report=dict(resolution="nanoseconds",snaplen=20,link_type=1,records=[dict(ordinal=0,seconds=2**32-1,fraction=999999999,captured_bytes=3,original_bytes=4)])))
    check((here/"pcap.loom").read_text(),{"data":b64(pcap[:-1])},reject=True)
    raw=b"\0"*4+b"\xff\x00abc"
    enc=base64.a85encode(raw,adobe=True).decode()
    atom("encoding.ascii85_decode_bytes",enc,b64(raw),text=True)
    atom("encoding.ascii85_decode_bytes","<~uuuuu~>",reject=True,text=True)
    def member(name,mode,raw):
        n=name.encode()+b"\0";header=("070701"+"".join(f"{v:08x}" for v in (0,mode,0,0,1,0,len(raw),0,0,0,0,len(n),0))).encode()+n
        return header+b"\0"*((-len(header))%4)+raw+b"\0"*((-len(raw))%4)
    cpio=member("z",0o100644,b"xyz")+member("a",0o100644,b"abc")+member("TRAILER!!!",0,b"")
    manifest=[dict(path=k,kind="file",bytes=3,sha256=hashlib.sha256(v).hexdigest()) for k,v in [("a",b"abc"),("z",b"xyz")]]
    check((here/"cpio.loom").read_text(),{"data":b64(cpio)},dict(manifest=manifest,count=2))
    check((here/"cpio.loom").read_text(),{"data":b64(cpio+b"x")},reject=True)
print("PASS 6 exact and 6 refusals, both DSL forms")
