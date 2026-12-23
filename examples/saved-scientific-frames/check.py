"""Independent exact FITS cards, CDF-1 header and Sun raster struct oracle."""
import base64,hashlib,json,struct,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="scientific-frame-proof-") as tmp:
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
    for bit,fmt,values in [(8,"B",[0,255,1,2]),(64,"q",[-2**63,2**63-1,-1,0])]:
        shape=[2,2];cards=[("SIMPLE","T"),("BITPIX",str(bit)),("NAXIS",str(len(shape)))]+[(f"NAXIS{i+1}",str(n)) for i,n in enumerate(shape)]
        header="".join(f"{k:<8}= {v:>20}".ljust(80) for k,v in cards)+"END".ljust(80)
        data=struct.pack(">"+fmt*len(values),*values);raw=header.encode()+b" "*((-len(header))%2880)+data+bytes((-len(data))%2880)
        im=dict(bitpix=bit,shape=shape,values=values)
        check((here/"fits.loom").read_text(),"bytes_base64",b64(raw),dict(image=im,bytes_base64=b64(raw)))
        atom("file.decode_fits_integer_image","bytes_base64","string",b64(raw[:-1]),reject=True)
        atom("file.encode_fits_integer_image","image","object",{**im,"values":values[:-1]},reject=True)
    def u(*v):return struct.pack(">"+"I"*len(v),*v)
    def pad(b):return b+bytes((-len(b))%4)
    def name(s):b=s.encode();return u(len(b))+pad(b)
    for kind,typ,fmt,dims,values in [("int8",1,"b",[],[-128]),("int32",4,"i",[("x",2),("y",2)],[-2**31,2**31-1,-1,0])]:
        header=b"CDF\1"+u(0,10 if dims else 0,len(dims))+b"".join(name(k)+u(n) for k,n in dims)+u(0,0,11,1)+name("fixture")+u(len(dims))+u(*range(len(dims)))+u(0,0,typ)
        payload=pad(struct.pack(">"+fmt*len(values),*values));header+=u(len(payload),len(header)+8);raw=header+payload
        variable=dict(name="fixture",dimensions=[dict(name=k,length=n) for k,n in dims],kind=kind,values=values)
        check((here/"netcdf.loom").read_text(),"bytes_base64",b64(raw),dict(variable=variable,bytes_base64=b64(raw)))
        atom("file.decode_netcdf_classic_integer_variable","bytes_base64","string",b64(raw[:-1]),reject=True)
        atom("file.encode_netcdf_classic_integer_variable","variable","object",{**variable,"values":[]},reject=True)
    for order,typ in [("rgb",3),("bgr",1)]:
        pixels=bytes(range(1,19));w,h=3,2;stride=10
        data=b""
        for y in range(h):
            r=pixels[y*w*3:(y+1)*w*3]
            if order=="bgr":r=b"".join(r[i:i+3][::-1] for i in range(0,len(r),3))
            data+=r+bytes(stride-len(r))
        raw=u(0x59a66a95,w,h,24,len(data),typ,0,0)+data
        im=dict(width=w,height=h,order=order,rgb_base64=b64(pixels))
        atom("image.decode_sun_raster_rgb24","bytes_base64","string",b64(raw),im)
        atom("image.encode_sun_raster_rgb24","image","object",im,b64(raw))
        atom("image.decode_sun_raster_rgb24","bytes_base64","string",b64(raw[:-1]),reject=True)
        atom("image.encode_sun_raster_rgb24","image","object",{**im,"rgb_base64":""},reject=True)
print("PASS twelve exact read/write outcomes and twelve whole refusals both DSL")
