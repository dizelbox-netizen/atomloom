"""Synthetic independent byte framing and RFC9285 vector, both DSL."""
import base64,hashlib,json,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
def b64(b):return base64.b64encode(b).decode()
with tempfile.TemporaryDirectory(prefix="cue-y4m-proof-") as tmp:
 root=Path(tmp)
 def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
 def check(loom,inputs,want=None,reject=False):
    p=root/"flow.loom";p.write_text(loom,encoding="utf8")
    j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
    i=root/"input.json";i.write_text(json.dumps(inputs,ensure_ascii=False),encoding="utf8")
    a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
    if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
    else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
 loom=(here/"base45.loom").read_text()
 for raw,text in [(b"AB","BB8"),(b"X","/1"),(b"","")]:
    check(loom,dict(data=b64(raw)),dict(data=b64(raw),text=text))
 check(loom,dict(data="QQ"),reject=True)
 check("loom 1; formula saved; input text:string; let v=encoding.base45_decode_bytes@1.0.0(text=$inputs.text); output value=$steps.v;",dict(text="::"),reject=True)
 loom=(here/"cue.loom").read_text()
 sheet=dict(filename="fixture Ω.wav",file_type="WAVE",tracks=[dict(track=1,start_frame=0),dict(track=2,start_frame=449999)])
 text='FILE "fixture Ω.wav" WAVE\n  TRACK 01 AUDIO\n    INDEX 01 00:00:00\n  TRACK 02 AUDIO\n    INDEX 01 99:59:74\n'
 check(loom,dict(sheet=sheet),dict(sheet=sheet,text=text))
 check(loom,dict(sheet={**sheet,"tracks":[dict(track=1,start_frame=450000)]}),reject=True)
 read="loom 1; formula saved; input text:string; let value=file.decode_cue_audio_sheet@1.0.0(text=$inputs.text); output value=$steps.value;"
 check(read,dict(text=text.replace("\n","\r\n")),dict(value=sheet))
 check(read,dict(text=text.replace("99:59:74","99:60:74")),reject=True)
 loom=(here/"y4m.loom").read_text()
 planes=[(b"\0\x01\xffA",b"\x80",b"\x0a"),(b"abcd",b"e",b"f")]
 video=dict(width=2,height=2,frame_rate_numerator=30000,frame_rate_denominator=1001,aspect_numerator=1,aspect_denominator=1,frames=[dict(y_base64=b64(y),u_base64=b64(u),v_base64=b64(v)) for y,u,v in planes])
 raw=b"YUV4MPEG2 W2 H2 F30000:1001 Ip A1:1 C420jpeg\n"+b"".join(b"FRAME\n"+b"".join(p) for p in planes)
 check(loom,dict(video=video),dict(video=video,data=b64(raw)))
 check(loom,dict(video={**video,"width":3}),reject=True)
 read="loom 1; formula saved; input data:string; let value=file.decode_y4m_420_frames@1.0.0(data=$inputs.data); output value=$steps.value;"
 for bad in [raw[:-1],raw.replace(b"Ip",b"It"),raw+b"FRAME\n",raw.replace(b"C420jpeg",b"C420")]:
    check(read,dict(data=b64(bad)),reject=True)
print("PASS six exact and nine full refusals across six actual codecs both DSL")
