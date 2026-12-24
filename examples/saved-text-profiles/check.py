"""Independent Python TOML parser and literal table/graph source oracle."""
import hashlib,json,subprocess,sys,tempfile,tomllib
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="text-profiles-proof-") as tmp:
    root=Path(tmp)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(loom,port,value,want=None,reject=False):
        p=root/"flow.loom";p.write_text(loom,encoding="utf8")
        j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=root/"input.json";i.write_text(json.dumps({port:value},ensure_ascii=False),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr;return
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout,(a.stdout,a.stderr,b.stderr)
        result=json.loads(a.stdout)
        assert result==want,(result,want)
    def atom(name,port,typ,value,want=None,reject=False):
        check(f"loom 1;\nformula saved;\ninput {port}:{typ};\nlet v={name}@1.0.0({port}=$inputs.{port});\noutput value=$steps.v;\n",port,value,{"value":want},reject)
    src='maximum = 9223372036854775807 # synthetic\nminimum = -9223372036854775808\n[section]\nflag = true\nlist = ["Ω", 1, false]\n'
    parsed=tomllib.loads(src)
    sections=[dict(name="",entries=[dict(key=k,value=v) for k,v in parsed.items() if not isinstance(v,dict)])]+[dict(name=k,entries=[dict(key=a,value=b) for a,b in v.items()]) for k,v in parsed.items() if isinstance(v,dict)]
    canonical="maximum = 9223372036854775807\nminimum = -9223372036854775808\n\n[section]\nflag = true\nlist = [\"Ω\",1,false]\n"
    assert tomllib.loads(canonical)==parsed
    check((here/"toml.loom").read_text(),"text",src,dict(sections=sections,text=canonical))
    atom("file.decode_toml_scalar_sections","text","string","x = 1\nx = 2",reject=True)
    atom("file.encode_toml_scalar_sections","sections","records",[dict(name="",entries=[dict(key="x",value=None)])],reject=True)
    tab=dict(headers=["A","B","C"],alignments=["left","none","right"],rows=[["x|y","a\\b",""],["Ω","0","false"]])
    escape=lambda s:s.replace("\\","\\\\").replace("|","\\|")
    lines=[tab["headers"],[":---","---","---:"]]+tab["rows"]
    text="".join("| "+" | ".join(map(escape,row))+" |\n" for row in lines)
    atom("file.decode_markdown_pipe_table","text","string",text.replace("\n","\r\n"),tab)
    atom("file.encode_markdown_pipe_table","table","object",tab,text)
    atom("file.decode_markdown_pipe_table","text","string","| A | B |\n| --- | --- |\n| x |\n",reject=True)
    atom("file.encode_markdown_pipe_table","table","object",{**tab,"rows":[["x"]]},reject=True)
    graph=dict(name="demo",nodes=[dict(id="a",label='A "quote"'),dict(id="b")],edges=[dict(from_="a",to="b",label="Ω")])
    graph["edges"][0]["from"]=graph["edges"][0].pop("from_")
    dot='digraph demo { a [label="A \\"quote\\""]; b; a -> b [label="Ω"]; }'
    canonical='digraph demo {\n  a [label="A \\"quote\\""];\n  b;\n  a -> b [label="Ω"];\n}\n'
    check((here/"dot.loom").read_text(),"text",dot,dict(graph=graph,text=canonical))
    atom("file.decode_dot_directed_graph","text","string","digraph demo { a; a -> b; }",reject=True)
    atom("file.encode_dot_directed_graph","graph","object",{**graph,"nodes":[graph["nodes"][0]]},reject=True)
print("PASS six exact source/typed outcomes and six whole refusals both DSL")
