"""Independent byte-level framing and AIFF struct oracle, synthetic only."""
import base64,hashlib,json,re,struct,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="framed-proof-") as tmp:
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
    messages=[("From fixture date one",b"Subject: demo\n\nFrom x\n>From y\n>>From z\n\0\xff\n"),("From fixture date two",b"Subject: other\n\nbody\n")]
    packed=b"".join(env.encode()+b"\n"+re.sub(rb"(?m)^(>*From )",rb">\1",body) for env,body in messages)
    rows=[dict(envelope=env,message_base64=b64(body)) for env,body in messages]
    check((here/"mbox.loom").read_text(),"bytes_base64",b64(packed),dict(records=rows,bytes_base64=b64(packed)))
    atom("file.decode_mboxrd_messages","bytes_base64","string",b64(packed[:-1]),reject=True)
    atom("file.encode_mboxrd_messages","records","records",[{**rows[0],"message_base64":b64(b"missing LF")}],reject=True)
    for rate in [1,44100,384000]:
        samples=[-32768,32767,-1,0,1,123]
        frames=3;channels=2;exponent=rate.bit_length()-1
        pcm=struct.pack(">"+"h"*len(samples),*samples)
        comm=struct.pack(">HIHHQ",channels,frames,16,16383+exponent,rate<<(63-exponent))
        chunks=b"COMM"+struct.pack(">I",len(comm))+comm+b"SSND"+struct.pack(">III",len(pcm)+8,0,0)+pcm
        raw=b"FORM"+struct.pack(">I",4+len(chunks))+b"AIFF"+chunks
        audio=dict(channels=channels,frames=frames,sample_rate=rate,samples=samples)
        check((here/"aiff.loom").read_text(),"bytes_base64",b64(raw),dict(audio=audio,bytes_base64=b64(raw)))
    atom("file.decode_aiff_pcm16_samples","bytes_base64","string",b64(raw[:-1]),reject=True)
    atom("file.encode_aiff_pcm16_samples","audio","object",{**audio,"samples":[32768]+samples[1:]},reject=True)
    blocks=[b"",b"abc",b"\0,:\xff",b""]
    net=b"".join(str(len(x)).encode()+b":"+x+b"," for x in blocks)
    atom("file.decode_netstring_sequence","bytes_base64","string",b64(net),[b64(x) for x in blocks])
    atom("file.encode_netstring_sequence","items","array",[b64(x) for x in blocks],b64(net))
    atom("file.decode_netstring_sequence","bytes_base64","string",b64(b"01:x,"),reject=True)
    atom("file.encode_netstring_sequence","items","array",["AA="],reject=True)
print("PASS ten exact atom evaluations and six full refusals both DSL")
