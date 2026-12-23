"""Independent exact Ogg lacing/CRC, classic PCAP and ICO struct oracle."""
import base64,hashlib,json,struct,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="packet-icon-proof-") as tmp:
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
    sentinel=2**64-1
    def page(seq,flags,granule,laces,data):
        raw=bytearray(b"OggS"+bytes([0,flags])+struct.pack("<QIII",granule,7,seq,0)+bytes([len(laces)])+bytes(laces)+data)
        crc=0
        for c in raw:
            crc^=c<<24
            for _ in range(8):crc=((crc<<1)^(0x04c11db7 if crc&0x80000000 else 0))&0xffffffff
        raw[22:26]=struct.pack("<I",crc)
        return bytes(raw)
    first=b"A"*65025;last=b"\0\xff"
    og=page(0,2,sentinel,[255]*255,first)+page(1,1,100,[0],b"")+page(2,4,2**64-2,[2],last)
    stream=dict(serial=7,packets=[dict(data_base64=b64(first),granule_position="100"),dict(data_base64=b64(last),granule_position=str(2**64-2))])
    check((here/"ogg.loom").read_text(),"bytes_base64",b64(og),dict(stream=stream,bytes_base64=b64(og)))
    multi=page(0,6,100,[1,1],b"AB")
    atom("file.decode_ogg_packets","bytes_base64","string",b64(multi),dict(serial=7,packets=[dict(data_base64="QQ==",granule_position=None),dict(data_base64="Qg==",granule_position="100")]))
    atom("file.decode_ogg_packets","bytes_base64","string",b64(og[:-1]),reject=True)
    atom("file.encode_ogg_packets","stream","object",{**stream,"packets":[{**stream["packets"][0],"granule_position":str(sentinel)}]},reject=True)
    for endian,fmt,res,magic,frac in [("little","<","microseconds",0xa1b2c3d4,999999),("big",">","nanoseconds",0xa1b23c4d,999999999)]:
        data=b"\0\xffA";raw=struct.pack(fmt+"IHHIIII",magic,2,4,0,0,64,1)+struct.pack(fmt+"4I",2**32-1,frac,len(data),5)+data
        capture=dict(endian=endian,resolution=res,snaplen=64,link_type=1,packets=[dict(seconds=2**32-1,fraction=frac,original_length=5,data_base64=b64(data))])
        atom("file.decode_pcap_packet_payloads","bytes_base64","string",b64(raw),capture)
        atom("file.encode_pcap_packet_payloads","capture","object",capture,b64(raw))
        atom("file.decode_pcap_packet_payloads","bytes_base64","string",b64(raw[:-1]),reject=True)
        atom("file.encode_pcap_packet_payloads","capture","object",{**capture,"snaplen":1},reject=True)
    w,h=2,2;rgba=bytes(range(1,17));mask=bytes([0x80,0,0,0,0x40,0,0,0]);xor=b""
    for y in reversed(range(h)):
        for x in range(w):
            r,g,b,a=rgba[(y*w+x)*4:(y*w+x+1)*4];xor+=bytes([b,g,r,a])
    disk_mask=mask[4:]+mask[:4];dib=struct.pack("<IIIHHIIIIII",40,w,2*h,1,32,0,len(xor),0,0,0,0)+xor+disk_mask
    raw=struct.pack("<HHHBBBBHHII",0,1,1,w,h,0,0,1,32,len(dib),22)+dib
    image=dict(width=w,height=h,rgba_base64=b64(rgba),and_mask_base64=b64(mask))
    check((here/"ico.loom").read_text(),"bytes_base64",b64(raw),dict(image=image,bytes_base64=b64(raw)))
    atom("image.decode_ico_rgba32","bytes_base64","string",b64(raw[:-1]),reject=True)
    atom("image.encode_ico_rgba32","image","object",{**image,"and_mask_base64":b64(bytes([1])+mask[1:])},reject=True)
print("PASS nine exact read/write outcomes incl long Ogg and eight whole refusals both DSL")
