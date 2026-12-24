"""Verify exact native text and portable formulas against independent synthetic vectors."""
import copy,hashlib,json,random,subprocess,sys,tempfile
from pathlib import Path
sys.dont_write_bytecode=True
from oracle import oracle,make,digest,manifest
if not __debug__ or len(sys.argv)!=3:raise SystemExit("usage: python -B check.py /absolute/path/to/atomloom EXPECTED_CLI_SHA256")
cli=Path(sys.argv[1]).resolve(strict=True)
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
src=here/"flow.loom";port=here/"flow.loom.json"
workspace=json.loads((here/"workspace.json").read_text())
assert workspace==dict(format="atomloom.studio.workspace",version=1,formula=src.read_text(),inputs=(here/"input.json").read_text())
cases=[]
for suffix in ("","-duplicate","-wrong-digest","-text-mode"):
    v=json.loads((here/f"input{suffix}.json").read_text())
    assert oracle(v)==json.loads((here/f"expected{suffix}.json").read_text())
    cases.append(v)
assert [oracle(v)["decision"] for v in cases]==["consistent","review","review","review"]
name="дом 2027.pdf";b=b"test saved document\x00\xff"
h=digest(b)
cases.extend([
    make(name,b,[(digest(b"x"),True,"unrelated"),(h,True,name)]),
    make(name,b,[]),
    make(name,b,[(h,True,"Дом 2027.pdf")]),
    make(name,b,[(h,True,name),(digest(b"x"),True,name)]),
    make(name,b,[(h,True,name),(h,False,name)]),
    make(name,b,expected_name="other"),
    make(name,b,expected_media="text/plain"),
    make("资料 📎.bin",bytes(range(256)),lang="zh-hans"),
    make("100%' + test.bin",b"",lang=""),
    # Inert display label only: this is not an approved path.
    make("../alpha",b"A",lang=""),
    make("é.bin",b"A",[(digest(b"A"),True,"e\u0301.bin")],lang="")
])
r=random.Random(1928)
for k in range(20):
    name=f"отчёт {k}.bin";raw=bytes(r.randrange(256) for _ in range(r.randrange(150)))
    h=digest(raw);es=[(h,True,name),(digest(b"unrelated"),True,f"x{k}.txt")]
    if k%5==1:es[0]=(digest(b"other"),True,name)
    if k%5==2:es.append((h,True,name))
    if k%5==3:es[0]=(h,False,name)
    if k%5==4:es=es[1:]
    r.shuffle(es)
    cases.append(make(name,raw,es,lang=""))
base=cases[0]
bad=[
    dict(base,display_name_ext_value="UTF-8''%FF"),
    dict(base,display_name_ext_value="UTF-8''%41"),
    dict(base,display_name_ext_value="UTF-8''%0A"),
    dict(base,display_name_ext_value="UTF-8'RU'x"),
    dict(base,payload_data_url="data:text/plain;base64,AB=="),
    dict(base,payload_data_url="data:text/plain,abc"),
    dict(base,payload_data_url="data:text/plain;base64,YQ==#x"),
    dict(base,payload_data_url="data:text/plain;base64,"+"A"*262144),
    dict(base,sha256_manifest="0"*64+" *x"),
    dict(base,sha256_manifest="A"*64+" *x\n"),
    dict(base,sha256_manifest="0"*64+" ?x\n"),
    dict(base,sha256_manifest="0"*64+" *bad\\name\n"),
    dict(base,sha256_manifest="0"*64+" *"+("x"*4097)+"\n"),
    dict(base,expected_media_type=17),
]
missing=copy.deepcopy(base);missing.pop("expected_display_name");bad.append(missing)
def call(*args):return subprocess.run([str(cli),*map(str,args)],stdin=subprocess.DEVNULL,capture_output=True,timeout=45)
with tempfile.TemporaryDirectory(prefix="transfer-doc-lab-") as tmp:
    p=Path(tmp)/"input.json"
    cr=call("compile-text",src)
    assert cr.returncode==0 and not cr.stderr and json.loads(cr.stdout)==json.loads(port.read_text()),(cr.stdout,cr.stderr)
    for x in cases:
        p.write_text(json.dumps(x,ensure_ascii=False));a,b=call("run-text",src,"--input",p),call("run",port,"--input",p)
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr,(a.stderr,b.stderr)
        assert a.stdout==b.stdout and json.loads(a.stdout)==oracle(x),(x,a.stdout,oracle(x))
    for x in bad:
        p.write_text(json.dumps(x,ensure_ascii=False));a,b=call("run-text",src,"--input",p),call("run",port,"--input",p)
        assert a.returncode==b.returncode==1 and not a.stdout and not b.stdout and a.stderr==b.stderr,(a.returncode,b.returncode,a.stdout,b.stdout)
print(f"PASS {len(cases)} exact cases, {len(bad)} whole refusals, text/portable semantic agreement and workspace bytes")
