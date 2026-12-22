"""Independent CPython CP1251 and CSV oracle for an installed stock CLI."""
from base64 import b64encode, b64decode
from csv import DictReader, writer
from io import StringIO
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent


def encode(raw):
    return b64encode(raw).decode("ascii")


def sample():
    text = StringIO(newline="")
    writer(text, lineterminator="\r\n").writerows([
        ("code", "quantity", "ready", "note"),
        ("0007", -8, "false", "Ёж, «партия №2»"),
        ("0008", 0, "true", "ёлка"),
    ])
    return text.getvalue().encode("cp1251", errors="strict")


def classify():
    defined = bytearray()
    undefined = []
    for n in range(256):
        raw = bytes([n])
        try:
            char = raw.decode("cp1251", errors="strict")
        except UnicodeDecodeError:
            undefined.append(n)
        else:
            assert char.encode("cp1251", errors="strict") == raw
            defined.extend(raw)
    assert len(defined) == 255 and undefined == [0x98]
    return bytes(defined), undefined[0]


def witness(binary, scratch):
    names = ("text", "flow")
    inputs = scratch/"input.json"
    portable = {n:scratch/(n+".json") for n in names}

    def cli(*args, denied=False):
        p = subprocess.run([binary,*args],cwd=scratch,stdin=subprocess.DEVNULL,
                           capture_output=True,timeout=20)
        if denied:
            assert p.returncode == 1 and not p.stdout, "refusal must have no output"
        else:
            assert p.returncode == 0 and not p.stderr, "native CLI oracle check failed"
        return p.stdout

    for n in names:
        portable[n].write_bytes(cli("compile-text", HERE/(n+".loom")))

    def check(n, raw_wire, expected=None, denied=False):
        inputs.write_text(json.dumps({"data":raw_wire}),encoding="utf8")
        authored = cli("run-text",HERE/(n+".loom"),"--input",inputs,denied=denied)
        compiled = cli("run",portable[n],"--input",inputs,denied=denied)
        assert authored == compiled
        if not denied:
            assert json.loads(authored) == expected

    defined, undefined = classify()
    for raw in (defined, b"", b"\xef\xbb\xbf \x00\r\n", b"\xff"*4097):
        check("text",encode(raw),{"text":raw.decode("cp1251",errors="strict")})
    for wire in (encode(bytes([undefined])), encode(defined+bytes([undefined])),
                 "Zg", "Zh==", "Zg==\r\n", "_w=="):
        check("text",wire,denied=True)
    raw = sample()
    sample_text = (HERE/"input.json").read_bytes().decode()
    assert json.loads(sample_text) == {"data":encode(raw)}
    assert b64decode(json.loads(sample_text)["data"], validate=True) == raw
    assert json.loads((HERE/"workspace.json").read_bytes()) == dict(
        format="atomloom.studio.workspace", version=1, formula=(HERE/"flow.loom").read_bytes().decode(),
        inputs=sample_text)
    reader = DictReader(StringIO(raw.decode("cp1251"), newline=""))
    assert reader.fieldnames == ["code","quantity","ready","note"]
    wanted = {"rows":[dict(r,quantity=int(r["quantity"]),ready=r["ready"]=="true") for r in reader]}
    assert wanted == json.loads((HERE/"expected.json").read_bytes())
    check("flow",encode(raw),wanted)
    check("flow",encode(raw.replace(b"quantity",b"wrong",1)),denied=True)
    check("flow",encode(raw.replace(b"0007,-8",b"0007,-08",1)),denied=True)
    check("flow",encode(raw+bytes([undefined])),denied=True)


if __name__ == "__main__":
    if sys.argv[1:] == ["--oracle-only"]:
        b, excluded = classify()
        wire = sample()
        assert (HERE/"input.json").read_text()
        assert len(b)==255 and excluded==152 and b64decode(json.loads((HERE/"input.json").read_text())["data"])==wire
        print("CPython oracle: all 256 bytes classified; exact synthetic CSV input regenerated.")
    else:
        if len(sys.argv)!=2 or not Path(sys.argv[1]).is_absolute():
            raise SystemExit("usage: check.py /absolute/path/to/atomloom")
        with TemporaryDirectory(prefix="atomloom-cp1251-") as scratch:
            witness(Path(sys.argv[1]),Path(scratch))
        print("Windows-1251: all 255 defined bytes, 4 raw witnesses, 2 typed CSV rows, 9 dual no-output controls.")
