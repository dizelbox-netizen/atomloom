"""Independent struct/text checks for synthetic legacy format serializers."""
import base64,hashlib,json,struct,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="legacy-writer-proof-") as tmp:
    root=Path(tmp)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(loom,inputs,want=None,reject=False):
        p=root/"flow.loom";p.write_text(loom,encoding="utf8")
        j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=root/"input.json";i.write_text(json.dumps(inputs,ensure_ascii=False),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
        else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
    def b64(b):return base64.b64encode(b).decode()
    fields=[dict(name="x",type="N",width=20,decimals=0),dict(name="active",type="L",width=1,decimals=0)]
    rows=[dict(ordinal=0,deleted=False,values=dict(x=-2**63,active=True)),dict(ordinal=1,deleted=True,values=dict(x=2**63-1,active=None))]
    head=bytearray(32);head[:4]=bytes([3,126,1,1]);struct.pack_into("<IHH",head,4,len(rows),97,22)
    offset=1
    for f in fields:
        d=bytearray(32);d[:len(f["name"])]=f["name"].encode();d[11]=ord(f["type"]);struct.pack_into("<I",d,12,offset);d[16:18]=bytes([f["width"],f["decimals"]]);head+=d;offset+=f["width"]
    head+=b"\r"
    for r in rows:head+=(b"*" if r["deleted"] else b" ")+f'{r["values"]["x"]:>20}'.encode()+(b"T" if r["values"]["active"] else b"?")
    raw=bytes(head)+b"\x1a"
    loom="loom 1; formula saved; input fields:records; input records:records; input updated_date:string; let b=worksheet.encode_dbf_records@1.0.0(fields=$inputs.fields,records=$inputs.records,updated_date=$inputs.updated_date); let r=worksheet.decode_dbf_records@1.0.0(data=$steps.b); output bytes_base64=$steps.b; output records=$steps.r;"
    inp=dict(fields=fields,records=rows,updated_date="2026-01-01")
    check(loom,inp,dict(bytes_base64=b64(raw),records=rows))
    check(loom,{**inp,"updated_date":"2026-02-29"},reject=True)
    cells=[dict(row=1,column=2,value='A"Ω;B'),dict(row=2,column=3,value=-2**63),dict(row=3,column=4,value=True)]
    sylk='ID;P\nC;X2;Y1;K"A""Ω;B"\nC;X3;Y2;K-9223372036854775808\nC;X4;Y3;KTRUE\nE\n'
    loom="loom 1; formula saved; input records:records; let t=worksheet.encode_sylk_cells@1.0.0(records=$inputs.records); let r=worksheet.decode_sylk_cells@1.0.0(text=$steps.t); output text=$steps.t; output records=$steps.r;"
    check(loom,dict(records=cells),dict(text=sylk,records=cells))
    check(loom,dict(records=cells+[cells[0]]),reject=True)
    text="A{🌍}\\Ω\n\t"
    rtf="{\\rtf1\\ansi A\\{"+''.join(f"\\u{v}?" for v in struct.unpack("<2h","🌍".encode("utf-16le")))+"\\}\\\\\\u937?\\par \\tab }"
    check((here/"rtf.loom").read_text(),dict(text=text),dict(rtf=rtf,text=text))
    check((here/"rtf.loom").read_text(),dict(text="x\r"),reject=True)
    def sr(kind,address,width,data):
        payload=bytes([width+len(data)+1])+address.to_bytes(width,"big")+data
        return "S"+str(kind)+(payload+bytes([255-(sum(payload)&255)])).hex().upper()+"\n"
    doc=dict(segments=[dict(address=0xffff,bytes=2,data_base64=b64(b"AB")),dict(address=0xffffffff,bytes=1,data_base64=b64(b"x"))],entry_address=1)
    srec=sr(3,0xffff,4,b"AB")+sr(3,0xffffffff,4,b"x")+sr(5,2,2,b"")+sr(7,1,4,b"")
    loom="loom 1; formula saved; input document:object; let t=file.encode_motorola_srec_segments@1.0.0(document=$inputs.document); let r=file.decode_motorola_srec_segments@1.0.0(text=$steps.t); output text=$steps.t; output document=$steps.r;"
    check(loom,dict(document=doc),dict(text=srec,document=doc))
    check(loom,dict(document={**doc,"segments":[doc["segments"][0],dict(address=0x10000,bytes=1,data_base64="QQ==")]}),reject=True)
    def pad(b):return b+bytes((-len(b))%4)
    def checksum(b):return sum(v[0] for v in struct.iter_unpack(">I",pad(b)))&0xffffffff
    tables=[(b"head",bytes(12)+b"fixture"),(b"test",b"abc")]
    font=dict(format="truetype",tables=[dict(tag=tag.decode(),data_base64=b64(data)) for tag,data in tables])
    offset=12+16*len(tables);header=struct.pack(">I4H",65536,2,32,1,0);payload=b"";head_at=offset
    for tag,data in tables:header+=struct.pack(">4sIII",tag,checksum(data),offset+len(payload),len(data));payload+=pad(data)
    raw=bytearray(header+payload);struct.pack_into(">I",raw,head_at+8,(0xb1b0afba-checksum(raw))&0xffffffff)
    check((here/"sfnt.loom").read_text(),dict(font=font),dict(font=font,bytes_base64=b64(raw)))
    atom="loom 1; formula saved; input bytes_base64:string; let v=file.decode_sfnt_table_payloads@1.0.0(bytes_base64=$inputs.bytes_base64); output value=$steps.v;"
    check(atom,dict(bytes_base64=b64(raw[:-1])),reject=True)
    check((here/"sfnt.loom").read_text(),dict(font={**font,"tables":font["tables"]+font["tables"]}),reject=True)
print("PASS exact six transformations incl roundtrips and six full refusals both DSL")
