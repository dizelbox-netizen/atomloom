"""Independent stdlib formatting oracle; no ASN.1 execution, navigation, or HTTP."""
import base64,hashlib,json,subprocess,sys,tempfile,textwrap,urllib.parse
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
CAP=262144
def b64(x):return base64.b64encode(x).decode()
def pem(v):return "".join(f"-----BEGIN {k}-----\n"+"\n".join(textwrap.wrap(b64(p),64)) + f"\n-----END {k}-----\n" for k,p in v)
def pr(v):return [dict(label=k,data_base64=b64(p)) for k,p in v]
def dataurl(t,p):return f"data:{t};base64,{b64(p)}"
def dr(t,p):return dict(media_type=t,data_base64=b64(p))
def ext(l,v):return f"UTF-8'{l}'"+urllib.parse.quote(v,safe="!#$&+-.^_`|~")
def er(l,v):return dict(language=l,value=v)
assert pem([("TEST OBJECT",b"\x30\0")])=="-----BEGIN TEST OBJECT-----\nMAA=\n-----END TEST OBJECT-----\n"
assert dataurl("application/octet-stream",bytes([0,1,255]))=="data:application/octet-stream;base64,AAH/"
assert ext("ru","дом.pdf")=="UTF-8'ru'%D0%B4%D0%BE%D0%BC.pdf"
exact=refusals=0
with tempfile.TemporaryDirectory(prefix="saved46-proof-") as tmp:
    p=Path(tmp);root=p/"flow.loom";portable=p/"flow.json";inp=p/"input.json"
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=20,stdin=subprocess.DEVNULL)
    def check(loom,inputs,want=None,reject=False):
        global exact,refusals
        root.write_text(loom);c=call("compile-text",root);assert c.returncode==0 and not c.stderr,c.stderr;portable.write_bytes(c.stdout)
        inp.write_text(json.dumps(inputs));a,b=call("run-text",root,"--input",inp),call("run",portable,"--input",inp)
        if reject:
            assert a.returncode==b.returncode==1 and not a.stdout and not b.stdout and a.stderr==b.stderr,(a,b);refusals+=1
        else:
            assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a,b,want);exact+=1
    def reader(name):return f"loom 1; formula saved; input text:string; let v=file.decode_{name}@1.0.0(text=$inputs.text); output value=$steps.v;"
    # Compute maximum payload fitting canonical PEM textual cap, not merely raw bytes.
    name="TEST OBJECT"
    def plen(n):
        b=4*((n+2)//3)
        return len(f"-----BEGIN {name}-----\n-----END {name}-----\n")+b+(b+63)//64
    lo,hi=1,CAP
    while lo<hi:
        mid=(lo+hi+1)//2
        if plen(mid)<=CAP:lo=mid
        else:hi=mid-1
    limit=lo
    f=(here/"pem.loom").read_text()
    for v in [[],[(name,b"\x30\0")],[(name,bytes(47)),("ANOTHER-LABEL",bytes(48)),(name,bytes(49))],[(name,bytes(range(256)))],[(name,bytes(limit))]]:
        o=pr(v);check(f,dict(blocks=o),dict(blocks=o,text=pem(v)))
    s=pem([(name,b"abc")]);read=reader("rfc7468_textual_blocks")
    for bad in [s[:-1],s.replace("END TEST","END BAD"),"preamble\n"+s,s+"\n",s.replace("\n","\r\n"),s.replace("YWJj","YW\nJj"),s.replace("YWJj","YR=="),pem([(name,bytes(limit+1))]),pem([("A",b"x")]*4097),"-----BEGIN A-----\n-----END A-----\n"]:
        check(read,dict(text=bad),reject=True)
    for bad in [pr([("A--B",b"x")]),pr([("A",b"")]),pr([(name,bytes(limit+1))]),[dict(label="A",data_base64="AA==",extra=0)]]:
        check(f,dict(blocks=bad),reject=True)
    f=(here/"dataurl.loom").read_text()
    prefix=len(dataurl("text/plain",b""));limit=((CAP-prefix)//4)*3
    for t,v in [("text/plain",b""),("application/octet-stream",bytes(range(256))),("image/svg+xml",b"<svg/>"),("text/plain",bytes(limit))]:
        check(f,dict(document=dr(t,v)),dict(document=dr(t,v),text=dataurl(t,v)))
    read=reader("rfc2397_base64_data_url")
    for bad in ["data:,abc","data:text/plain,abc","DATA:text/plain;base64,YQ==","data:Text/plain;base64,YQ==","data:text/plain;charset=utf-8;base64,YQ==","data:text/plain;base64,YR==","data:text/plain;base64,YQ%3D%3D","data:text/plain;base64,YQ==#frag",dataurl("text/plain",bytes(limit+1))]:
        check(read,dict(text=bad),reject=True)
    for bad in [dr("text/",b"a"),dr("text/pl ain",b""),dr("text/plain",bytes(limit+1)),dict(media_type="text/plain",data_base64="AA",extra=0)]:
        check(f,dict(document=bad),reject=True)
    f=(here/"extvalue.loom").read_text()
    for lang,v in [("",""),("ru","дом.pdf"),("en-us","report 100%+.txt"),("","!#$&+-.^_`|~*'"),("zh-hans","资料 📎"),("","a"*(CAP-7))]:
        check(f,dict(document=er(lang,v)),dict(document=er(lang,v),text=ext(lang,v)))
    read=reader("rfc8187_ext_value_utf8")
    for bad in ["utf-8''abc","UTF-8'RU'abc","UTF-8'a'abc","UTF-8''%C0%AF","UTF-8''%ff","UTF-8''%41","UTF-8''%","UTF-8''%0A","UTF-8''%EF%BF%BD","UTF-8''é","UTF-8''a b","UTF-8''a*b","UTF-8''a'b",ext("","a"*(CAP-6))]:
        check(read,dict(text=bad),reject=True)
    for bad in [er("en--us","x"),er("ru","\x00"),er("","\ufffd"),er("","a"*(CAP-6)),er("","é"*(CAP//2)),dict(language="",value="",extra=0)]:
        check(f,dict(document=bad),reject=True)
print(f"PASS {exact} exact roundtrip vectors and {refusals} whole refusals across six codecs, both DSL")
