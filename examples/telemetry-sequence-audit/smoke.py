"""Synthetic telemetry report through the built CLI; no live input."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
fixture = Path(__file__).resolve().parent
f = fixture / "flow.loom.json"
document = json.loads((fixture / "input.json").read_bytes())
with tempfile.TemporaryDirectory(prefix="atomloom-telemetry-") as scratch:
    inputs = Path(scratch) / "input.json"

    def run(value):
        inputs.write_text(json.dumps(value), encoding="utf-8")
        return subprocess.run([cli, "run", f, "--input", inputs], capture_output=True, timeout=15)

    passed = run(document)
    assert not passed.returncode and not passed.stderr
    assert json.loads(passed.stdout) == json.loads((fixture / "expected.json").read_bytes())

    # Raise a conflict before the formula can return deduped rows or HTML.
    document["rows"][3]["reading"] = "different payload"
    rejected = run(document)
    assert rejected.returncode == 1 and not rejected.stdout
    assert json.loads(rejected.stderr)["code"] == "conflict"

    lo, hi = -(1 << 63), (1 << 63) - 1
    empty = run({"rows": [], "first": lo, "last": hi})
    assert not empty.returncode and not empty.stderr
    got = json.loads(empty.stdout)
    assert got["missing"] == [{"first": lo, "last": hi}]
    assert f"<td>{lo}</td><td>{hi}</td>" in got["view"]
print("Telemetry: retransmit dedup, rendered gaps, conflict without partial output, whole int64 range stays one row.")
