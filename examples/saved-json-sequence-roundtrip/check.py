"""Verify exact compact frames and replay through text and portable JSON."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parent
ATOMLOOM = Path(sys.argv[1]).resolve()
FLOW = ROOT / "flow.loom"
PORTABLE = ROOT / "flow.loom.json"
SAMPLE = ROOT / "input.json"


def run(*args, code=None):
    proc = subprocess.run([ATOMLOOM, *args], capture_output=True, timeout=10, check=False)
    if code is None:
        assert proc.returncode == 0 and not proc.stderr, proc
        return proc.stdout
    assert proc.returncode != 0 and not proc.stdout, proc
    assert json.loads(proc.stderr)["code"] == code, proc
    assert b"not-for-diagnostics" not in proc.stderr, proc


assert run("compile-text", FLOW) == PORTABLE.read_bytes()
got = run("run-text", FLOW, "--input", SAMPLE)
assert got == run("run", PORTABLE, "--input", SAMPLE)
expected = json.loads((ROOT / "expected.json").read_bytes())
result = json.loads(got)
assert result == expected
assert result["replay"] == json.loads(SAMPLE.read_bytes())["readings"]
assert result["replay"][2:] == [-9223372036854775808, 9223372036854775807, False, None]
assert len(result["transcript"].split("\x1e")) == 7
assert "\\u001e" in result["transcript"] and "\\n" in result["transcript"]
with tempfile.TemporaryDirectory(prefix="atomloom-jsonseq-encode-") as temp:
    sample = Path(temp) / "input.json"
    for values, code in (
        ([], None),
        (["not-for-diagnostics", "&" * 12000], "limit"),
        ([None] * 1025, "limit"),
    ):
        sample.write_text(json.dumps({"readings": values}), encoding="utf-8")
        text = run("run-text", FLOW, "--input", sample, code=code)
        portable = run("run", PORTABLE, "--input", sample, code=code)
        if code is None:
            assert text == portable and json.loads(text) == {"transcript": "", "replay": []}
print("JSON text sequence encoding: six compact frames, exact signed bounds and replay; both CLI formats agree.")
