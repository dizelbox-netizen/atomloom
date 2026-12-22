"""Check saved header declarations through both normal offline CLI formats."""
import json
from pathlib import Path
from subprocess import run
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
CLI = Path(sys.argv[1]).resolve(strict=True)
SOURCE = HERE / "flow.loom"


def call(*args, error=None):
    p = run([CLI, *args], capture_output=True, timeout=10)
    if error:
        assert p.returncode != 0 and not p.stdout
        assert json.loads(p.stderr)["code"] == error
        assert b"private-range-marker" not in p.stderr
        return
    assert p.returncode == 0 and not p.stderr, p.stderr
    return p.stdout


with TemporaryDirectory(prefix="atomloom-saved-content-range-") as temp:
    portable = Path(temp) / "flow.json"
    portable.write_bytes(call("compile-text", SOURCE))
    assert json.loads(call("contract", portable))["plan_hash"] == json.loads(call("contract-text", SOURCE))["plan_hash"]
    inputs = Path(temp) / "input.json"

    def both(data, error=None):
        inputs.write_text(json.dumps(data), encoding="utf-8")
        a = call("run-text", SOURCE, "--input", inputs, error=error)
        b = call("run", portable, "--input", inputs, error=error)
        assert a == b
        return None if error else json.loads(a)

    sample = json.loads((HERE / "input.json").read_bytes())
    assert both(sample) == json.loads((HERE / "expected.json").read_bytes())
    maximum = (1 << 63) - 1
    assert both({**sample, "unknown_values": [f"bYtEs 1-{maximum}/*"]})["unknown"]["declared_span_length"] == maximum
    assert both({**sample, "unsatisfied_values": ["bytes */0"]})["unsatisfied"]["complete_length"] == 0
    for bad in ([], ["bytes */0", "bytes */0"], ["bytes */*"], ["bytes 1-0/2"], ["private-range-marker"]):
        both({**sample, "unsatisfied_values": bad}, "invalid_input")
    both({**sample, "unknown_values": [f"bytes 0-{maximum}/*"]}, "limit")
print("Saved Content-Range: both CLI formats agree on five exact fields and refuse without partial output.")
