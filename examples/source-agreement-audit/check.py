"""Independent stock CLI input/output check, using synthetic records only."""
import copy
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

cli = Path(sys.argv[1]).resolve(strict=True)
home = Path(__file__).resolve().parent
flow = home / "flow.loom"
sample = json.loads((home / "input.json").read_bytes())
expected = json.loads((home / "expected.json").read_bytes())


def run(*argv, error=None):
    result = subprocess.run([cli, *argv], capture_output=True, timeout=15)
    if error:
        assert result.returncode == 1 and not result.stdout
        assert json.loads(result.stderr)["code"] == error, result.stderr
    else:
        assert result.returncode == 0 and not result.stderr, result.stderr
        return result.stdout


with TemporaryDirectory(prefix="atomloom-source-agreement-") as tmp:
    folder = Path(tmp)
    portable, inputs = folder / "flow.json", folder / "input.json"
    compiled = run("compile-text", flow)
    assert compiled == (home / "flow.loom.json").read_bytes()
    portable.write_bytes(compiled)
    assert run("contract-text", flow) == run("contract", portable)

    def exercise(value, error=None):
        inputs.write_text(json.dumps(value))
        x = run("run-text", flow, "--input", inputs, error=error)
        y = run("run", portable, "--input", inputs, error=error)
        assert x == y
        return json.loads(x) if not error else None

    raw = exercise(sample)
    assert raw == expected
    assert all("minor" not in line for line in raw["review"])
    altered = copy.deepcopy(sample)
    altered["sources"].reverse()
    reversed_roster = {"review": [
        {k: (list(reversed(v)) if isinstance(v, list) else v) for k, v in row.items()}
        for row in expected["review"]
    ]}
    assert exercise(altered) == reversed_roster
    assert exercise({**sample, "rows": []}) == {"review": []}
    for extra, error in [
        (sample["rows"][0], "conflict"),
        ({"matched_id":"never-seen","source":"unknown","minor":2}, "invalid_input"),
        ({"matched_id":8,"source":"source-a","minor":2}, "invalid_input"),
        ({"matched_id":"late","source":"source-a","minor":False}, "invalid_input"),
    ]:
        exercise({**sample,"rows":[*sample["rows"],extra]}, error=error)
print("Source agreement: exact adjacent integers and missing/null/unsupplied evidence; native text/portable parity and strict refusals.")
