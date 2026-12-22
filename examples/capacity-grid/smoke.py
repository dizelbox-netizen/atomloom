"""Compare every capacity result against a hand-calculated oracle."""
import json
import subprocess
import sys
import tempfile
from pathlib import Path

binary = Path(sys.argv[1]).resolve(strict=True)
fixture = Path(__file__).resolve().parent
source = fixture / "flow.loom"
sample = json.loads((fixture / "input.json").read_text(encoding="utf-8"))


def cli(*args):
    result = subprocess.run([binary, *args], capture_output=True, timeout=15, check=False)
    assert result.returncode == 0 and not result.stderr, result.stderr.decode()
    return json.loads(result.stdout)


with tempfile.TemporaryDirectory(prefix="atomloom-capacity-grid-") as name:
    bundle = Path(name) / "portable.json"
    bundle.write_text(json.dumps(cli("compile-text", source)), encoding="utf-8")
    data = Path(name) / "input.json"

    def replay(inputs):
        data.write_text(json.dumps(inputs), encoding="utf-8")
        out = cli("run-text", source, "--input", data)
        assert cli("run", bundle, "--input", data) == out
        return out

    options = [{"capacity": cap, "shortage": shortage, "idle": idle}
               for cap, shortage, idle in [(3, "4", "4"), (4, "2", "8"), (5, "0", "12"), (6, "0", "18")]]
    assert replay(sample) == {"options": options, "feasible_in_capacity_order": options[2:]}
    assert replay(dict(sample, start=6, step=-1)) == {
        "options": options[::-1], "feasible_in_capacity_order": options[2:],
    }
    peak_override = replay(dict(sample, overrides=[{"start": 2, "end": 4, "capacity": 4}]))
    assert peak_override["feasible_in_capacity_order"] == []
    assert peak_override["options"] == [
        {"capacity": cap, "shortage": "2", "idle": str((cap-2)*4)} for cap in (3, 4, 5, 6)]
    assert replay(dict(sample, count=0)) == {"options": [], "feasible_in_capacity_order": []}
print("Capacity grid: 4/4 exact options; minimum feasible 5, reversed order stable, fixed bottleneck infeasible.")
