"""Independent synthetic offline transforms oracle, both DSL forms."""
import base64,binascii,hashlib,io,json,quopri,struct,subprocess,sys,tempfile,wave
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
b64=lambda b:base64.b64encode(b).decode()
with tempfile.TemporaryDirectory(prefix="transform-audit-proof-") as d:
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
    # independent dBASE descriptor construction, three explicit typed fields.
    specs=[("LABEL","C",4,0),("N","N",5,0),("OK","L",1,0)]
    width=1+sum(x[2] for x in specs);header=33+32*len(specs)
    dbf=bytearray(header);struct.pack_into("<B3xIHH",dbf,0,3,2,header,width);dbf[header-1]=13
    for i,(name,k,n,decimal_count) in enumerate(specs):
        off=32+32*i;dbf[off:off+len(name)]=name.encode();dbf[off+11]=ord(k);dbf[off+16]=n;dbf[off+17]=decimal_count
    # use direct fixed-width concatenation, independent of decoder
    dbf=dbf[:header]+b" "+b"x   "+b"  -12"+b"T"+b"*"+b"    "+b"     "+b"?"
    atom("worksheet.decode_dbf_records",dbf,[dict(ordinal=0,deleted=False,values=dict(LABEL="x",N=-12,OK=True)),dict(ordinal=1,deleted=True,values=dict(LABEL="",N=None,OK=None))])
    atom("worksheet.decode_dbf_records",dbf[:-1]+b"Z",reject=True)
    stream=io.BytesIO()
    with wave.open(stream,"wb") as w:
        w.setnchannels(2);w.setsampwidth(2);w.setframerate(16000);w.writeframes(struct.pack("<hhhh",-32768,32767,-1,0))
    wav=stream.getvalue()
    atom("audio.wav_pcm16_decode_samples",wav,dict(channels=2,rate_hz=16000,frames=[[-32768,32767],[-1,0]]))
    atom("audio.wav_pcm16_decode_samples",wav[:-1],reject=True)
    raw=struct.pack(">BBBBIIiii",0,0,12,2,1,3,-2**31,0,2**31-1)
    check((here/"idx.loom").read_text(),{"data":b64(raw)},dict(tensor=dict(kind="int32",shape=[1,3],values=[-2**31,0,2**31-1])))
    check((here/"idx.loom").read_text(),{"data":b64(raw+b"x")},reject=True)
    qp="a=00=FF=\r\nb=20\r\n"
    atom("encoding.quoted_printable_decode_bytes",qp,b64(quopri.decodestring(qp)),text=True)
    atom("encoding.quoted_printable_decode_bytes","a=fg",reject=True,text=True)
    raw=b"\x00\xffABC"
    uu="begin 644 ../../ignored\n"+binascii.b2a_uu(raw,backtick=True).decode()+"`\nend\n"
    atom("encoding.uu_decode_bytes",uu,b64(raw),text=True)
    atom("encoding.uu_decode_bytes",uu.replace("`\nend","end"),reject=True,text=True)
    events=bytes([0,0xc0,3,0,0x90,60,64,0x81,0,60,0,0,0xff,0x2f,0])
    midi=b"MThd"+struct.pack(">IHHH",6,0,1,96)+b"MTrk"+struct.pack(">I",len(events))+events
    check((here/"midi.loom").read_text(),{"data":b64(midi)},dict(report=dict(format=0,timing=dict(kind="ppqn",ticks_per_quarter=96),events=[dict(track=0,event_ordinal=1,tick=0,channel=0,key=60,velocity=64,kind="note_on"),dict(track=0,event_ordinal=2,tick=128,channel=0,key=60,velocity=0,kind="note_off")])))
    check((here/"midi.loom").read_text(),{"data":b64(midi[:-1])},reject=True)
print("PASS 6 exact and 6 refusals both DSL forms")
