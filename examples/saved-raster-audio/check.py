"""Independent byte-level raster/CAF oracle, synthetic values only."""
import base64,hashlib,itertools,json,struct,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="raster-audio-proof-") as tmp:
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
    w,h=3,2;pixels=bytes([192,1,2,192,1,3,192,4,5,0,1,2,0,1,2,0,1,2])
    im=dict(width=w,height=h,rgb_base64=b64(pixels));stride=(w+1)//2*2
    header=bytearray(128);header[:4]=bytes([10,5,1,8]);header[8:12]=struct.pack("<HH",w-1,h-1);header[65]=3;header[66:70]=struct.pack("<HH",stride,1)
    raw=bytearray(header)
    for y in range(h):
        for p in range(3):
            plane=bytes(pixels[(y*w+x)*3+p] for x in range(w))+bytes(stride-w)
            for v,group in itertools.groupby(plane):
                n=len(list(group))
                if n>1 or v>=192:raw.append(192+n)
                raw.append(v)
    atom("image.decode_pcx_rgb24","bytes_base64","string",b64(raw),im)
    atom("image.encode_pcx_rgb24","image","object",im,b64(raw))
    atom("image.decode_pcx_rgb24","bytes_base64","string",b64(raw[:-1]),reject=True)
    atom("image.encode_pcx_rgb24","image","object",{**im,"rgb_base64":""},reject=True)
    for endian,fmt,magic,ch in [("little","<",b"II",3),("big",">",b"MM",1)]:
        data=bytes(range(2*ch));start=134+(6 if ch==3 else 0)
        entries=[(256,4,1,2),(257,4,1,1),(258,3,ch,134 if ch==3 else 8),(259,3,1,1),(262,3,1,2 if ch==3 else 1),(273,4,1,start),(277,3,1,ch),(278,4,1,1),(279,4,1,len(data)),(284,3,1,1)]
        raw=magic+struct.pack(fmt+"HIH",42,8,len(entries))
        for tag,typ,count,value in entries:
            raw+=struct.pack(fmt+"HHI",tag,typ,count)+(struct.pack(fmt+"H",value)+b"\0\0" if typ==3 and count==1 else struct.pack(fmt+"I",value))
        raw+=bytes(4)+(struct.pack(fmt+"3H",8,8,8) if ch==3 else b"")+data
        image=dict(width=2,height=1,channels=ch,endian=endian,samples_base64=b64(data))
        check((here/"tiff.loom").read_text(),"bytes_base64",b64(raw),dict(image=image,bytes_base64=b64(raw)))
        atom("image.decode_tiff_uncompressed_samples","bytes_base64","string",b64(raw[:-1]),reject=True)
        atom("image.encode_tiff_uncompressed_samples","image","object",{**image,"samples_base64":""},reject=True)
    for endian,fmt,flags in [("little","<",2),("big",">",0)]:
        samples=[-32768,32767,-1,0];rate=384000
        data=struct.pack(fmt+"4h",*samples)
        raw=b"caff"+struct.pack(">HH",1,0)+b"desc"+struct.pack(">Qd4s5I",32,float(rate),b"lpcm",flags,4,1,2,16)+b"data"+struct.pack(">QI",len(data)+4,0)+data
        audio=dict(endian=endian,channels=2,frames=2,sample_rate=rate,samples=samples)
        check((here/"caf.loom").read_text(),"bytes_base64",b64(raw),dict(audio=audio,bytes_base64=b64(raw)))
        atom("file.decode_caf_pcm16_samples","bytes_base64","string",b64(raw[:-1]),reject=True)
        atom("file.encode_caf_pcm16_samples","audio","object",{**audio,"samples":[32768]+samples[1:]},reject=True)
print("PASS ten exact read/write outcomes and ten full refusals both DSL")
