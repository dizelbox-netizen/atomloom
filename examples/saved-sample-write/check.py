"""Independent exact struct and byte oracles for supplied synthetic samples."""
import base64,fractions,hashlib,json,struct,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="sample-write-proof-") as tmp:
    root=Path(tmp)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(loom,port,value,want=None,reject=False):
        p=root/"flow.loom";p.write_text(loom,encoding="utf8")
        j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=root/"input.json";i.write_text(json.dumps({port:value}),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
        else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
    def atom(name,port,value,reject=False):
        check(f"loom 1;\nformula saved;\ninput {port}:object;\nlet v={name}@1.0.0({port}=$inputs.{port});\noutput value=$steps.v;\n",port,value,reject=reject)
    def b64(b):return base64.b64encode(b).decode()
    def roundtrip(enc,dec,port,value,raw,extra=""):
        loom=f"loom 1;\nformula saved;\ninput {port}:object;\nlet b={enc}@1.0.0({port}=$inputs.{port});\nlet v={dec}@1.0.0(data=$steps.b{extra});\noutput bytes_base64=$steps.b;\noutput value=$steps.v;\n"
        check(loom,port,value,dict(bytes_base64=b64(raw),value=value))
    tensor=dict(name="fixture",dtype="I64",shape=[2],values=[-2**63,2**63-1])
    header=json.dumps({"fixture":dict(data_offsets=[0,16],dtype="I64",shape=[2])},sort_keys=True,separators=(",",":")).encode()
    header+=b" "*((-len(header))%8)
    raw=struct.pack("<Q",len(header))+header+struct.pack("<2q",*tensor["values"])
    roundtrip("file.encode_safetensors_integer_tensor","file.decode_safetensors_integer_tensor","tensor",tensor,raw,',name="fixture"')
    atom("file.encode_safetensors_integer_tensor","tensor",{**tensor,"dtype":"U64"},True)
    matrix=dict(name="M",kind="int32",endian="big",rows=2,columns=2,values=[-2**31,2**31-1,-1,1])
    raw=struct.pack(">5I",1020,2,2,0,2)+b"M\0"+struct.pack(">4i",*matrix["values"])
    check((here/"mat.loom").read_text(),"matrix",matrix,dict(bytes_base64=b64(raw),matrix=matrix))
    atom("file.encode_mat_v4_integer_matrix","matrix",{**matrix,"kind":"int16"},True)
    image=dict(width=2,height=1,channels=3,max_sample=65535,samples=[0,35,256,65535,32768,1])
    raw=b"P6\n2 1\n65535\n"+struct.pack(">6H",*image["samples"])
    roundtrip("image.encode_netpbm_raw_samples","image.decode_netpbm_raw_samples","image",image,raw)
    atom("image.encode_netpbm_raw_samples","image",{**image,"max_sample":255},True)
    pbm=dict(width=9,height=2,bits=[1,0,0,1,0,0,1,1,1,0,1,0,1,0,1,0,1,0])
    raw=b"P4\n9 2\n"+bytes([0x93,0x80,0x55,0x00])
    check((here/"pbm.loom").read_text(),"image",pbm,dict(bytes_base64=b64(raw),image=pbm))
    atom("image.encode_pbm_bitmap","image",{**pbm,"bits":pbm["bits"][:-1]+[2]},True)
    audio=dict(rate_hz=384000,channels=2,frames=[[-32768,32767],[-1,1]])
    raw=struct.pack(">4s5I4h",b".snd",24,8,3,audio["rate_hz"],2,-32768,32767,-1,1)
    roundtrip("file.encode_au_pcm16_samples","file.decode_au_pcm16_samples","audio",audio,raw)
    atom("file.encode_au_pcm16_samples","audio",{**audio,"channels":1},True)
    def scalar(v):
        bits=struct.pack(">f",v);n,d=fractions.Fraction(struct.unpack(">f",bits)[0]).as_integer_ratio()
        return dict(bits_hex=bits.hex(),numerator=str(n),denominator=str(d))
    normal=[-0.,0.,1.];verts=[[0.,0.,0.],[1.,0.,0.],[0.,.5,0.]]
    tri=dict(ordinal=0,normal=list(map(scalar,normal)),vertices=[list(map(scalar,p)) for p in verts],attribute=255)
    mesh=dict(triangles=[tri]);raw=bytes(80)+struct.pack("<I12fH",1,*(normal+sum(verts,[])),255)
    roundtrip("file.encode_stl_binary_triangles","file.decode_stl_binary_triangles","mesh",mesh,raw)
    bad=dict(triangles=[{**tri,"normal":[dict(bits_hex="3f800000",numerator="2",denominator="1")]+tri["normal"][1:]}])
    atom("file.encode_stl_binary_triangles","mesh",bad,True)
print("PASS six exact byte serializers +6 decoder round trips +6 refusals both DSL")
