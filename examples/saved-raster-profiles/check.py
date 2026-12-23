"""Independent PAM header/struct, XBM bit pack, SGI plane byte oracle."""
import base64,hashlib,json,struct,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="raster-profiles-proof-") as tmp:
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
    for ch,maxv,tuple_type in [(2,255,"GRAYSCALE_ALPHA"),(4,65535,"RGB_ALPHA")]:
        w,h=2,2;values=[(i*131)% (maxv+1) for i in range(w*h*ch)]
        fmt="B" if maxv<256 else "H";header=f"P7\nWIDTH {w}\nHEIGHT {h}\nDEPTH {ch}\nMAXVAL {maxv}\nTUPLTYPE {tuple_type}\nENDHDR\n".encode()
        raw=header+struct.pack(">"+fmt*len(values),*values);im=dict(width=w,height=h,channels=ch,max_sample=maxv,tuple_type=tuple_type,samples=values)
        check((here/"pam.loom").read_text(),"bytes_base64",b64(raw),dict(image=im,bytes_base64=b64(raw)))
        atom("image.decode_pam_raw_samples","bytes_base64","string",b64(raw[:-1]),reject=True)
        atom("image.encode_pam_raw_samples","image","object",{**im,"samples":values[:-1]},reject=True)
    w,h=9,2;bits=[(i*7+i//3)%2 for i in range(w*h)];data=[]
    for y in range(h):
        for x in range(0,w,8):data.append(sum(bits[y*w+x+j]<<j for j in range(min(8,w-x))))
    text="#define demo_width 9\n#define demo_height 2\nstatic const unsigned char demo_bits[] = {\n  "+", ".join(f"0x{v:02x}" for v in data)+"\n};\n"
    im=dict(name="demo",width=w,height=h,bits=bits)
    check((here/"xbm.loom").read_text(),"text",text,dict(image=im,text=text))
    atom("image.decode_xbm_bitmap","text","string",text+"int unrelated;",reject=True)
    atom("image.encode_xbm_bitmap","image","object",{**im,"bits":bits[:-1]},reject=True)
    for ch,width in [(1,1),(4,2)]:
        w,h=2,2;maxv=(1<<(8*width))-1;values=[(i*97)% (maxv+1) for i in range(w*h*ch)]
        header=struct.pack(">HBB4H3I",474,0,width,2 if ch==1 else 3,w,h,ch,0,maxv,0)+bytes(488)
        plane=[values[(y*w+x)*ch+c] for c in range(ch) for y in reversed(range(h)) for x in range(w)]
        raw=header+struct.pack(">"+("B" if width==1 else "H")*len(plane),*plane)
        im=dict(width=w,height=h,channels=ch,bytes_per_channel=width,min_sample=0,max_sample=maxv,samples=values)
        atom("image.decode_sgi_raw_samples","bytes_base64","string",b64(raw),im)
        atom("image.encode_sgi_raw_samples","image","object",im,b64(raw))
        atom("image.decode_sgi_raw_samples","bytes_base64","string",b64(raw[:-1]),reject=True)
        atom("image.encode_sgi_raw_samples","image","object",{**im,"samples":values[:-1]},reject=True)
print("PASS ten exact read/write outcomes and ten full refusals both DSL")
