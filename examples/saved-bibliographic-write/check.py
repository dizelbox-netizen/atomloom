"""Independent exact-byte serializers plus decoder round trips, synthetic only."""
import base64,hashlib,json,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="bib-write-proof-") as tmp:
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
    def roundtrip(encode,decode,port,typ,value,want,decode_port="text"):
        loom=f"loom 1;\nformula saved;\ninput {port}:{typ};\nlet encoded={encode}@1.0.0({port}=$inputs.{port});\nlet decoded={decode}@1.0.0({decode_port}=$steps.encoded);\noutput decoded=$steps.decoded;\n"
        check(loom,port,value,dict(decoded=want))
    ris=[dict(type="BOOK",fields=[dict(tag=k,value=v) for k,v in [("TI","Ω"),("AU","A"),("AU","B")]])]
    expected="".join("TY  - "+r["type"]+"\n"+"".join(f'{f["tag"]}  - {f["value"]}\n' for f in r["fields"])+"ER  - \n" for r in ris)
    check((here/"ris.loom").read_text(),"records",ris,dict(text=expected))
    atom("file.encode_ris_records","records","records",[dict(type="BOOK",fields=[dict(tag="TI",value="a\nb")])],reject=True)
    roundtrip("file.encode_ris_records","file.decode_ris_records","records","records",ris,ris)
    svm=[dict(label="-1",features=[dict(index=i,value=v) for i,v in [(1,"0.0"),(2**63-1,"+1e-8")]])]
    expected="".join(r["label"]+"".join(f' {f["index"]}:{f["value"]}' for f in r["features"])+"\n" for r in svm)
    atom("file.encode_libsvm_sparse_rows","rows","records",svm,expected)
    atom("file.encode_libsvm_sparse_rows","rows","records",[dict(label="1",features=list(reversed(svm[0]["features"])))],reject=True)
    roundtrip("file.encode_libsvm_sparse_rows","file.decode_libsvm_sparse_rows","rows","records",svm,svm)
    dataset=dict(relation="demo",attributes=[dict(name="n",kind="numeric",values=[]),dict(name="kind",kind="nominal",values=["A","B"])],rows=[dict(n="+1e3",kind="A"),dict(n=None,kind="B")])
    expected="@relation demo\n@attribute n numeric\n@attribute kind {A,B}\n@data\n+1e3,A\n?,B\n"
    atom("file.encode_arff_dense_records","dataset","object",dataset,expected)
    bad={**dataset,"rows":[dict(n=1,kind="A")]}
    atom("file.encode_arff_dense_records","dataset","object",bad,reject=True)
    roundtrip("file.encode_arff_dense_records","file.decode_arff_dense_records","dataset","object",dataset,dataset)
    po=[dict(context="panel",id="Close",translation="Закрыть\n")]
    r=po[0];expected="msgctxt "+json.dumps(r["context"],ensure_ascii=False)+"\nmsgid "+json.dumps(r["id"],ensure_ascii=False)+"\nmsgstr "+json.dumps(r["translation"],ensure_ascii=False)+"\n\n"
    atom("file.encode_gettext_singular_catalog","records","records",po,expected)
    atom("file.encode_gettext_singular_catalog","records","records",po+po,reject=True)
    roundtrip("file.encode_gettext_singular_catalog","file.decode_gettext_singular_catalog","records","records",po,po)
    fields=[("001",b"42"),("245",b"10\x1faA")]
    dirbytes=b"";payload=b"";rows=[]
    for tag,data in fields:
        offset=len(payload);length=len(data)+1;dirbytes+=f"{tag}{length:04d}{offset:05d}".encode();payload+=data+b"\x1e"
        rows.append(dict(tag=tag,data_base64=base64.b64encode(data).decode(),offset=offset,length=length))
    base=24+len(dirbytes)+1;length=base+len(payload)+1
    leader=f"{length:05d}nam a22{base:05d}   4500"
    b64=base64.b64encode(leader.encode()+dirbytes+b"\x1e"+payload+b"\x1d").decode()
    raw=[dict(leader="00000nam a2200000   4500",fields=[dict(tag=f["tag"],data_base64=f["data_base64"]) for f in rows])]
    check((here/"marc.loom").read_text(),"records",raw,dict(bytes_base64=b64))
    bad=[dict(leader=raw[0]["leader"],fields=[dict(tag="001",data_base64="Hg==")])]
    atom("file.encode_marc21_records","records","records",bad,reject=True)
    roundtrip("file.encode_marc21_records","file.decode_marc21_directory","records","records",raw,[dict(leader=leader,fields=rows)],"bytes_base64")
    pls=[dict(index=1,file="literal:one",length=2**63-1),dict(index=2,file="literal:two",title="Two")]
    expected="[playlist]\nFile1=literal:one\nLength1=9223372036854775807\nFile2=literal:two\nTitle2=Two\nNumberOfEntries=2\nVersion=2\n"
    atom("file.encode_pls_playlist","records","records",pls,expected)
    atom("file.encode_pls_playlist","records","records",list(reversed(pls)),reject=True)
    roundtrip("file.encode_pls_playlist","file.decode_pls_playlist","records","records",pls,pls)
print("PASS 6 exact byte outputs +6 round trips +6 refusals both DSL")
