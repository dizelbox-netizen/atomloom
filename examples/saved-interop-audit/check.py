"""Independent sparse coordinate, binary MO and WARC byte oracles."""
import base64,hashlib,json,struct,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="interop-proof-") as tmp:
    root=Path(tmp)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(loom,port,value,want=None,reject=False):
        p=root/"flow.loom";p.write_text(loom,encoding="utf8")
        j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=root/"input.json";i.write_text(json.dumps({port:value},ensure_ascii=False),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
        else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
    def atom(name,port,typ,value,want=None,reject=False):
        check(f"loom 1;\nformula saved;\ninput {port}:{typ};\nlet v={name}@1.0.0({port}=$inputs.{port});\noutput value=$steps.v;\n",port,value,{"value":want},reject)
    def b64(b):return base64.b64encode(b).decode()
    triplets=[(2,2,-2**63),(1,1,0),(2,2,2**63-1)]
    matrix=dict(rows=2,columns=2,entries=[dict(row=a,column=b,value=c) for a,b,c in triplets])
    canonical="%%MatrixMarket matrix coordinate integer general\n2 2 3\n"+"".join("%d %d %d\n"%x for x in triplets)
    source=canonical.replace("2 2 3","% fixture\n2 2 3").replace("\n","\r\n")
    check((here/"matrix.loom").read_text(),"text",source,dict(matrix=matrix,text=canonical))
    atom("file.decode_matrix_market_integer_coordinates","text","string",canonical.replace("2 2 3","2 2 2"),reject=True)
    atom("file.encode_matrix_market_integer_coordinates","matrix","object",{**matrix,"rows":1},reject=True)
    for endian,fmt in [("little","<"),("big",">")]:
        entries=[dict(id="Ω",translation="omega"),dict(id="",translation="header\n"),dict(id="a",translation="α")]
        ordered=sorted(entries,key=lambda row:row["id"].encode())
        ids=[r["id"].encode() for r in ordered];vs=[r["translation"].encode() for r in ordered];n=len(ids)
        payload=b"";tables=[]
        for group in [ids,vs]:
            for s in group:
                tables.append(struct.pack(fmt+"II",len(s),28+16*n+len(payload)));payload+=s+b"\0"
        raw=struct.pack(fmt+"7I",0x950412de,0,n,28,28+8*n,0,0)+b"".join(tables)+payload
        atom("file.encode_gnu_mo_catalog","catalog","object",dict(endian=endian,entries=entries),b64(raw))
        atom("file.decode_gnu_mo_catalog","bytes_base64","string",b64(raw),dict(endian=endian,entries=ordered))
        damaged=raw[:28]+struct.pack(fmt+"II",1,28)+raw[36:]
        atom("file.decode_gnu_mo_catalog","bytes_base64","string",b64(damaged),reject=True)
        atom("file.encode_gnu_mo_catalog","catalog","object",dict(endian=endian,entries=entries+entries),reject=True)
    body=b"\0\xff\r\n\r\nWARC/1.1"
    headers=[("WARC-Type","resource"),("WARC-Record-ID","<urn:uuid:synthetic>"),("WARC-Date","2026-01-01T00:00:00Z"),("Content-Length",str(len(body)))]
    raw=b"WARC/1.1\r\n"+b"".join((k+": "+v+"\r\n").encode() for k,v in headers)+b"\r\n"+body+b"\r\n\r\n"
    rows=[dict(version="WARC/1.1",headers=[dict(name=k,value=v) for k,v in headers],body_base64=b64(body))]
    check((here/"warc.loom").read_text(),"bytes_base64",b64(raw),dict(records=rows,bytes_base64=b64(raw)))
    atom("file.decode_warc_records","bytes_base64","string",b64(raw[:-1]),reject=True)
    atom("file.encode_warc_records","records","records",[{**rows[0],"body_base64":""}],reject=True)
print("PASS matrix and WARC exact round trips, 4 MO exact byte outcomes +8 whole refusals both DSL")
