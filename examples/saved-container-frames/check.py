"""Independent struct framing and byte oracle, only synthetic opaque bytes."""
import base64,hashlib,json,struct,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="container-frame-proof-") as tmp:
    root=Path(tmp)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(loom,port,value,want=None,reject=False):
        p=root/"flow.loom";p.write_text(loom,encoding="utf8")
        j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=root/"input.json";i.write_text(json.dumps({port:value}),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
        else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
    def atom(name,port,typ,value,want=None,reject=False):
        check(f"loom 1;\nformula saved;\ninput {port}:{typ};\nlet v={name}@1.0.0({port}=$inputs.{port});\noutput value=$steps.v;\n",port,value,{"value":want},reject)
    def b64(b):return base64.b64encode(b).decode()
    rows0=[("free","32",b"\0\xff"),("uuid","64",bytes(range(16))+b"opaque"),("mdat","rest",b"tail")]
    rows=[dict(type=tag,size_mode=mode,data_base64=b64(data)) for tag,mode,data in rows0]
    raw=b"".join((struct.pack(">I4sQ",1,tag.encode(),len(data)+16) if mode=="64" else struct.pack(">I4s",0 if mode=="rest" else len(data)+8,tag.encode()))+data for tag,mode,data in rows0)
    check((here/"bmff.loom").read_text(),"bytes_base64",b64(raw),dict(records=rows,bytes_base64=b64(raw)))
    atom("file.decode_iso_bmff_boxes","bytes_base64","string",b64(struct.pack(">I4s",7,b"free")),reject=True)
    atom("file.encode_iso_bmff_boxes","records","records",[rows[-1],rows[0]],reject=True)
    data=[("1a45dfa3",2,b"abc"),("81",1,b""),("4286",3,b"\0\xff")]
    er=[dict(id_hex=tag,size_bytes=width,data_base64=b64(value)) for tag,width,value in data]
    eb=b"".join(bytes.fromhex(tag)+((1<<(7*width))|len(value)).to_bytes(width,"big")+value for tag,width,value in data)
    atom("file.decode_ebml_elements","bytes_base64","string",b64(eb),er)
    atom("file.encode_ebml_elements","records","records",er,b64(eb))
    atom("file.decode_ebml_elements","bytes_base64","string",b64(bytes([0x81,0xff])),reject=True)
    atom("file.encode_ebml_elements","records","records",[dict(id_hex="80",size_bytes=1,data_base64="")],reject=True)
    for endian,fmt in [("little","<"),("big",">")]:
        def block(typ,body):
            n=len(body)+12
            return struct.pack(fmt+"II",typ,n)+body+struct.pack(fmt+"I",n)
        interfaces=[dict(link_type=1,snap_length=64),dict(link_type=101,snap_length=0)]
        packets=[dict(interface=0,timestamp_ticks=str(2**64-1),original_length=4,data_base64=b64(b"\0\xffA")),dict(interface=1,timestamp_ticks="0",original_length=0,data_base64="")]
        p=block(0x0a0d0d0a,struct.pack(fmt+"IHHQ",0x1a2b3c4d,1,0,2**64-1))
        for row in interfaces:p+=block(1,struct.pack(fmt+"HHI",row["link_type"],0,row["snap_length"]))
        for row in packets:
            ticks=int(row["timestamp_ticks"]);d=base64.b64decode(row["data_base64"]);pad=b"\0"*((-len(d))%4)
            p+=block(6,struct.pack(fmt+"5I",row["interface"],ticks>>32,ticks&0xffffffff,len(d),row["original_length"])+d+pad)
        capture=dict(endian=endian,interfaces=interfaces,packets=packets)
        check((here/"pcapng.loom").read_text(),"bytes_base64",b64(p),dict(capture=capture,bytes_base64=b64(p)))
        atom("file.decode_pcapng_enhanced_packets","bytes_base64","string",b64(p[:-1]),reject=True)
        atom("file.encode_pcapng_enhanced_packets","capture","object",{**capture,"packets":[{**packets[0],"timestamp_ticks":str(2**64)}]},reject=True)
print("PASS eight exact read/write evaluations plus eight full refusals both DSL")
