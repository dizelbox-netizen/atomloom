"""Check a saved JSON sequence through both ordinary offline CLI entry points."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parent
ATOMLOOM = Path(sys.argv[1]).resolve()
FLOW = ROOT / "flow.loom"
PORTABLE = ROOT / "flow.loom.json"


def run(*args, code=None):
    proc = subprocess.run([ATOMLOOM, *args], capture_output=True, timeout=10, check=False)
    if code is None:
        assert proc.returncode == 0 and not proc.stderr, proc
        return proc.stdout
    assert proc.returncode != 0 and not proc.stdout, proc
    assert json.loads(proc.stderr)["code"] == code, proc
    assert b"not-for-diagnostics" not in proc.stderr, proc


assert run("compile-text", FLOW) == PORTABLE.read_bytes()
sample = ROOT / "input.json"
got = run("run-text", FLOW, "--input", sample)
assert got == run("run", PORTABLE, "--input", sample)
expected = json.loads((ROOT / "expected.json").read_bytes())
assert json.loads(got) == expected
assert expected["messages"][2:] == [9223372036854775807, True, None]
with tempfile.TemporaryDirectory(prefix="atomloom-jsonseq-") as temp:
    path = Path(temp) / "input.json"
    first = '\x1e"not-for-diagnostics"\n'
    def frame_at_depth(depth):
        return "\x1e" + "[" * (depth - 1) + "0" + "]" * (depth - 1) + "\n"

    path.write_text(json.dumps({"capture": frame_at_depth(47)}), encoding="utf-8")
    exact = run("run-text", FLOW, "--input", path)
    assert exact == run("run", PORTABLE, "--input", path)
    nested = json.loads(exact)["messages"][0]
    for _ in range(46):
        assert isinstance(nested, list) and len(nested) == 1
        nested = nested[0]
    assert nested == 0
    for text, code in (
        (first + frame_at_depth(48), "limit"),
        (first + "\x1e10", "invalid_input"),
        (first + "\x1etrue\t", "invalid_input"),
        (first + '\x1e{"k":1,"\\u006b":2}\n', "invalid_input"),
        (first + "\x1e\x1e[]\n", "invalid_input"),
        (first + "\x1e0" + " " * 65536 + "\n", "limit"),
    ):
        path.write_text(json.dumps({"capture": text}), encoding="utf-8")
        run("run-text", FLOW, "--input", path, code=code)
        run("run", PORTABLE, "--input", path, code=code)
print("JSON text sequence: five values in order, exact int64, multiline/escaped RS and atomic refusal; both CLI formats agree.")
