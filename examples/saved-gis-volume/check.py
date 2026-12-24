"""Independent synthetic struct/raster oracle, exact bytes in both DSL."""
import base64,hashlib,json,struct,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
def b64(b):return base64.b64encode(b).decode()
with tempfile.TemporaryDirectory(prefix="gis-volume-proof-") as tmp:
 root=Path(tmp)
 def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
 def check(loom,inputs,want=None,reject=False):
    p=root/"flow.loom";p.write_text(loom,encoding="utf8")
    j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
    i=root/"input.json";i.write_text(json.dumps(inputs,ensure_ascii=False),encoding="utf8")
    a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
    if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
    else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
 grid=dict(ncols=2,nrows=2,xllcorner=-4,yllcorner=5,cellsize=2,nodata_value=-9999,values=[-2**63,-9999,0,2**63-1])
 text="ncols 2\nnrows 2\nxllcorner -4\nyllcorner 5\ncellsize 2\nNODATA_value -9999\n-9223372036854775808 -9999\n0 9223372036854775807\n"
 loom=(here/"grid.loom").read_text();check(loom,dict(grid=grid),dict(grid=grid,text=text));check(loom,dict(grid={**grid,"values":[1]}),reject=True)
 read="loom 1; formula saved; input text:string; let v=file.decode_esri_ascii_grid_int@1.0.0(text=$inputs.text); output value=$steps.v;"
 check(read,dict(text=text+"1\n"),reject=True)
 points=[dict(x=-9007199254740991,y=7),dict(x=10,y=-8),dict(x=10,y=-8)]
 def shp(rows):
    x=[r["x"] for r in rows] or [0];y=[r["y"] for r in rows] or [0]
    return struct.pack(">7i",9994,0,0,0,0,0,(100+28*len(rows))//2)+struct.pack("<2i8d",1000,1,min(x),min(y),max(x),max(y),0,0,0,0)+b"".join(struct.pack(">2i",i+1,10)+struct.pack("<i2d",1,r["x"],r["y"]) for i,r in enumerate(rows))
 loom=(here/"shp.loom").read_text()
 for rows in [points,[]]:check(loom,dict(records=rows),dict(records=rows,data=b64(shp(rows))))
 check(loom,dict(records=[dict(x=2**53,y=0)]),reject=True)
 read="loom 1; formula saved; input data:string; let v=file.decode_esri_shapefile_point_records@1.0.0(data=$inputs.data); output value=$steps.v;"
 raw=shp(points);check(read,dict(data=b64(raw[:36]+struct.pack("<d",0)+raw[44:])),reject=True)
 loom=(here/"mrc.loom").read_text()
 for mode,fmt,values in [(0,"b",[-128,127]),(1,"h",[-32768,32767]),(6,"H",[0,65535])]:
    volume=dict(nx=2,ny=1,nz=1,mode=mode,values=values)
    header=bytearray(1024)
    struct.pack_into("<10i",header,0,2,1,1,mode,0,0,0,2,1,1)
    struct.pack_into("<6f3i3f2i",header,40,2,1,1,90,90,90,1,2,3,1,0,-1,1,0)
    struct.pack_into("<i",header,108,20140);header[208:216]=b"MAP DA\0\0";struct.pack_into("<f",header,216,-1)
    raw=bytes(header)+struct.pack("<2"+fmt,*values)
    check(loom,dict(volume=volume),dict(volume=volume,data=b64(raw)))
 check(loom,dict(volume={**volume,"values":[0,65536]}),reject=True)
 read="loom 1; formula saved; input data:string; let v=file.decode_mrc_integer_volume@1.0.0(data=$inputs.data); output value=$steps.v;"
 check(read,dict(data=b64(raw[:-1])),reject=True)
print("PASS six exact and six full refusals across six supplied transformations both DSL")
