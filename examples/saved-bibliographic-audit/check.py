"""Independent synthetic interchange fixtures; no external actions."""
import base64,hashlib,json,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="bib-proof-") as tmp:
    root=Path(tmp)
    def call(*args): return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(loom,port,source,want=None,reject=False):
        p=root/"flow.loom";p.write_text(loom,encoding="utf8")
        j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=root/"input.json";i.write_text(json.dumps({port:source},ensure_ascii=False),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
        else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
    def atom(name,source,want=None,reject=False,port="text"):
        check(f"loom 1;\nformula saved;\ninput {port}:string;\nlet v={name}@1.0.0({port}=$inputs.{port});\noutput value=$steps.v;\n",port,source,{"value":want},reject)
    fields=[("TI","Unicode Ω"),("AU","A"),("AU","B")]
    ris="TY  - BOOK\r\n"+"".join(f"{k}  - {v}\r\n" for k,v in fields)+"ER  - \r\n"
    check((here/"ris.loom").read_text(),"text",ris,dict(records=[dict(type="BOOK",fields=[dict(tag=k,value=v) for k,v in fields])]))
    check((here/"ris.loom").read_text(),"text",ris[:-8],reject=True)
    indexes=[1,12,2**63-1];values=["+0","1e-99","-.3"]
    svm="-1 "+" ".join(f"{i}:{v}" for i,v in zip(indexes,values))
    atom("file.decode_libsvm_sparse_rows",svm,[dict(label="-1",features=[dict(index=i,value=v) for i,v in zip(indexes,values)])])
    atom("file.decode_libsvm_sparse_rows","0 3:1 1:2",reject=True)
    arff="@relation sample\n@attribute n numeric\n@attribute category {A,B}\n@data\n?,A\n+1e3,B\n"
    want=dict(relation="sample",attributes=[dict(name="n",kind="numeric",values=[]),dict(name="category",kind="nominal",values=["A","B"])],rows=[dict(n=None,category="A"),dict(n="+1e3",category="B")])
    check((here/"arff.loom").read_text(),"text",arff,dict(dataset=want))
    check((here/"arff.loom").read_text(),"text",arff+"1,C\n",reject=True)
    s="msgctxt "+json.dumps("panel")+"\nmsgid "+json.dumps("Close")+"\nmsgstr "+json.dumps("Закрыть",ensure_ascii=False)+"\n"
    atom("file.decode_gettext_singular_catalog",s,[dict(context="panel",id="Close",translation="Закрыть")])
    atom("file.decode_gettext_singular_catalog",'msgid "x"\nmsgstr "\\ud800"\n',reject=True)
    data=[("001",b"42"),("245",b"10\x1faA\x1fbB")]
    directory=b"";payload=b"";expected=[]
    for tag,value in data:
        offset=len(payload);length=len(value)+1
        directory+=f"{tag}{length:04d}{offset:05d}".encode()
        payload+=value+b"\x1e"
        expected.append(dict(tag=tag,offset=offset,length=length,data_base64=base64.b64encode(value).decode()))
    base=24+len(directory)+1;length=base+len(payload)+1
    leader=f"{length:05d}nam a22{base:05d}   4500"
    record=leader.encode()+directory+b"\x1e"+payload+b"\x1d"
    assert len(record)==length
    atom("file.decode_marc21_directory",base64.b64encode(record).decode(),[dict(leader=leader,fields=expected)],port="bytes_base64")
    atom("file.decode_marc21_directory",base64.b64encode(record[:-1]).decode(),reject=True,port="bytes_base64")
    pls="[playlist]\nLength2=9223372036854775807\nFile2=literal:two\nFile1=literal:one\nTitle1=One\nVersion=2\nNumberOfEntries=2\n"
    atom("file.decode_pls_playlist",pls,[dict(index=1,file="literal:one",title="One"),dict(index=2,file="literal:two",length=2**63-1)])
    atom("file.decode_pls_playlist",pls+"Title1=duplicate\n",reject=True)
print("PASS 6 exact and 6 refusals both DSL")
