"""Verify stock decimal wire and optionally the actual JavaScript standard parser."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
MAX = "9223372036854775807"
MIN = "-9223372036854775808"

def check(cli, scratch, node=None):
    flow, source = HERE / "flow.loom", HERE / "input.json"
    expected = {"rows": [{"start": "0", "end": "8", "demand": MAX,
                          "capacity": "9223372036854775806", "excess": "1"}]}
    def native(*args, refuse=False):
        r = subprocess.run([cli, *args], capture_output=True, timeout=10)
        if refuse:
            # A lexical/closed field assertion or exact signed parse can refuse.
            if r.returncode != 1 or r.stdout or json.loads(r.stderr)["code"] not in ("invalid_input", "assertion_failed"):
                raise SystemExit("Expected input refusal without rows")
        elif r.returncode or r.stderr:
            raise SystemExit("Unexpected native failure")
        return r.stdout
    raw = native("run-text", flow, "--input", source)
    if json.loads(raw) != expected:
        raise SystemExit("Exact MaxInt64 result differs")
    original = HERE.parent / "workbench-capacity-app" / "app.json"
    num_inputs = {"window": {"start": 0, "end": 8}, "capacity": 9223372036854775806, "demands": [
        {"start": 0, "end": 4, "units": 9223372036854775807}, {"start": 4, "end": 8, "units": 9223372036854775807}]}
    governed = subprocess.run([cli, "app-invoke", original, "POST", "/api/violations",
                               "--lock", original.with_name("app.lock.json"), "--lock-sha256",
                               "8e99704acf2c12d8447015d440978ea88e648bbf88c06e42d4118838779916b5",
                               "--expect-plan", "11209284eed38a3d01c2bb8ba8c5b7c696486d2e0c2ca82dd8963e0dd9c7cf15"],
                              input=json.dumps(num_inputs).encode(), capture_output=True, timeout=10)
    if governed.returncode or governed.stderr:
        raise SystemExit("Original reviewed native route failed")
    if [{"start": 0, "end": 8, "demand": 9223372036854775807, "capacity": 9223372036854775806, "excess": 1}] != json.loads(governed.stdout)["rows"]:
        raise SystemExit("Original numeric result differs")
    portable = scratch / "flow.json"
    portable.write_bytes(native("compile-text", flow))
    if native("run", portable, "--input", source) != raw:
        raise SystemExit("Stock text/portable results differ")
    changed = scratch / "case.json"
    fixture = json.loads(source.read_bytes())
    def supply(value, reject=False):
        changed.write_text(json.dumps(value))
        return native("run-text", flow, "--input", changed, refuse=reject)
    end = "-9223372036854775807"
    bounded = {"window": {"start": MIN, "end": end}, "capacity": "0",
               "demands": [{"start": MIN, "end": end, "units": MAX}]}
    min_raw = supply(bounded)
    min_expected = {"rows": [{"start": MIN, "end": end, "demand": MAX, "capacity": "0", "excess": MAX}]}
    if json.loads(min_raw) != min_expected:
        raise SystemExit("Exact MinInt64 result differs")
    for token in ("-0", "00", "+1", " 1", "1e0", "1.0", "9223372036854775808", 4, True):
        supply({**fixture, "capacity": token}, reject=True)
    supply({**bounded, "window": {"start": "-9223372036854775809", "end": end}}, reject=True)
    supply({**fixture, "demands": [{**fixture["demands"][0], "extra": "1"}]}, reject=True)
    if node:
        program = """
const messages = JSON.parse(require('node:fs').readFileSync(0, 'utf8')).map(JSON.parse);
const [positive, negative] = messages;
const same = (r, expected) => Object.keys(r).length === 5 &&
  Object.entries(expected).every(([k,v]) => typeof r[k] === 'string' && r[k] === v);
if (!same(positive.rows[0], {start:'0',end:'8',demand:'9223372036854775807',capacity:'9223372036854775806',excess:'1'}) ||
    !same(negative.rows[0], {start:'-9223372036854775808',end:'-9223372036854775807',demand:'9223372036854775807',capacity:'0',excess:'9223372036854775807'})) process.exit(1);
"""
        r = subprocess.run([node, "-e", program], input=json.dumps([raw.decode(), min_raw.decode()]).encode(),
                           capture_output=True, timeout=10)
        if r.returncode or r.stdout or r.stderr:
            raise SystemExit("JavaScript standard JSON parser did not preserve exact strings")
        print("JavaScript JSON.parse: exact signed boundary and capacity row strings.")


if __name__ == "__main__":
    if not (len(sys.argv) == 2 or len(sys.argv) == 4 and sys.argv[2] == "--node"):
        raise SystemExit("usage: check.py /absolute/path/to/atomloom [--node /absolute/path/to/node]")
    with TemporaryDirectory(prefix="atomloom-capacity-wire-") as tmp:
        check(Path(sys.argv[1]).resolve(strict=True), Path(tmp),
              Path(sys.argv[3]).resolve(strict=True) if len(sys.argv) == 4 else None)
    print("Decimal wire: same reviewed capacity result, exact signed bounds and closed native refusals.")
