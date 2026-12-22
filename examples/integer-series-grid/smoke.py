"""Bounded synthetic grid, parallel map, exact order across text and JSON."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

binary = Path(sys.argv[1]).resolve(strict=True)
fixture = Path(__file__).resolve().parent
source = fixture / "flow.loom"


def run(*args):
    result = subprocess.run([binary, *args], capture_output=True, timeout=15, check=False)
    if result.returncode:
        raise AssertionError(result.stderr.decode())
    assert not result.stderr
    return json.loads(result.stdout)


expected = {"samples": [{"id": str(i), "index": i, "value": n} for i, n in enumerate((-2, 1, 4))],
            "results": [{"id": str(i), "value": {"doubled": n}} for i, n in enumerate((-4, 2, 8))]}
assert run("run-text", source, "--input", fixture / "input.json") == expected
with tempfile.TemporaryDirectory(prefix="atomloom-integer-grid-") as root:
    document = Path(root) / "plan.json"
    document.write_text(json.dumps(run("compile-text", source)), encoding="utf-8")
    assert run("run", document, "--input", fixture / "input.json") == expected
    data = Path(root) / "input.json"
    data.write_text('{"start":9223372036854775807,"step":1,"count":2}', encoding="utf-8")
    rejection = subprocess.run([binary, "run", document, "--input", data],
                               capture_output=True, timeout=15, check=False)
    assert not rejection.stdout and rejection.returncode
    assert json.loads(rejection.stderr)["code"] == "invalid_input"
print("3 candidates evaluated in original order; JSON parity and overflow rejection verified.")
