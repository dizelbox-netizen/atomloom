import base64
import json
from pathlib import Path
import subprocess
import sys
import tempfile

D=Path(__file__).resolve().parent

def oracle(entries):
    """Independent fixed fields represented as ASCII hex segments."""
    def member(ino, path, kind, payload):
        name=path.encode()+b"\0"
        mode,links={"file":("00008180","00000001"),
                    "directory":("000041c0","00000002"),
                    "trailer":("00000000","00000001")}[kind]
        field=lambda n: ("%08x"%n).encode()
        head=(b"070701"+field(ino)+mode.encode()+b"0"*16+links.encode()+b"0"*8
              +field(len(payload))+b"0"*32+field(len(name))+b"0"*8)
        assert len(head)==110
        pad=lambda b:b+bytes((-len(b))%4)
        return pad(head+name)+pad(payload)
    return b"".join(member(i,row["path"],row["kind"],base64.b64decode(row["data"],validate=True))
                    for i,row in enumerate(entries,1))+member(0,"TRAILER!!!","trailer",b"")

def expected(data):
    entries=data["entries"]
    by={row["path"]:row["data"] for row in entries}
    return dict(archive=base64.b64encode(oracle(entries)).decode(),
                inventory=[dict(path=r["path"],kind=r["kind"],bytes=len(base64.b64decode(r["data"],validate=True))) for r in entries],
                binary=by[data["binary_path"]],text=base64.b64decode(by[data["text_path"]],validate=True).decode())

def bsd(data):
    lister,reader=Path("/usr/bin/cpio"),Path("/usr/bin/tar")
    if not lister.is_file() or not reader.is_file():
        return False
    archive=oracle(data["entries"])
    ns=subprocess.run([lister,"-it"],input=archive,capture_output=True,timeout=5,check=True)
    assert ns.stdout.decode().splitlines()==[r["path"] for r in data["entries"]]
    for path,value in [("bundle/bytes.bin",b"\x00\xff\x80AZ"),("bundle/empty",b""),("bundle/note.txt","Привет\n".encode())]:
        result=subprocess.run([reader,"-xOf","-",path],input=archive,capture_output=True,timeout=5,check=True)
        assert result.stdout==value
    return True

def main():
    flow=D/"flow.loom"; raw=(D/"input.json").read_bytes(); data=json.loads(raw)
    ws=json.loads((D/"workspace.json").read_bytes())
    assert ws["formula"].encode()==flow.read_bytes() and ws["inputs"].encode()==raw
    assert expected(data)==json.loads((D/"expected.json").read_bytes())
    if sys.argv[1:]==["--oracle-only"]:
        print("Independent deterministic newc bytes, bsdcpio list and bsdtar stdout:",bsd(data))
        return
    binary=Path(sys.argv[1]); assert binary.is_absolute()
    def cli(*argv):
        return subprocess.run([binary,*argv],stdin=subprocess.DEVNULL,capture_output=True,timeout=15)
    with tempfile.TemporaryDirectory() as temp:
        compiled=cli("compile-text",flow)
        assert compiled.returncode==0 and compiled.stdout,compiled.stderr
        portable,inp=Path(temp)/"flow.json",Path(temp)/"input.json"
        portable.write_bytes(compiled.stdout)
        def run(case,ref=None):
            inp.write_text(json.dumps(case),encoding="utf8")
            a=cli("run-text",flow,"--input",inp)
            b=cli("run",portable,"--input",inp)
            if ref is None:
                assert a.returncode==b.returncode==1 and not a.stdout and not b.stdout
            else:
                assert a.returncode==b.returncode==0,(a.stderr,b.stderr)
                assert a.stdout==b.stdout and json.loads(a.stdout)==ref
        for case in [data,dict(data,entries=data["entries"][::-1]),dict(data,binary_path="bundle/empty"),
                     dict(data,entries=data["entries"][1:]),dict(data,text_path="bundle/empty")]:
            run(case,expected(case))
        row=lambda path,kind,data:dict(path=path,kind=kind,data=data)
        for extra in ([row("bundle","file","")],[row("other","directory","AP8=")],
                      [row("trail/","directory","")],[row("TRAILER!!!","file","")],
                      [row("bad","file","AB==")],[row("bad","symlink","")],
                      [row("bundle/note.txt/child","file","")],[row("..","file","")],
                      [row("max"+str(i),"file",base64.b64encode(bytes(1<<18)).decode()) for i in range(4)]):
            run(dict(data,entries=data["entries"]+extra))
    print("Newc create/list/read: 5 exact positives and 9 no-output refusals, text and portable.")
if __name__=="__main__":
    main()
