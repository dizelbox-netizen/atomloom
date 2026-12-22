"""Checks offline W3C Trace Context Level 1 diagnostic formula parity."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile


HERE = Path(__file__).resolve().parent
BIN = Path(sys.argv[1]).resolve()


def call(*args, bad=False):
    proc = subprocess.run([BIN, *args], capture_output=True, check=False, timeout=10)
    if bad:
        assert proc.returncode != 0 and proc.stdout == b"", proc
        error = json.loads(proc.stderr)
        assert error["code"] in {"invalid_input", "limit", "conflict"}, error
        assert b"synthetic-private-looking-marker" not in proc.stderr
        return
    assert proc.returncode == 0 and not proc.stderr, proc
    return proc.stdout


source = HERE / "flow.loom"
portable = HERE / "flow.loom.json"
inputs = HERE / "input.json"
fixture = json.loads(inputs.read_bytes())
expected = json.loads((HERE / "expected.json").read_bytes())
assert call("compile-text", source) == portable.read_bytes()
raw = call("run-text", source, "--input", inputs)
assert raw == call("run", portable, "--input", inputs)
assert json.loads(raw) == expected
assert [row["key"] for row in expected["state"]] == ["collector", "12@router", "probe"]
assert expected["state"][0]["value"] == "  shard  4/blue"
assert expected["selected_count"] == 1
with tempfile.TemporaryDirectory(prefix="atomloom-saved-tracestate-") as directory:
    file = Path(directory) / "tmp.json"
    file.write_text(json.dumps({**fixture, "selected_key": "unknown"}))
    value = json.loads(call("run-text", source, "--input", file))
    assert value == {**expected, "selected": [], "selected_count": 0}
    file.write_text(json.dumps({**fixture, "tracestate": " \t,,\t"}))
    value = json.loads(call("run", portable, "--input", file))
    assert value == {**expected, "state": [], "selected": [], "selected_count": 0}
    for bad in (
        "ok=x,ok=synthetic-private-looking-marker",
        "1simple=synthetic-private-looking-marker",
        "a=not\ta value",
        "a=" + "x" * 257,
        "," * 32 + "a=x",
        " " * (32 * 1024 + 1),
    ):
        file.write_text(json.dumps({**fixture, "tracestate": bad}))
        call("run-text", source, "--input", file, bad=True)
        call("run", portable, "--input", file, bad=True)
print("Saved tracestate: raw order and literal spaces preserved, exact key selected, text/portable agree, invalid no partial.")
