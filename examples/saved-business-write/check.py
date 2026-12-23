"""Independent synthetic saved-business exact text + decoder roundtrip oracle."""
import base64,decimal,hashlib,json,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="business-write-proof-") as tmp:
    root=Path(tmp)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(loom,port,value,want=None,reject=False):
        p=root/"flow.loom";p.write_text(loom,encoding="utf8")
        j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=root/"input.json";i.write_text(json.dumps({port:value}),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
        else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
    def atom(name,port,typ,value,want=None,reject=False):
        check(f"loom 1;\nformula saved;\ninput {port}:{typ};\nlet v={name}@1.0.0({port}=$inputs.{port});\noutput value=$steps.v;\n",port,value,{"value":want},reject)
    def roundtrip(enc,dec,port,typ,value,text):
        check(f"loom 1;\nformula saved;\ninput {port}:{typ};\nlet t={enc}@1.0.0({port}=$inputs.{port});\nlet v={dec}@1.0.0(text=$steps.t);\noutput text=$steps.t;\noutput value=$steps.v;\n",port,value,dict(text=text,value=value))
    edi=dict(component=":",element="|",decimal=",",release="!",terminator=";",segments=[dict(tag="UNH",elements=[["A|B","C:D"],["!,"]])])
    special=":|,!;"
    escape=lambda s:"".join(("!" if c in special else "")+c for c in s)
    et="UNA:|,! ;"+"".join(r["tag"]+"".join("|"+":".join(map(escape,x)) for x in r["elements"])+";" for r in edi["segments"])
    check((here/"edifact.loom").read_text(),"document",edi,dict(text=et,document=edi))
    atom("file.encode_edifact_segments","document","object",{**edi,"component":"|"},reject=True)
    xs=["00"," "*10,"00"," "*10,"ZZ","SENDER".ljust(15),"ZZ","RECEIVER".ljust(15),"260101","1200","^","00501","000000001","0","P",":"]
    x12=dict(element="*",repetition="^",component=":",terminator="~",segments=[dict(tag="ISA",elements=xs),dict(tag="GS",elements=["AA","BB"]),dict(tag="IEA",elements=["1","000000001"])])
    xt="".join(r["tag"]+"*"+"*".join(r["elements"])+"~" for r in x12["segments"])
    roundtrip("file.encode_x12_interchange","file.decode_x12_interchange","document","object",x12,xt)
    atom("file.encode_x12_interchange","document","object",{**x12,"segments":[x12["segments"][0],dict(tag="IEA",elements=["a*b"])]},reject=True)
    qif=[dict(ordinal=0,date="2024-02-29",amount_minor=-2**63,memo="fixture"),dict(ordinal=1,date="2026-01-01",amount_minor=2**63-1)]
    qt="!Type:Bank\n"+"".join(f'D{r["date"]}\nT{decimal.Decimal(r["amount_minor"])/100:.2f}\n'+("M"+r["memo"]+"\n" if "memo" in r else "")+"^\n" for r in qif)
    roundtrip("file.encode_qif_bank_records","file.decode_qif_bank_records","records","records",qif,qt)
    atom("file.encode_qif_bank_records","records","records",[{**qif[0],"date":"2023-02-29"}],reject=True)
    blob=base64.b64encode(b"\0\xff").decode()
    ldif=[dict(dn="cn=fixture",attributes=[dict(name="cn",value="fixture"),dict(name="blob",value=dict(bytes_base64=blob))])]
    lt="version: 1\n\ndn: cn=fixture\ncn: fixture\nblob:: "+blob+"\n\n"
    check((here/"ldif.loom").read_text(),"records",ldif,dict(text=lt,records=ldif))
    atom("file.encode_ldif_records","records","records",[dict(dn="cn=fixture",attributes=[dict(name="changetype",value="add")])],reject=True)
    fasta=[dict(id="fixture",description="literal",sequence="AcGt-N")]
    roundtrip("file.encode_fasta_records","file.decode_fasta_records","records","records",fasta,">fixture literal\nAcGt-N\n")
    atom("file.encode_fasta_records","records","records",[{**fasta[0],"sequence":"A C"}],reject=True)
    fastq=[dict(id="fixture",description="literal",sequence="AcGt",quality="!#~I")]
    roundtrip("file.encode_fastq_records","file.decode_fastq_records","records","records",fastq,"@fixture literal\nAcGt\n+\n!#~I\n")
    atom("file.encode_fastq_records","records","records",[{**fastq[0],"quality":"!"}],reject=True)
print("PASS six exact serializers and six decoder round trips plus six full refusals both DSL")
