"""Offline native/portable/atomic publishing acceptance for synthetic exports."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
PROFILE = "6de2f95f6108cdd188873bc737182e03067dc941367c4d72d38f13d59179a005"
PLAN = "08d2d8caf341c57c9b33ded766b92abb21bcfdb7409fde261d3093b47fa5eae5"
binary = Path(sys.argv[1]).resolve(strict=True)
expected = json.loads((HERE / "expected.json").read_bytes())

with TemporaryDirectory(prefix="atomloom-csv-proof-") as temp:
    tmp = Path(temp)
    outdir = tmp / "reports"
    outdir.mkdir()
    output = outdir / "summary.jsonl"
    before, after, profile = (HERE / name for name in ("before.csv", "after.csv", "profile.json"))
    packed = tmp / "inputs.json"
    packed.write_text(json.dumps(dict(json.loads(profile.read_bytes()),
                                      before_csv=before.read_bytes().decode("utf-8"),
                                      after_csv=after.read_bytes().decode("utf-8")),
                                 ensure_ascii=False), encoding="utf-8")
    portable = HERE / "flow.loom.json"
    assert subprocess.check_output([binary, "compile-text", HERE / "flow.loom"], timeout=12) == portable.read_bytes()
    native = subprocess.check_output([binary, "run-text", HERE / "flow.loom", "--input", packed], timeout=12)
    assert subprocess.check_output([binary, "run", portable, "--input", packed], timeout=12) == native
    assert json.loads(native) == expected

    def invoke(*, left=before, right=after, profile_pin=PROFILE, plan=PLAN, name=output.name, error=None):
        result = subprocess.run([
            sys.executable, "-I", "-B", HERE / "run.py", "--atomloom", binary,
            "--before", left, "--after", right, "--profile", profile,
            "--expect-profile", profile_pin, "--expect-plan", plan,
            "--directory", outdir, "--name", name,
        ], capture_output=True, timeout=12)
        assert result.stdout == b"", result.stdout
        if error is None:
            assert result.returncode == 0 and result.stderr == b"", result.stderr
        else:
            assert result.returncode == 1 and result.stderr == (error + "\n").encode(), result.stderr

    invoke(profile_pin="0"*64, left=tmp / "missing", error="conflict")
    invoke(plan="0"*64, error="conflict")
    invoke(name="../escape.jsonl", error="invalid_input")
    assert not (tmp / "escape.jsonl").exists()
    wrong = tmp / "wrong.csv"
    header = b"asset,reading,ready,note\n"
    for raw, error in (
        (b"note,reading,ready,asset\nx,3,true,1\n", "invalid_input"),
        (b"asset,reading,ready,note,extra\n1,2,true,a,b\n", "invalid_input"),
        (header+b"1,3,TRUE,secret-fixture\n", "invalid_input"),
        (header+b"1,9223372036854775808,true,secret-fixture\n", "invalid_input"),
        (header+b"1,3,true,a\n1,4,false,b\n", "invalid_input"),
        (header+b"1,3,true,\"unfinished\n", "invalid_input"),
        (header+b"1,3,true,\xff\n", "invalid_input"),
        (b"\xef\xbb\xbf"+header+b"1,3,true,bom\n", "invalid_input"),
        (header+b"1,3,true,"+b"x"*(64<<10), "limit"),
        (header+b'1,3,true,"'+b'""'*18000+b'"\n', "limit"),
    ):
        wrong.write_bytes(raw)
        invoke(left=wrong,error=error)
        assert not list(outdir.iterdir())
    linked = tmp / "linked.csv"
    linked.symlink_to(before)
    invoke(left=linked,error="source_unavailable")
    assert not list(outdir.iterdir())

    invoke()
    original = output.read_bytes()
    assert [json.loads(line) for line in original.splitlines()] == [
        {"type":"record","index":0,"outputs":expected},
        {"type":"complete","records":1},
    ]
    assert b"9007199254740992" not in original and "Киров".encode() not in original
    invoke(error="conflict")
    assert output.read_bytes() == original and list(outdir.iterdir()) == [output]
print("CSV reconciliation: typed exact inputs, text/portable parity, redacted atomic report and rejection checks passed.")
