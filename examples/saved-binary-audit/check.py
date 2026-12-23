"""Independent synthetic binary fixtures with exact integer/byte results."""
import base64,hashlib,json,struct,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
b64=lambda b:base64.b64encode(b).decode()
with tempfile.TemporaryDirectory(prefix="binary-audit-proof-") as d:
    d=Path(d)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(text,raw,want=None,reject=False):
        p=d/"flow.loom";p.write_text(text,encoding="utf8")
        j=d/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=d/"input.json";i.write_text(json.dumps({"data":b64(raw)}),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
        else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
    def atom(name,raw,want=None,reject=False):
        check(f"loom 1;\nformula saved;\ninput data: string;\nlet v = {name}@1.0.0(data=$inputs.data);\noutput value=$steps.v;\n",raw,{"value":want},reject)
    header=repr(dict(descr="<i8",fortran_order=False,shape=(2,2))).replace("}",", }").encode()
    header+=b" "*((-(10+len(header)+1))%16)+b"\n"
    nums=[-2**63,-1,0,2**63-1]
    npy=b"\x93NUMPY\x01\x00"+struct.pack("<H",len(header))+header+struct.pack("<qqqq",*nums)
    atom("file.decode_npy_integer_tensor",npy,dict(descr="<i8",shape=[2,2],values=nums))
    atom("file.decode_npy_integer_tensor",npy[:-1],reject=True)
    qoi=b"qoif"+struct.pack(">II",2,1)+bytes([4,0,0xff,11,22,33,44,0xc0])+b"\0"*7+b"\1"
    check((here/"qoi.loom").read_text(),qoi,dict(pixels=dict(width=2,height=1,channels=4,colorspace=0,rgba_base64=b64(bytes([11,22,33,44])*2))))
    check((here/"qoi.loom").read_text(),qoi[:19]+bytes([0xc2])+qoi[20:],reject=True)
    bmp=b"BM"+struct.pack("<III",62,0,54)+struct.pack("<IiiHHIIiiII",40,1,-2,1,24,0,8,0,0,0,0)+b"\x03\x02\x01\x80\x06\x05\x04\xff"
    atom("image.decode_bmp_rgb24",bmp,dict(width=1,height=2,rgb_base64=b64(bytes([1,2,3,4,5,6]))))
    atom("image.decode_bmp_rgb24",bmp+b"x",reject=True)
    blob=dict(bytes_base64=b64(b"\0\xff"))
    atom("file.decode_bencode_value",b"d1:al2:\0\xffi9223372036854775807eee",dict(value=dict(dictionary=[dict(key_base64=b64(b"a"),value=[blob,2**63-1])])))
    atom("file.decode_bencode_value",b"d1:bi1e1:ai0ee",reject=True)
    msg=b"\x82\xa1a\xcf"+struct.pack(">Q",2**63-1)+b"\xa1b\x92\xc4\x02\0\xff\xc2"
    want=dict(value=dict(map=[dict(key="a",value=2**63-1),dict(key="b",value=[blob,False])]))
    atom("file.decode_messagepack_value",msg,want)
    atom("file.decode_messagepack_value",msg+b"\0",reject=True)
    cbor=b"\xa2\x61a\x1b"+struct.pack(">Q",2**63-1)+b"\x61b\x82\x42\0\xff\xf4"
    check((here/"cbor.loom").read_text(),cbor,dict(decoded=want))
    check((here/"cbor.loom").read_text(),b"\x9f\xff",reject=True)
print("PASS 6 exact and 6 refusals both DSL forms")
