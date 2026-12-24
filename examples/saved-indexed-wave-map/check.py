"""Independent struct/wave/VLQ synthetic oracle, exact native text+JSON DSL."""
import base64,hashlib,io,json,struct,subprocess,sys,tempfile,wave
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
def b64(b):return base64.b64encode(b).decode()
with tempfile.TemporaryDirectory(prefix="indexed-wave-map-proof-") as tmp:
 root=Path(tmp)
 def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
 def check(loom,inputs,want=None,reject=False):
    p=root/"flow.loom";p.write_text(loom,encoding="utf8")
    j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
    i=root/"input.json";i.write_text(json.dumps(inputs,ensure_ascii=False),encoding="utf8")
    a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
    if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
    else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
 image=dict(width=3,height=2,palette=[dict(r=255,g=0,b=1),dict(r=2,g=3,b=4)],indices=[0,1,1,1,0,0])
 raw=struct.pack("<2sIHHI",b"BM",70,0,0,62)+struct.pack("<IiiHHIIiiII",40,3,2,1,8,0,8,0,0,2,0)+bytes([1,0,255,0,4,3,2,0,1,0,0,0,0,1,1,0])
 loom=(here/"bmp.loom").read_text()
 check(loom,dict(image=image),dict(data=b64(raw),image=image))
 check(loom,dict(image={**image,"indices":[0,1,2,1,0,0]}),reject=True)
 read="loom 1; formula saved; input data:string; let v=image.decode_bmp_indexed8@1.0.0(data=$inputs.data); output value=$steps.v;"
 check(read,dict(data=b64(raw[:-1])),reject=True)
 loom=(here/"wave.loom").read_text()
 for ch,samples in [(1,[0,128,255]),(2,[0,255,128,1])]:
    f=io.BytesIO()
    with wave.open(f,"wb") as w:w.setnchannels(ch);w.setsampwidth(1);w.setframerate(8000);w.writeframes(bytes(samples))
    raw=f.getvalue()
    # Python wave omits required RIFF pad on odd data; add it and adjust RIFF size.
    if len(samples)%2:raw=raw[:4]+struct.pack("<I",len(raw)+1-8)+raw[8:]+b"\0"
    audio=dict(channels=ch,sample_rate=8000,samples=samples)
    check(loom,dict(audio=audio),dict(data=b64(raw),audio=audio))
 check(loom,dict(audio={"channels":1,"sample_rate":8000,"samples":[256]}),reject=True)
 read="loom 1; formula saved; input data:string; let v=file.decode_wave_pcm8_samples@1.0.0(data=$inputs.data); output value=$steps.v;"
 check(read,dict(data=b64(raw[:-1])),reject=True)
 alphabet="ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
 def vlq(n):
    n=2*abs(n)+(n<0)
    out=[]
    while n>=32:out.append(alphabet[(n%32)|32]);n//=32
    return "".join(out)+alphabet[n]
 def seg(*values):return "".join(vlq(v) for v in values)
 def row(gl,gc,s=None,l=None,c=None,n=None):return dict(generated_line=gl,generated_column=gc,source=s,original_line=l,original_column=c,name=n)
 records=[row(0,0,3,2,1,4),row(0,5),row(2,1,0,1,0,0),row(2,2,2147483647,0,0),row(2,3,0,0,0)]
 mappings=seg(0,3,2,1,4)+","+seg(5)+";;"+seg(1,-3,-1,-1,-4)+","+seg(1,2147483647,-1,0)+","+seg(1,-2147483647,0,0)+";"
 doc=dict(line_count=4,records=records)
 loom=(here/"mapping.loom").read_text()
 check(loom,dict(document=doc),dict(document=doc,mappings=mappings))
 check(loom,dict(document=dict(line_count=3,records=[])),dict(document=dict(line_count=3,records=[]),mappings=";;"))
 check(loom,dict(document=dict(line_count=4,records=records+[records[-1]])),reject=True)
 read="loom 1; formula saved; input mappings:string; let v=file.decode_sourcemap_vlq_mappings@1.0.0(mappings=$inputs.mappings); output value=$steps.v;"
 for bad in ["B","gA","AAAA,","AA","A;D"]:check(read,dict(mappings=bad),reject=True)
print("PASS five exact and ten whole refusals across six actual codecs both DSL")
