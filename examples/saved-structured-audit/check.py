"""Independent plistlib and literal saved-format oracles, synthetic inputs."""
import base64,hashlib,json,plistlib,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="structured-proof-") as tmp:
    root=Path(tmp)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(loom,port,value,want=None,reject=False):
        p=root/"flow.loom";p.write_text(loom,encoding="utf8")
        j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=root/"input.json";i.write_text(json.dumps({port:value},ensure_ascii=False),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr;return None
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a.stdout,a.stderr,b.stderr)
        result=json.loads(a.stdout)
        if want is not None:assert result==want,(result,want)
        return result
    def atom(name,port,typ,value,want=None,reject=False):
        return check(f"loom 1;\nformula saved;\ninput {port}:{typ};\nlet v={name}@1.0.0({port}=$inputs.{port});\noutput value=$steps.v;\n",port,value,None if want is None else {"value":want},reject)
    def typed(x):
        if x is None:k,v="null",None
        elif isinstance(x,bool):k,v="bool",x
        elif isinstance(x,int):k,v="int",x
        elif isinstance(x,str):k,v="string",x
        elif isinstance(x,bytes):k,v="data",base64.b64encode(x).decode()
        elif isinstance(x,list):k,v="array",[typed(q) for q in x]
        elif isinstance(x,dict):k,v="dict",[dict(key=a,value=typed(b)) for a,b in x.items()]
        else:raise AssertionError(x)
        return dict(kind=k,value=v)
    fixture={"name":"🌍","values":[-2**63,2**63-1,255,True,b"\0\xff","x"]}
    source=plistlib.dumps(fixture,fmt=plistlib.FMT_BINARY,sort_keys=False)
    b64=base64.b64encode(source).decode()
    atom("file.decode_binary_plist_value","bytes_base64","string",b64,typed(fixture))
    result=atom("file.encode_binary_plist_value","value","object",typed(fixture))
    assert plistlib.loads(base64.b64decode(result["value"]))==fixture
    rt=check((here/"plist.loom").read_text(),"bytes_base64",b64)
    assert rt["value"]==typed(fixture) and rt["bytes_base64"]==result["value"]
    atom("file.decode_binary_plist_value","bytes_base64","string",base64.b64encode(source[:-1]).decode(),reject=True)
    atom("file.encode_binary_plist_value","value","object",dict(kind="dict",value=[dict(key="a",value=typed(1)),dict(key="a",value=typed(2))]),reject=True)
    bib='@Article{demo, Title={A {Nested} Title}, author="Ω", year={2026},}'
    expected=[dict(type="article",key="demo",fields=[dict(name=k,value=v) for k,v in [("title","A {Nested} Title"),("author","Ω"),("year","2026")]])]
    check((here/"bibtex.loom").read_text(),"text",bib,dict(records=expected))
    atom("file.decode_bibtex_entries","text","string",bib+'@book{demo,title={duplicate}}',reject=True)
    pairs=[(0,"SECTION"),(2,"ENTITIES"),(0,"LINE"),(10,"1.25"),(20,"-2"),(0,"ENDSEC"),(0,"EOF")]
    atom("file.decode_dxf_pairs","text","string","".join(f"{k:3d}\r\n{v}\r\n" for k,v in pairs),[dict(code=k,value=v) for k,v in pairs])
    atom("file.decode_dxf_pairs","text","string","0\nSECTION\n0\nEOF\n",reject=True)
    tokens=["1e3","0","+1","2","3","4","5","6","7"]
    atom("file.decode_touchstone_s2p","text","string","# Hz S MA R 50\n"+" ".join(tokens[:5])+"\n"+" ".join(tokens[5:]),dict(unit="HZ",parameter="S",format="MA",reference_ohms="50",rows=[dict(frequency=tokens[0],s11=tokens[1:3],s21=tokens[3:5],s12=tokens[5:7],s22=tokens[7:9])]))
    atom("file.decode_touchstone_s2p","text","string","# Hz S MA R 50\n1 2 3",reject=True)
    session=[("v","0"),("o","fixture"),("s","Synthetic"),("t","0 0"),("a","inactive")]
    desc="audio 0 RTP/AVP 0";attrs=[("a","recvonly"),("a","rtpmap:0 PCMU/8000")]
    s="".join(f"{k}={v}\n" for k,v in session)+"m="+desc+"\n"+"".join(f"{k}={v}\n" for k,v in attrs)
    fields=lambda pairs:[dict(field=k,value=v) for k,v in pairs]
    atom("file.decode_sdp_session","text","string",s,dict(session=fields(session),media=[dict(description=desc,fields=fields(attrs))]))
    atom("file.decode_sdp_session","text","string",s+"v=0\n",reject=True)
print("PASS six exact outcomes + plist round trip + six refusals both DSL")
