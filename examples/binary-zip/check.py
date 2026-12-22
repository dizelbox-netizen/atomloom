"""Independent stdlib binary-package generator and native parity checker."""
from base64 import b64decode, b64encode
from io import BytesIO
import json
from pathlib import Path
from struct import pack
import subprocess
import sys
from tempfile import TemporaryDirectory
import warnings
from zipfile import ZipFile, ZIP_DEFLATED, ZIP_STORED
from zlib import compress, crc32

HERE = Path(__file__).resolve().parent


def png():
    def chunk(name, data):
        return pack(">I", len(data))+name+data+pack(">I",crc32(name+data))
    return (b"\x89PNG\r\n\x1a\n"+chunk(b"IHDR",pack(">IIBBBBB",1,1,8,2,0,0,0))
            +chunk(b"IDAT",compress(b"\0\xff\x00\x8f"))+chunk(b"IEND",b""))


def wire(data):
    return b64encode(data).decode("ascii")


def unbox(source):
    data=b64decode(source,validate=True)
    assert wire(data)==source
    return data


PAYLOADS={"media/pixel.png":png(),"proof.bin":b"\x00\xff\x98\x01","empty.bin":b"","note.txt":"Ё\n".encode()}


def sample():
    return dict(path="media/pixel.png",entries=[dict(name=n,data=wire(v)) for n,v in PAYLOADS.items()])


def zip_fixture(entries):
    result=BytesIO()
    with warnings.catch_warnings():
        warnings.simplefilter("ignore",UserWarning)  # deliberately generate duplicate paths as a control
        with ZipFile(result,"w") as z:
            for name,data,method in entries:
                z.writestr(name,data,compress_type=method)
    return result.getvalue()


def verify(binary, scratch, old_binary=None):
    source=HERE/"flow.loom"
    sample_input=(HERE/"input.json").read_bytes().decode()
    assert json.loads(sample_input)==sample()
    assert json.loads((HERE/"workspace.json").read_bytes())==dict(
        format="atomloom.studio.workspace",version=1,formula=source.read_bytes().decode(),inputs=sample_input)
    files=("flow","read")
    portable={name:scratch/(name+".json") for name in files}
    inp=scratch/"test.json"

    def cli(*args, denied=False, exe=binary):
        p=subprocess.run([exe,*args],cwd=scratch,stdin=subprocess.DEVNULL,capture_output=True,timeout=20)
        if denied:
            assert p.returncode==1 and not p.stdout,"refusal emitted result"
        else:
            assert p.returncode==0 and not p.stderr,"stock operation failed"
        return p.stdout

    for name in files:
        portable[name].write_bytes(cli("compile-text",HERE/(name+".loom")))

    def execute(form, data, denied=False):
        inp.write_text(json.dumps(data),encoding="utf8")
        a=cli("run-text",HERE/(form+".loom"),"--input",inp,denied=denied)
        b=cli("run",portable[form],"--input",inp,denied=denied)
        assert a==b
        if not denied:
            return json.loads(a)

    data=sample()
    made=execute("flow",data)
    assert set(made)=={"archive","selected"} and unbox(made["selected"])==PAYLOADS[data["path"]]
    assert execute("flow",data)==made
    with ZipFile(BytesIO(unbox(made["archive"]))) as z:
        assert z.namelist()==list(PAYLOADS) and z.testzip() is None and not z.comment
        for item in z.infolist():
            assert z.read(item)==PAYLOADS[item.filename]
            assert item.compress_type==ZIP_STORED and item.date_time==(1980,1,1,0,0,0)
            assert not item.extra and not item.comment and item.external_attr>>16&0o777==0o644

    foreign=zip_fixture([(n,p,ZIP_DEFLATED if n.endswith("png") else ZIP_STORED) for n,p in PAYLOADS.items()])
    for name,payload in PAYLOADS.items():
        assert execute("read",dict(data=wire(foreign),path=name))==dict(selected=wire(payload))
    for path in ("missing.bin","../note.txt","media/"):
        execute("read",dict(data=wire(foreign),path=path),denied=True)
    duplicate=zip_fixture([("x",b"A",ZIP_STORED),("x",b"B",ZIP_STORED)])
    execute("read",dict(data=wire(duplicate),path="x"),denied=True)
    wrong=bytearray(zip_fixture([("broken.bin",b"\xff",ZIP_STORED)]))
    assert int.from_bytes(wrong[14:18],"little")==crc32(b"\xff")
    central=wrong.index(b"PK\x01\x02")
    wrong[14:18]=wrong[central+16:central+20]=bytes(4)
    execute("read",dict(data=wire(wrong),path="broken.bin"),denied=True)
    huge=zip_fixture([("huge.bin",bytes((256<<10)+1),ZIP_DEFLATED)])
    execute("read",dict(data=wire(huge),path="huge.bin"),denied=True)

    for tail in (dict(name="x",data="Zh=="),dict(name="x",data="Zg==\n"),
                 dict(name="proof.bin",data=""),dict(name="media",data=""),
                 dict(name="proof.bin/nested",data=""),dict(name="../x",data=""),
                 dict(name="x",text="text")):
        execute("flow",dict(data,entries=[*data["entries"],tail]),denied=True)
    execute("flow",dict(data,path="missing.bin"),denied=True)
    utf8=dict(path="note.txt",entries=[dict(name="note.txt",data=wire(PAYLOADS["note.txt"]))])
    typed=execute("flow",utf8)["archive"]
    old=scratch/"legacy.loom"
    old.write_text("loom 1; formula create_legacy_zip; input entries:records;"
                   "let archive = archive.zip_create_text@1.0.0(entries=$inputs.entries);"
                   "output archive=$steps.archive;",encoding="utf8")
    inp.write_text(json.dumps(dict(entries=[dict(name="note.txt",text="Ё\n")])),encoding="utf8")
    legacy=cli("run-text",old,"--input",inp)
    assert json.loads(legacy)==dict(archive=typed)
    if old_binary is not None:
        assert cli("run-text",old,"--input",inp,exe=old_binary)==legacy


if __name__=="__main__":
    if sys.argv[1:]==["--oracle-only"]:
        assert json.loads((HERE/"input.json").read_bytes())==sample()
        with ZipFile(BytesIO(zip_fixture([(n,p,ZIP_DEFLATED) for n,p in PAYLOADS.items()]))) as z:
            assert {n:z.read(n) for n in z.namelist()}==PAYLOADS
        print("Independent PNG/ZIP oracle fixtures regenerated.")
    else:
        if len(sys.argv) not in (2,3) or any(not Path(p).is_absolute() for p in sys.argv[1:]):
            raise SystemExit("usage: check.py /absolute/new/atomloom [/absolute/legacy/atomloom]")
        with TemporaryDirectory(prefix="atomloom-binary-zip-") as directory:
            verify(Path(sys.argv[1]),Path(directory),Path(sys.argv[2]) if len(sys.argv)==3 else None)
        print("Binary ZIP: deterministic text/portable parity, 4 exact Python member reads, UTF-8 legacy parity, 14 dual refusals.")
