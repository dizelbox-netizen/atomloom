"""Independent saved RDF/M3U rows and WOFF byte/checksum oracle."""
import base64,hashlib,json,struct,subprocess,sys,tempfile,zlib
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="rdf-font-proof-") as tmp:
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
    sub=dict(kind="iri",value="urn:s");pred=dict(kind="iri",value="urn:p")
    obj=dict(kind="literal",value="Ω\n",language="el")
    rows=[dict(subject=sub,predicate=pred,object=obj),dict(subject=sub,predicate=pred,object=dict(kind="blank",value="node"))]
    nt='<urn:s> <urn:p> '+json.dumps(obj["value"],ensure_ascii=False)+'@el .\n<urn:s> <urn:p> _:node .\n'
    check((here/"triples.loom").read_text(),"text","# fixture\n"+nt,dict(records=rows,text=nt))
    atom("file.decode_ntriples_records","text","string",'<urn:s> <urn:p> "\\ud800" .\n',reject=True)
    atom("file.encode_ntriples_records","records","records",[dict(subject=obj,predicate=pred,object=sub)],reject=True)
    m3u=[dict(duration_seconds=-1,title="A,B",location="literal:one"),dict(duration_seconds=2**63-1,title="",location="literal:two")]
    ms="#EXTM3U\n"+"".join(f'#EXTINF:{r["duration_seconds"]},{r["title"]}\n{r["location"]}\n' for r in m3u)
    atom("file.decode_extended_m3u_playlist","text","string",ms.replace("\n","\r\n"),m3u)
    atom("file.encode_extended_m3u_playlist","records","records",m3u,ms)
    atom("file.decode_extended_m3u_playlist","text","string","#EXTM3U\n#EXT-X-ENDLIST\n",reject=True)
    atom("file.encode_extended_m3u_playlist","records","records",[{**m3u[0],"location":"#EXT-X-ENDLIST"}],reject=True)
    def pad(x):return x+b"\0"*((-len(x))%4)
    def b64(x):return base64.b64encode(x).decode()
    def woff(tables,compress):
        directory=b"";payload=b"";sfnt=12+16*len(tables);start=44+20*len(tables)
        for tag,data in sorted(tables):
            packed=zlib.compress(data) if compress else data
            if len(packed)>=len(data):packed=data
            checksum_data=data[:8]+b"\0"*4+data[12:] if tag==b"head" else data
            checksum=sum(x[0] for x in struct.iter_unpack(">I",pad(checksum_data)))&0xffffffff
            directory+=struct.pack(">4sIIII",tag,start+len(payload),len(packed),len(data),checksum)
            payload+=pad(packed);sfnt+=len(pad(data))
        return struct.pack(">4sIIHHIHHIIIII",b"wOFF",65536,start+len(payload),len(tables),0,sfnt,1,2,0,0,0,0,0)+directory+payload
    tables=[(b"test",b"A"*128),(b"head",b"12345678ABCDtail")]
    font=dict(flavor=65536,major=1,minor=2,tables=[dict(tag=tag.decode(),data_base64=b64(data)) for tag,data in sorted(tables)])
    compressed=woff(tables,True);uncompressed=woff(tables,False)
    check((here/"font.loom").read_text(),"bytes_base64",b64(compressed),dict(font=font,bytes_base64=b64(uncompressed)))
    corrupted=bytearray(uncompressed);corrupted[-1]^=1
    atom("file.decode_woff1_tables","bytes_base64","string",b64(corrupted),reject=True)
    atom("file.encode_woff1_tables","font","object",{**font,"tables":font["tables"]+font["tables"]},reject=True)
print("PASS six exact read/write outcomes, RDF/WOFF round trips and six whole refusals both DSL")
