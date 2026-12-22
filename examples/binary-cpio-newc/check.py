import base64
import json
from pathlib import Path
import subprocess
import sys
import tempfile

D=Path(__file__).resolve().parent
BIN=b"\x00\xff\x80AZ"
NOTE="Привет\n"
ENTRY=[("batch",0o40755,b""),("batch/reading.bin",0o100600,BIN),
       ("batch/empty",0o100600,b""),("batch/note.txt",0o100600,NOTE.encode())]

def make_archive(entries):
    data=bytearray()
    for i,(name,mode,payload) in enumerate([*entries,("TRAILER!!!",0,b"")],1):
        label=name.encode()+b"\0"
        actual=(i,mode,0,0,2 if mode>>12==4 else 1,0,len(payload),0,0,0,0,len(label),0)
        data.extend(b"070701"+b"".join(format(n,"08x").encode() for n in actual)+label)
        data.extend(bytes((-len(data))%4))
        data.extend(payload)
        data.extend(bytes((-len(data))%4))
    return bytes(data)

def wire(raw,binary="batch/reading.bin",text="batch/note.txt"):
    return dict(data=base64.b64encode(raw).decode(),binary_path=binary,text_path=text)

def golden(entries,binary,text):
    contents={n:d for n,_,d in entries}
    return dict(inventory=[dict(path=n,kind="directory" if m>>12==4 else "file",bytes=len(d))
                           for n,m,d in entries],binary=base64.b64encode(contents[binary]).decode(),
                text=contents[text].decode())

def libarchive_witness(raw):
    binary=Path("/usr/bin/cpio")
    if not binary.is_file():
        return False
    ns=subprocess.run([binary,"-it"],input=raw,capture_output=True,timeout=5,check=True)
    assert ns.stdout.decode().splitlines()==[n for n,_,_ in ENTRY]
    stdout_reader=Path("/usr/bin/tar")
    if not stdout_reader.is_file():
        return False
    picked=subprocess.run([stdout_reader,"-xOf","-","batch/reading.bin"],
                          input=raw,capture_output=True,timeout=5,check=True)
    assert picked.stdout==BIN
    return True

def main():
    src=D/"flow.loom"; raw=(D/"input.json").read_bytes(); fixture=json.loads(raw)
    ws=json.loads((D/"workspace.json").read_bytes())
    assert ws["formula"].encode()==src.read_bytes() and ws["inputs"].encode()==raw
    archive=make_archive(ENTRY)
    assert fixture==wire(archive)
    expected=golden(ENTRY,fixture["binary_path"],fixture["text_path"])
    assert expected==json.loads((D/"expected.json").read_bytes())
    if sys.argv[1:]==["--oracle-only"]:
        witness=libarchive_witness(archive)
        print("Handwritten golden matches independent Python fixture; bsdcpio/bsdtar stdout cross-check:",witness)
        return
    binary=Path(sys.argv[1]); assert binary.is_absolute()
    def cli(*argv):
        return subprocess.run([binary,*argv],stdin=subprocess.DEVNULL,capture_output=True,timeout=15)
    with tempfile.TemporaryDirectory() as temp:
        compiled=cli("compile-text",src)
        assert compiled.returncode==0 and compiled.stdout,compiled.stderr
        portable,inp=Path(temp)/"flow.json",Path(temp)/"input.json"
        portable.write_bytes(compiled.stdout)
        def run(case,expected=None):
            inp.write_text(json.dumps(case),encoding="utf8")
            a=cli("run-text",src,"--input",inp)
            b=cli("run",portable,"--input",inp)
            if expected is None:
                assert a.returncode==b.returncode==1 and not a.stdout and not b.stdout
            else:
                assert a.returncode==b.returncode==0,(a.stderr,b.stderr)
                assert a.stdout==b.stdout and json.loads(a.stdout)==expected
        for entries,selected,text in [(ENTRY,"batch/reading.bin","batch/note.txt"),
                                      (ENTRY,"batch/empty","batch/note.txt"),
                                      (ENTRY[::-1],"batch/reading.bin","batch/note.txt"),
                                      (ENTRY,"batch/note.txt","batch/empty")]:
            run(wire(make_archive(entries),selected,text),golden(entries,selected,text))
        for case in (dict(fixture,data=fixture["data"]+"\n"),wire(archive+b"x"),
                     wire(archive[:-1]),wire(make_archive(ENTRY+[ENTRY[1]])),
                     wire(make_archive(ENTRY+[("batch/link",0o120777,b"note.txt")])),
                     wire(make_archive(ENTRY+[("batch/large",0o100600,b"x"*((1<<18)+1))]),"batch/large"),
                     wire(archive,"missing"),wire(archive,"batch"),wire(archive,text="batch/reading.bin"),
                     wire(b"070702"+archive[6:])):
            run(case)
    print("CPIO inventory and bytes: 4 exact positives and 10 no-output refusals, text and portable.")
if __name__=="__main__":
    main()
