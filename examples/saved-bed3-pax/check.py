"""Independent Python BED3 formatting and POSIX pax byte counting + tarfile oracle."""
import hashlib,io,json,subprocess,sys,tarfile,tempfile
from pathlib import Path
if not __debug__ or len(sys.argv)!=3:raise SystemExit("usage: python -B check.py CLI EXPECTED_SHA256")
cli=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
CAP=262144
def bed(rows):return "".join("{}\t{:d}\t{:d}\n".format(*r) for r in rows)
def br(rows):return [dict(chrom=c,start=s,end=e) for c,s,e in rows]
def pax(rows):
    result=[]
    for k,v in rows:
        tail=(" "+k+"="+v+"\n").encode("utf-8")
        for digits in range(1,7):
            total=digits+len(tail)
            if len(str(total))==digits:
                result.append(str(total).encode("ascii")+tail)
                break
        else:raise AssertionError("too many bytes")
    return b"".join(result).decode("utf-8")
def pr(rows):return [dict(key=k,value=v) for k,v in rows]
assert bed([("chr1",0,10)])=="chr1\t0\t10\n"
assert pax([("path","a"),("path","abc"),("path","дом"),("comment","")])=="9 path=a\n12 path=abc\n15 path=дом\n12 comment=\n"

# Public Python tarfile writes a real in-memory PAX header; extract only its
# declared x header body by reading the standard tar header size octal field.
buf=io.BytesIO()
with tarfile.open(fileobj=buf,mode="w",format=tarfile.PAX_FORMAT) as archive:
    info=tarfile.TarInfo("synthetic")
    info.pax_headers={"comment":"дом","vendor.example":"alpha=beta"}
    archive.addfile(info)
raw=buf.getvalue()
assert raw[156:157]==b"x"
n=int(raw[124:136].rstrip(b"\0 "),8)
generated=raw[512:512+n].decode("utf-8")
tarrows=[("comment","дом"),("vendor.example","alpha=beta")]
assert generated==pax(tarrows),(generated,pax(tarrows))
exact=refusals=0
with tempfile.TemporaryDirectory(prefix="saved48-proof-") as tmp:
    p=Path(tmp);root=p/"flow.loom";portable=p/"flow.json";inp=p/"input.json"
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30,stdin=subprocess.DEVNULL)
    def check(loom,inputs,want=None,reject=False):
        global exact,refusals
        root.write_text(loom);c=call("compile-text",root);assert c.returncode==0 and not c.stderr,c.stderr;portable.write_bytes(c.stdout)
        inp.write_text(json.dumps(inputs,ensure_ascii=False));a,b=call("run-text",root,"--input",inp),call("run",portable,"--input",inp)
        if reject:
            assert a.returncode==b.returncode==1 and not a.stdout and not b.stdout and a.stderr==b.stderr,(a,b);refusals+=1
        else:
            assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a,b,want);exact+=1
    def reader(name):return f"loom 1; formula saved; input text:string; let v=file.decode_{name}@1.0.0(text=$inputs.text); output value=$steps.v;"
    f=(here/"bed3.loom").read_text();maximum=(1<<63)-1
    for v in [[],[("chr1",0,10),("chr1",10,20),("chrX",7,9)], [("chr1",5,15),("chr1",0,10),("chr1",5,15)], [("scaffold_1.0:2",maximum-1,maximum)], [("a",0,1)]*4096]:
        check(f,dict(rows=br(v)),dict(rows=br(v),text=bed(v)))
    read=reader("bed3_intervals_int")
    for bad in ["chr1\t0\t10","chr1\t0\t0\n","chr1\t10\t9\n","chr1\t-1\t1\n","chr1\t01\t10\n","chr1\t+1\t10\n","chr1\t1e0\t10\n",f"chr1\t0\t{maximum+1}\n","chr1\t0\t10\r\n","chr1 0 10\n","chr1\t0\t10\tx\n","é\t0\t10\n",bed([("a",0,1)]*4097),bed([("x"*256,0,1)]*1024)]:
        check(read,dict(text=bad),reject=True)
    for bad in [br([("chr1",-1,0)]),br([("chr1",10,10)]),br([("a",0,1)]*4097),br([("x"*256,0,1)]*1024),[dict(chrom="a",start=0,end=1,extra=0)],[dict(chrom="a",start=True,end=1)]]:
        check(f,dict(rows=bad),reject=True)
    f=(here/"pax.loom").read_text()
    # 6 digits + one space + key + '=' + value + newline exactly 262144 bytes.
    cap_value="x"*(CAP-10)
    assert len(pax([("a",cap_value)]).encode())==CAP
    for v in [[],[("path","a"),("path","abc"),("path","дом"),("comment","")],tarrows,[("a","x"*k) for k in (0,4,5,93,94,95,992,993,994,995)], [("a","")]*4096,[("a",cap_value)]]:
        check(f,dict(records=pr(v)),dict(records=pr(v),text=pax(v)))
    read=reader("posix_pax_extended_records")
    for bad in ["010 path=a\n","10 a=xxxx\n","100 a="+("x"*93)+"\n","1000 a="+("x"*992)+"\n","10 path=a\n","11 path=a\n","10 path=a","14 path=дом\n","15 path=дом\r","10 path:a\n","5 a\n\n","0 x=y\n","-1 a=b\n","999999999999999 a=b\n",pax([("a","x\ny")]),pax([("a","\ufffd")]),pax([("a","")]*4097),pax([("a",cap_value+"x")])]:
        check(read,dict(text=bad),reject=True)
    for bad in [pr([("a b","x")]),pr([("a","\x00")]),pr([("a","\ufffd")]),pr([("a","")]*4097),pr([("a",cap_value+"x")]),[dict(key="a",value="",extra=0)]]:
        check(f,dict(records=bad),reject=True)
print(f"PASS {exact} exact roundtrip vectors and {refusals} whole refusals across four codecs, both DSL")
