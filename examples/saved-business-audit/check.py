"""Independent synthetic business/analytical text fixtures, no service calls."""
import base64,decimal,hashlib,json,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="business-audit-proof-") as tmp:
    root=Path(tmp)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(text,source,want=None,reject=False):
        p=root/"flow.loom";p.write_text(text,encoding="utf8")
        j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=root/"input.json";i.write_text(json.dumps({"text":source}),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
        else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
    def atom(name,source,want=None,reject=False):
        check(f"loom 1;\nformula saved;\ninput text:string;\nlet v={name}@1.0.0(text=$inputs.text);\noutput value=$steps.v;\n",source,{"value":want},reject)
    # Custom UNA separator | element, : component, comma decimal, ! release, ; terminator.
    edi="UNA:|,! ;UNH|A!|B|:C;;"
    # avoid empty tag: one real terminator after the empty component.
    edi=edi[:-1]
    want=dict(component=":",element="|",decimal=",",release="!",terminator=";",segments=[dict(tag="UNH",elements=[["A|B"],["","C"]])])
    check((here/"edifact.loom").read_text(),edi,dict(report=want))
    check((here/"edifact.loom").read_text(),edi[:-1],reject=True)
    fields=["00"," "*10,"00"," "*10,"ZZ","SENDER".ljust(15),"ZZ","RECEIVER".ljust(15),"260101","1200","^","00501","000000001","0","P",":"]
    isa="ISA*"+"*".join(fields)+"~";assert len(isa)==106
    x12=isa+"GS*AA*BB~IEA*1*000000001~"
    atom("file.decode_x12_interchange",x12,dict(element="*",repetition="^",component=":",terminator="~",segments=[dict(tag="ISA",elements=fields),dict(tag="GS",elements=["AA","BB"]),dict(tag="IEA",elements=["1","000000001"])]))
    atom("file.decode_x12_interchange",x12[:-1],reject=True)
    amount="-92233720368547758.08"
    qif=f"!Type:Bank\nD2024-02-29\nT{amount}\nMfixture\n^\n"
    atom("file.decode_qif_bank_records",qif,[dict(ordinal=0,date="2024-02-29",amount_minor=int(decimal.Decimal(amount)*100),memo="fixture")])
    atom("file.decode_qif_bank_records",qif.replace(amount,"1.001"),reject=True)
    raw=base64.b64encode(b"\0\xff").decode();ldif=f"dn: cn=example\ncn: ex\n ample\nblob:: {raw}\n"
    check((here/"ldif.loom").read_text(),ldif,dict(entries=[dict(dn="cn=example",attributes=[dict(name="cn",value="example"),dict(name="blob",value=dict(bytes_base64=raw))])]))
    check((here/"ldif.loom").read_text(),ldif+"url:< file:///not-read\n",reject=True)
    fasta=">x one\nAc\nGt-N\n>x two\nTT\n"
    atom("file.decode_fasta_records",fasta,[dict(id="x",description="one",sequence="AcGt-N"),dict(id="x",description="two",sequence="TT")])
    atom("file.decode_fasta_records",fasta+">empty\n",reject=True)
    fastq="@x one\nAcGt\n+x one\n!#~I\n@y\nN\n+\n!\n"
    atom("file.decode_fastq_records",fastq,[dict(id="x",description="one",sequence="AcGt",quality="!#~I"),dict(id="y",description="",sequence="N",quality="!")])
    atom("file.decode_fastq_records",fastq.replace("+x one","+different"),reject=True)
print("PASS 6 exact and 6 refusals both DSL forms")
