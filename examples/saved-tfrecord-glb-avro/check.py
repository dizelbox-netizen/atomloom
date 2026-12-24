"""Independent bitwise CRC32C, struct and ZigZag framing oracle."""
import base64,hashlib,json,struct,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve();assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
def b64(b):return base64.b64encode(b).decode()
def masked_crc(data):
    c=0xffffffff
    for v in data:
        c^=v
        for _ in range(8):c=(c>>1)^(0x82f63b78 if c&1 else 0)
    c^=0xffffffff
    return ((c>>15|c<<17)+0xa282ead8)&0xffffffff
def frame(payload):
    size=struct.pack("<Q",len(payload))
    return size+struct.pack("<I",masked_crc(size))+payload+struct.pack("<I",masked_crc(payload))
def long(n):
    v=2*abs(n)-(n<0);a=bytearray()
    while v>=128:a.append((v%128)|128);v//=128
    a.append(v);return bytes(a)
def avbytes(b):return long(len(b))+b

with tempfile.TemporaryDirectory(prefix="tfrecord-glb-avro-proof-") as tmp:
 root=Path(tmp)
 def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
 def check(loom,inputs,want=None,reject=False):
    p=root/"flow.loom";p.write_text(loom,encoding="utf8");j=root/"flow.json"
    c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
    i=root/"input.json";i.write_text(json.dumps(inputs,ensure_ascii=False),encoding="utf8")
    a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
    if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
    else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
 loom=(here/"tfrecord.loom").read_text();payloads=[b"",b"abc",bytes(range(256))]
 records=[dict(data_base64=b64(p)) for p in payloads];raw=b"".join(map(frame,payloads))
 check(loom,dict(records=records),dict(records=records,data=b64(raw)))
 check(loom,dict(records=[]),dict(records=[],data=""))
 check(loom,dict(records=[dict(data_base64="QQ")]),reject=True)
 read="loom 1; formula saved; input data:string; let v=file.decode_tfrecord_frames@1.0.0(data=$inputs.data); output value=$steps.v;"
 for bad in [raw[:-1],bytes([raw[0]^1])+raw[1:],raw[:-1]+bytes([raw[-1]^1])]:check(read,dict(data=b64(bad)),reject=True)
 loom=(here/"glb.loom").read_text()
 text='{"asset":{"version":"2.0"}}';text+=" "*((-len(text.encode()))%4)
 j=text.encode()
 for payload in [None,bytes([0,1,2,0])]:
    chunks=struct.pack("<I4s",len(j),b"JSON")+j
    if payload is not None:chunks+=struct.pack("<I4s",len(payload),b"BIN\0")+payload
    raw=struct.pack("<4sII",b"glTF",2,12+len(chunks))+chunks
    doc=dict(json_chunk=text,bin_base64=None if payload is None else b64(payload))
    check(loom,dict(document=doc),dict(document=doc,data=b64(raw)))
 check(loom,dict(document={**doc,"bin_base64":"QQ=="}),reject=True)
 read="loom 1; formula saved; input data:string; let v=file.decode_glb_chunks@1.0.0(data=$inputs.data); output value=$steps.v;"
 check(read,dict(data=b64(raw[:4]+struct.pack("<I",1)+raw[8:])),reject=True)
 loom=(here/"avro.loom").read_text();schema='"bytes"';sync=bytes(range(16))
 payloads=[(2,avbytes(b"a")+avbytes(b"bc")),(1,avbytes(bytes(range(128))))]
 for codec in [False,True]:
    meta=[(b"avro.schema",schema.encode())]+([(b"avro.codec",b"null")] if codec else [])
    raw=b"Obj\x01"+long(len(meta))+b"".join(avbytes(k)+avbytes(v) for k,v in meta)+b"\0"+sync+b"".join(long(n)+avbytes(p)+sync for n,p in payloads)
    doc=dict(schema_json=schema,codec_declared=codec,sync_base64=b64(sync),blocks=[dict(count=n,data_base64=b64(p)) for n,p in payloads])
    check(loom,dict(document=doc),dict(document=doc,data=b64(raw)))
 check(loom,dict(document={**doc,"blocks":[dict(count=0,data_base64="")]}),reject=True)
 read="loom 1; formula saved; input data:string; let v=file.decode_avro_object_container_blocks@1.0.0(data=$inputs.data); output value=$steps.v;"
 for bad in [raw[:-1],raw[:-1]+bytes([raw[-1]^1]),raw[:4]+bytes([0x84,0])+raw[5:]]:check(read,dict(data=b64(bad)),reject=True)
print("PASS six exact and ten whole refusals both DSL across six actual container codecs")
