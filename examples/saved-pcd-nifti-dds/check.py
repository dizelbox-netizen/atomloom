"""Independent standard header/struct oracle on synthetic supplied byte fixtures."""
import base64,hashlib,json,struct,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
def b64(b):return base64.b64encode(b).decode()
with tempfile.TemporaryDirectory(prefix="pcd-nifti-dds-proof-") as tmp:
 root=Path(tmp)
 def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
 def check(loom,inputs,want=None,reject=False):
    p=root/"flow.loom";p.write_text(loom,encoding="utf8")
    j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
    i=root/"input.json";i.write_text(json.dumps(inputs,ensure_ascii=False),encoding="utf8")
    a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
    if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
    else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
 cloud=dict(width=2,height=1,points=[dict(x=-2**31,y=0,z=2**31-1),dict(x=3,y=-4,z=0)])
 text="VERSION .7\nFIELDS x y z\nSIZE 4 4 4\nTYPE I I I\nCOUNT 1 1 1\nWIDTH 2\nHEIGHT 1\nVIEWPOINT 0 0 0 1 0 0 0\nPOINTS 2\nDATA ascii\n-2147483648 0 2147483647\n3 -4 0\n"
 loom=(here/"pcd.loom").read_text();check(loom,dict(cloud=cloud),dict(cloud=cloud,text=text));check(loom,dict(cloud={**cloud,"points":[dict(x=2**31,y=0,z=0),cloud["points"][1]]}),reject=True)
 read="loom 1; formula saved; input text:string; let v=file.decode_pcd_ascii_xyz_int@1.0.0(text=$inputs.text); output value=$steps.v;"
 check(read,dict(text="# fixture\n"+text.replace("\n","\r\n")),dict(value=cloud));check(read,dict(text=text.replace("POINTS 2","POINTS 3")),reject=True)
 loom=(here/"nifti.loom").read_text()
 for typ,fmt,values in [(2,"B",[0,255]),(4,"h",[-32768,32767]),(8,"i",[-2**31,2**31-1])]:
    width=struct.calcsize(fmt);vol=dict(nx=2,ny=1,nz=1,datatype=typ,values=values)
    header=bytearray(352);struct.pack_into("<i",header,0,348);struct.pack_into("<8h",header,40,3,2,1,1,1,1,1,1);struct.pack_into("<2h",header,70,typ,width*8)
    struct.pack_into("<10f",header,76,*([1]*8),352,1);header[344:348]=b"n+1\0"
    raw=bytes(header)+struct.pack("<2"+fmt,*values)
    check(loom,dict(volume=vol),dict(volume=vol,data=b64(raw)))
 check(loom,dict(volume={**vol,"values":[0,2**31]}),reject=True)
 read="loom 1; formula saved; input data:string; let v=file.decode_nifti1_integer_volume@1.0.0(data=$inputs.data); output value=$steps.v;"
 header[112:116]=struct.pack("<f",2);check(read,dict(data=b64(bytes(header)+struct.pack("<2i",*values))),reject=True)
 pixels=bytes([0,1,2,255,255,128,3,0])
 image=dict(width=2,height=1,rgba_base64=b64(pixels))
 # Magic followed by 31 little-endian DWORDs.
 fields=[124,0x100f,1,2,8,0,0]+[0]*11+[32,0x41,0,32,0xff,0xff00,0xff0000,0xff000000]+[0x1000,0,0,0,0]
 raw=b"DDS "+struct.pack("<31I",*fields)+pixels
 loom=(here/"dds.loom").read_text()
 check(loom,dict(image=image),dict(image=image,data=b64(raw)))
 check(loom,dict(image={**image,"rgba_base64":b64(pixels[:-1])}),reject=True)
 read="loom 1; formula saved; input data:string; let v=image.decode_dds_rgba8@1.0.0(data=$inputs.data); output value=$steps.v;"
 check(read,dict(data=b64(raw[:92]+bytes(4)+raw[96:])),reject=True)
print("PASS six exact + six full refusals, both DSL across six real saved formats")
