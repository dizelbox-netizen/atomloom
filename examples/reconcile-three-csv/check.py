"""Verify both CLI formula formats against fixed public synthetic expectations."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
CLI = Path(sys.argv[1]).resolve(strict=True)


def capture(*args):
    return subprocess.run([CLI, *args], capture_output=True, check=False, timeout=15)


def success(*args):
    p = capture(*args)
    assert p.returncode == 0 and not p.stderr, (args[0], p.stderr)
    return p.stdout


with tempfile.TemporaryDirectory(prefix="atomloom-three-csv-") as directory:
    temp = Path(directory)
    flow = HERE / "flow.loom"
    portable = temp / "portable.json"
    portable.write_bytes(success("compile-text", flow))
    fixture = HERE / "input.json"
    original = json.loads(fixture.read_bytes())
    changed = temp / "changed.json"
    conflict = dict(original, right_csv=original["right_csv"].replace(",old,false", ",other,false").replace(
        "0090,2,label,false", "0090,3,label,false"))
    for inputs, golden in [(fixture, "expected.json"), (changed, "expected-conflict.json")]:
        if inputs == changed:
            changed.write_text(json.dumps(conflict))
        authored = success("run-text", flow, "--input", inputs)
        assert authored == success("run", portable, "--input", inputs)
        assert json.loads(authored) == json.loads((HERE / golden).read_bytes())
    for pos, header in [
        ("base_csv", "sku,quantity,note,note"),
        ("left_csv", "sku,quantity,note,alien"),
        ("right_csv", "quantity,sku,note,active"),
    ]:
        bad = dict(original, **{pos: header + original[pos][original[pos].index("\n"):]})
        changed.write_text(json.dumps(bad))
        for mode, document in [("run-text", flow), ("run", portable)]:
            result = capture(mode, document, "--input", changed)
            assert result.returncode and not result.stdout
            assert json.loads(result.stderr)["code"] == "invalid_input"
print("Three CSVs: exact typed merge and conflict, all three header guards, text/portable parity")
