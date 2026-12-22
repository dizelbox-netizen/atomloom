"""Independent Python gzip/tarfile interoperability and refusal controls."""
from base64 import b64decode,b64encode
import gzip
from io import BytesIO
import json
from pathlib import Path
import subprocess
import sys
import tarfile
from tempfile import TemporaryDirectory

HERE=Path(__file__).resolve().parent
PAYLOADS={"item.bin":bytes([0,255,152,32]),"note.txt":"Ёж\n".encode(),"empty.bin":b""}


def wire(raw):
    return b64encode(raw).decode("ascii")


def unbox(text):
    raw=b64decode(text,validate=True)
    assert wire(raw)==text
    return raw


def sample():
    return dict(entries=[dict(name=n,data=wire(v)) for n,v in PAYLOADS.items()],path="item.bin")


def external(payload):
    out=BytesIO()
    with gzip.GzipFile(filename="synthetic.bin",fileobj=out,mode="wb",mtime=36) as gz:
        gz.write(payload)
    return out.getvalue()


def inspect_gzip_archive(archive):
    assert archive[:3]==bytes([31,139,8]) and archive[3]==0 and archive[4:8]==bytes(4) and archive[9]==255
    plain=gzip.decompress(archive)
    with tarfile.open(fileobj=BytesIO(plain),mode="r:") as a:
        assert a.getnames()==list(PAYLOADS)
        for n,v in PAYLOADS.items():
            member=a.getmember(n)
            assert member.isreg() and a.extractfile(member).read()==v


def verify(binary,old,scratch):
    inp=scratch/"input.json"
    forms=("flow","encode","decode")
    portable={f:scratch/(f+".json") for f in forms}

    def cli(*args,denied=False,exe=binary):
        p=subprocess.run([exe,*args],cwd=scratch,stdin=subprocess.DEVNULL,capture_output=True,timeout=20)
        if denied:
            assert p.returncode==1 and not p.stdout,"refusal emitted output"
        else:
            assert p.returncode==0 and not p.stderr,"unexpected gzip CLI failure"
        return p.stdout

    for f in forms:
        portable[f].write_bytes(cli("compile-text",HERE/(f+".loom")))

    def run(which,value,denied=False):
        inp.write_text(json.dumps(value),encoding="utf8")
        a=cli("run-text",HERE/(which+".loom"),"--input",inp,denied=denied)
        b=cli("run",portable[which],"--input",inp,denied=denied)
        assert a==b
        if not denied:
            return json.loads(a)

    text=(HERE/"input.json").read_bytes().decode()
    assert json.loads(text)==sample()
    assert json.loads((HERE/"workspace.json").read_bytes())==dict(
        format="atomloom.studio.workspace",version=1,formula=(HERE/"flow.loom").read_bytes().decode(),inputs=text)

    artifact=run("flow",sample())
    assert artifact==run("flow",sample()) and set(artifact)=={"archive","selected"}
    assert unbox(artifact["selected"])==PAYLOADS["item.bin"]
    inspect_gzip_archive(unbox(artifact["archive"]))
    for raw in (b"",PAYLOADS["item.bin"],PAYLOADS["note.txt"]):
        encoded=run("encode",dict(data=wire(raw)))["encoded"]
        assert gzip.decompress(unbox(encoded))==raw
        assert run("decode",dict(data=wire(external(raw))))==dict(decoded=wire(raw))

    good=external(PAYLOADS["item.bin"])
    crc=bytearray(good)
    crc[-8]^=1
    size=bytearray(good)
    size[-4]^=1
    for bad in (bytes(crc),bytes(size),good[:-1],good+b"\x00",good+good,
                b"not gzip",gzip.compress(bytes((1<<20)+1),mtime=0)):
        run("decode",dict(data=wire(bad)),denied=True)
    for raw in ("Zh==","Zg","_w==","AP8=\n"):
        run("encode",dict(data=raw),denied=True)
    run("decode",dict(data=wire(good)+"\n"),denied=True)
    run("flow",dict(sample(),path="missing"),denied=True)

    legacy=scratch/"legacy.loom"
    legacy.write_text('loom 1; formula legacy_gzip; input text:string;'
                      'let encoded = archive.gzip_encode_text@1.0.0(text=$inputs.text);'
                      'output encoded=$steps.encoded;',encoding="utf8")
    fixture=PAYLOADS["note.txt"]
    current=run("encode",dict(data=wire(fixture)))
    inp.write_text(json.dumps(dict(text=fixture.decode())),encoding="utf8")
    oldshape=cli("run-text",legacy,"--input",inp)
    assert json.loads(oldshape)==current
    if old:
        assert cli("run-text",legacy,"--input",inp,exe=old)==oldshape


if __name__=="__main__":
    if sys.argv[1:]==["--oracle-only"]:
        assert json.loads((HERE/"input.json").read_bytes())==sample()
        for raw in PAYLOADS.values():
            assert gzip.decompress(external(raw))==raw
        print("Independent gzip fixture production and binary round trip verified.")
    else:
        if len(sys.argv) not in (2,3) or any(not Path(p).is_absolute() for p in sys.argv[1:]):
            raise SystemExit("usage: check.py /absolute/new/atomloom [/absolute/legacy/atomloom]")
        with TemporaryDirectory(prefix="atomloom-gzip-bytes-") as directory:
            verify(Path(sys.argv[1]),Path(sys.argv[2]) if len(sys.argv)==3 else None,Path(directory))
        print("Binary gzip: exact tar.gz round trip, 6 standalone both-mode cases, legacy byte parity, 13 dual refusals.")
