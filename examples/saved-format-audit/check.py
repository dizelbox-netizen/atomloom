"""Independent byte fixtures/oracle for saved-format profiles; no file extraction."""
import base64,hashlib,io,json,struct,subprocess,sys,tarfile,tempfile,zlib
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
b64=lambda b:base64.b64encode(b).decode()
with tempfile.TemporaryDirectory(prefix="format-audit-proof-") as d:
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
    stream=io.BytesIO()
    files={"z.txt":b"\x00\xff","a.txt":b"alpha"}
    with tarfile.open(fileobj=stream,mode="w",format=tarfile.USTAR_FORMAT) as t:
        for name,raw in files.items():
            info=tarfile.TarInfo(name);info.size=len(raw);t.addfile(info,io.BytesIO(raw))
    tar=stream.getvalue()
    manifest=[dict(path=k,kind="file",bytes=len(v),sha256=hashlib.sha256(v).hexdigest()) for k,v in sorted(files.items())]
    check((here/"tar.loom").read_text(),tar,dict(manifest=manifest,count=2))
    check((here/"tar.loom").read_text(),tar+b"x",reject=True)
    raw=b"\x00\xff"+b"hello"*20;compressed=zlib.compress(raw)
    atom("archive.zlib_decode_bytes",compressed,b64(raw))
    atom("archive.zlib_decode_bytes",compressed+compressed,reject=True)
    parts=[(b"IHDR",struct.pack(">IIBBBBB",1,1,8,0,0,0,0)),(b"IDAT",zlib.compress(b"\0\0")),(b"IEND",b"")]
    png=b"\x89PNG\r\n\x1a\n";rows=[]
    for typ,data in parts:
        crc=zlib.crc32(typ+data);rows.append(dict(type=typ.decode(),offset=len(png),bytes=len(data),crc32=crc))
        png+=struct.pack(">I",len(data))+typ+data+struct.pack(">I",crc)
    check((here/"png.loom").read_text(),png,dict(chunks=rows,count=3))
    check((here/"png.loom").read_text(),png[:-1]+bytes([png[-1]^1]),reject=True)
    sq=bytearray(512);sq[:16]=b"SQLite format 3\0";sq[16:24]=bytes([2,0,1,1,0,64,32,32]);struct.pack_into(">II",sq,24,3,1);struct.pack_into(">I",sq,92,3)
    atom("file.inspect_sqlite_header",sq,dict(page_size=512,actual_pages=1,declared_pages=1,declared_size_current=True,write_version=1,read_version=1,reserved_bytes=0,schema_format=0,text_encoding=0,user_version=0,application_id=0))
    sq[31]=2;atom("file.inspect_sqlite_header",sq,reject=True)
    body=b"DATA"+struct.pack("<I",3)+b"abc\0"
    riff=b"RIFF"+struct.pack("<I",len(body)+4)+b"TEST"+body
    atom("file.inspect_riff_chunks",riff,dict(form="TEST",bytes=len(riff),chunks=[dict(id="DATA",offset=12,bytes=3,padding=1)]))
    atom("file.inspect_riff_chunks",riff[:-1]+b"x",reject=True)
    data=b"abc\0";checksum=int.from_bytes(data,"big")
    sf=struct.pack(">4sHHHH4sIII",b"OTTO",1,16,0,0,b"name",checksum,28,3)+data
    atom("file.inspect_sfnt_tables",sf,dict(format="opentype",tables=[dict(tag="name",offset=28,bytes=3,declared_checksum=checksum,computed_checksum=checksum,matches=True)]))
    atom("file.inspect_sfnt_tables",sf[:-1]+b"x",reject=True)
print("PASS 6 exact and 6 refusals, both DSL forms")
