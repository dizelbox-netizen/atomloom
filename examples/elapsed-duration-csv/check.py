"""Independent integer/Decimal syntax scanner plus native text/portable check."""
from csv import DictReader, writer
from decimal import Decimal
from io import StringIO
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
MAX = 2**63-1
CASES = ("P0D", "PT0S", "PT000.10S", "P1DT2H3M4.000000001S", "PT90M",
         "P2DT01S", "PT1H1M", "PT9223372036854775807.999999999S",
         "PT153722867280912930M7S", "PT"+"0"*93+"S")
INVALID = ("", "P", "PT", "P1DT", "-PT1S", "+PT1S", " P1D", "P1D\n", "pt1s", "P1W",
           "P1M", "P1Y", "P1H", "PT1S1M", "PT1M1M", "P1D2D", "PT1.5H", "PT1,5S",
           "PT.5S", "PT1.S", "PT1.0000000001S", "PT١S", "PT1S\0",
           "PT9223372036854775808S", "PT153722867280912931M", "PT153722867280912930M8S",
           "P9999999999999999999D", "PT"+"0"*94+"S")


def reference(s):
    if len(s.encode("utf8")) > 96 or not s.isascii() or not s.startswith("P"):
        raise ValueError("profile")
    table = {"D":(0,86400), "H":(1,3600), "M":(2,60), "S":(3,1)}
    whole, fraction, order, acc = 0, 0, -1, ""
    time, had_time = False, False
    for ch in s[1:]:
        if ch.isdigit() or ch == ".":
            acc += ch
        elif ch == "T":
            if time or acc:
                raise ValueError("T")
            time = True
        else:
            if ch not in table:
                raise ValueError("unit")
            rank, scale = table[ch]
            if rank <= order or (ch != "D") != time:
                raise ValueError("order")
            order = rank
            had_time |= time
            digits, dot, sub = acc.partition(".")
            if not digits.isdigit() or dot and (ch != "S" or not sub.isdigit() or len(sub) > 9):
                raise ValueError("value")
            whole += int(digits)*scale
            if dot:
                fraction = int(Decimal("0."+sub).scaleb(9))
            acc = ""
    if acc or order < 0 or time and not had_time or whole > MAX:
        raise ValueError("missing/overflow")
    return dict(seconds=whole, nanoseconds=fraction)


def sample():
    txt = StringIO(newline="")
    writer(txt,lineterminator="\r\n").writerows([
        ("id","elapsed"),("0007","PT90M"),("0008","P1DT2H3M4.000000001S"),
        ("zero","PT0S"),("test-boundary","PT9223372036854775807.999999999S"),
    ])
    return txt.getvalue()


def oracle_csv(value):
    rows = DictReader(StringIO(value,newline=""))
    assert rows.fieldnames == ["id","elapsed"]
    return dict(rows=[dict(r,duration=reference(r["elapsed"])) for r in rows])


def verify(binary, scratch):
    inputs = scratch/"input.json"
    forms = ("flow","duration")
    portable = {n:scratch/(n+".json") for n in forms}

    def cli(*args, denied=False):
        p = subprocess.run([binary,*args],cwd=scratch,stdin=subprocess.DEVNULL,
                           capture_output=True,timeout=15)
        if denied:
            assert p.returncode == 1 and not p.stdout, "refusal returned output"
        else:
            assert p.returncode == 0 and not p.stderr, "native run failed"
        return p.stdout

    for n in forms:
        portable[n].write_bytes(cli("compile-text",HERE/(n+".loom")))

    def execute(name, text, expected=None, denied=False):
        inputs.write_text(json.dumps({"text":text}),encoding="utf8")
        a=cli("run-text",HERE/(name+".loom"),"--input",inputs,denied=denied)
        b=cli("run",portable[name],"--input",inputs,denied=denied)
        assert a == b
        if not denied:
            assert json.loads(a) == expected

    for text in CASES:
        execute("duration",text,{"duration":reference(text)})
    for text in INVALID:
        execute("duration",text,denied=True)
    saved_input=(HERE/"input.json").read_bytes().decode()
    assert json.loads(saved_input)=={"text":sample()}
    assert json.loads((HERE/"workspace.json").read_bytes())==dict(
        format="atomloom.studio.workspace",version=1,formula=(HERE/"flow.loom").read_bytes().decode(),
        inputs=saved_input,
    )
    expected=json.loads((HERE/"expected.json").read_bytes())
    assert expected==oracle_csv(sample())
    execute("flow",sample(),expected)
    execute("flow",sample().replace("id,elapsed","title,elapsed",1),denied=True)
    execute("flow",sample()+"late,PT153722867280912930M8S\r\n",denied=True)


if __name__=="__main__":
    if sys.argv[1:]==["--oracle-only"]:
        assert reference(CASES[3])==dict(seconds=93784,nanoseconds=1)
        assert reference(CASES[7])==dict(seconds=MAX,nanoseconds=999_999_999)
        assert reference(CASES[8])==dict(seconds=MAX,nanoseconds=0)
        for s in CASES:
            reference(s)
        for s in INVALID:
            try:
                reference(s)
            except ValueError:
                continue
            raise AssertionError(f"expected refusal: {s!r}")
        assert oracle_csv(sample())==json.loads((HERE/"expected.json").read_bytes())
        print(f"Independent oracle: {len(CASES)} valid, {len(INVALID)} invalid duration texts; CSV golden matched.")
    else:
        if len(sys.argv)!=2 or not Path(sys.argv[1]).is_absolute():
            raise SystemExit("usage: check.py /absolute/path/to/atomloom")
        with TemporaryDirectory(prefix="atomloom-elapsed-duration-") as directory:
            verify(Path(sys.argv[1]),Path(directory))
        print(f"Elapsed duration: {len(CASES)} exact scalar cases, 4 CSV rows, {len(INVALID)+2} dual no-output refusals.")
