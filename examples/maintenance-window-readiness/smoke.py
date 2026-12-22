"""Verify independent readiness gates against the native CLI, using no providers."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent

def cli_json(*args):
    p = subprocess.run([cli, *args], capture_output=True, timeout=20)
    assert p.returncode == 0 and not p.stderr, p.stderr
    return json.loads(p.stdout)

inputs = json.loads((here / "input.json").read_bytes())
expected = json.loads((here / "expected.json").read_bytes())
with tempfile.TemporaryDirectory(prefix="atomloom-maintenance-") as temp:
    root = Path(temp)
    generated = root / "compiled.json"
    generated.write_text(json.dumps(cli_json("compile-text", here / "flow.loom")))
    assert cli_json("validate", generated) == cli_json("validate", here / "flow.loom.json")
    sample = root / "input.json"

    def run(changes):
        sample.write_text(json.dumps({**inputs, **changes}))
        result = cli_json("run-text", here / "flow.loom", "--input", sample)
        assert result == cli_json("run", here / "flow.loom.json", "--input", sample)
        return result

    assert run({}) == expected
    bad = run({"measurements": [{"temperature": 99}]})
    assert bad["ready"] is False and bad["candidate_slot"] == expected["candidate_slot"]
    assert bad["measurement_issues"] == [{"row": 0, "field": "temperature", "code": "above_max"}]
    empty = run({"measurements": []})
    assert empty["ready"] is False and empty["sample_count"] == 0 and not empty["measurement_issues"]
    busy = run({"busy": [inputs["period"]]})
    assert busy["ready"] is False and busy["candidate_slot"] == {"found": False, "slot": None}
print("Maintenance readiness: identical text/JSON plans; ready, invalid data, no data and no slot independently exercised.")
