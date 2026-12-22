"""Independent Python USTAR interchange, exact native bytes and refusal controls."""
from base64 import b64decode,b64encode
from io import BytesIO
import json
from pathlib import Path
import subprocess
import sys
import tarfile
from tempfile import TemporaryDirectory

HERE=Path(__file__).resolve().parent
PAYLOADS={"samples/demo.bin":bytes([0,255,152,16]),"note.txt":"Ёж\n".encode(),"empty.bin":b""}


def wire(raw):
    return b64encode(raw).decode("ascii")


def unbox(text):
    raw=b64decode(text,validate=True)
    assert wire(raw)==text
    return raw


def fixture(entries):
    raw=BytesIO()
    with tarfile.open(fileobj=raw,mode="w",format=tarfile.USTAR_FORMAT) as out:
        for name,data,kind in entries:
            item=tarfile.TarInfo(name)
            item.type=kind
            if kind==tarfile.SYMTYPE:
                item.linkname="inert-target"
            item.size=len(data)
            item.mode=0o644
            out.addfile(item,BytesIO(data))
    return raw.getvalue()


def sample():
    return dict(entries=[dict(name=n,data=wire(v)) for n,v in PAYLOADS.items()],path="samples/demo.bin")


def inspect_archive(raw):
    with tarfile.open(fileobj=BytesIO(raw),mode="r:") as a:
        seen={}
        for entry in a:
            assert entry.isreg() and entry.mode==0o644 and entry.mtime==0
            assert entry.uid==entry.gid==0 and not entry.pax_headers
            seen[entry.name]=a.extractfile(entry).read()
        assert list(seen)==list(PAYLOADS) and seen==PAYLOADS
    assert raw[-1024:]==bytes(1024)


def verify(binary,scratch):
    inputs=scratch/"input.json"
    names=("flow","read")
    portable={name:scratch/(name+".json") for name in names}

    def cli(*args,denied=False):
        p=subprocess.run([binary,*args],cwd=scratch,stdin=subprocess.DEVNULL,capture_output=True,timeout=20)
        if denied:
            assert p.returncode==1 and not p.stdout,"refusal emitted partial bytes"
        else:
            assert p.returncode==0 and not p.stderr,"unexpected USTAR operation failure"
        return p.stdout

    for name in names:
        portable[name].write_bytes(cli("compile-text",HERE/(name+".loom")))

    def run(name,data,denied=False):
        inputs.write_text(json.dumps(data),encoding="utf8")
        a=cli("run-text",HERE/(name+".loom"),"--input",inputs,denied=denied)
        b=cli("run",portable[name],"--input",inputs,denied=denied)
        assert a==b
        if not denied:
            return json.loads(a)

    text=(HERE/"input.json").read_bytes().decode()
    assert json.loads(text)==sample()
    assert json.loads((HERE/"workspace.json").read_bytes())==dict(
        format="atomloom.studio.workspace",version=1,formula=(HERE/"flow.loom").read_bytes().decode(),inputs=text)
    result=run("flow",sample())
    assert result==run("flow",sample()) and set(result)=={"archive","selected"}
    assert unbox(result["selected"])==PAYLOADS[sample()["path"]]
    inspect_archive(unbox(result["archive"]))
    external=fixture((n,v,tarfile.REGTYPE) for n,v in PAYLOADS.items())
    for n,p in PAYLOADS.items():
        assert run("read",dict(data=wire(external),path=n))==dict(selected=wire(p))

    for path in ("missing.bin","../note.txt","samples/"):
        run("read",dict(data=wire(external),path=path),denied=True)
    for malformed in (
        external[:-512]+bytes(511)+b"x",
        external[:512],
        fixture((("ok",b"x",tarfile.REGTYPE),("ok",b"y",tarfile.REGTYPE))),
        fixture((("ok",b"x",tarfile.REGTYPE),("link",b"",tarfile.SYMTYPE))),
        fixture((("ok",b"x",tarfile.REGTYPE),("huge",bytes((256<<10)+1),tarfile.REGTYPE))),
    ):
        path="samples/demo.bin" if malformed[:512]==external[:512] else ("huge" if len(malformed)>256<<10 else "ok")
        run("read",dict(data=wire(malformed),path=path),denied=True)
    data=sample()
    for tail in (dict(name="../a",data=""),dict(name="note.txt",data=""),
                 dict(name="samples",data=""),dict(name="note.txt/nested",data=""),
                 dict(name="bad",data="Zh=="),dict(name="bad",data="Zg==\n"),
                 dict(name="bad",text="literal regular text"),
                 dict(name="a"*60+"/"+ "a"*40,data="")):
        run("flow",dict(data,entries=[*data["entries"],tail]),denied=True)
    run("flow",dict(data,path="absent"),denied=True)


if __name__=="__main__":
    if sys.argv[1:]==["--oracle-only"]:
        assert json.loads((HERE/"input.json").read_bytes())==sample()
        inspect_archive(fixture((n,v,tarfile.REGTYPE) for n,v in PAYLOADS.items()))
        print("Independent synthetic USTAR fixture verified.")
    else:
        if len(sys.argv)!=2 or not Path(sys.argv[1]).is_absolute():
            raise SystemExit("usage: check.py /absolute/path/to/atomloom")
        with TemporaryDirectory(prefix="atomloom-ustar-bytes-") as directory:
            verify(Path(sys.argv[1]),Path(directory))
        print("Binary USTAR: deterministic created archive, 3 independent member reads, 17 dual no-output refusals.")
