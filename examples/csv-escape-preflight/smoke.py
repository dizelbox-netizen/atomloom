"""Compare advisory coordinates with the actual built CSV exporter, offline."""
from copy import deepcopy
import csv
from io import StringIO
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent
audit = here / "flow.loom.json"
data = json.loads((here / "input.json").read_bytes())
golden = json.loads((here / "expected.json").read_bytes())
with tempfile.TemporaryDirectory(prefix="atomloom-csv-preflight-") as folder:
    work = Path(folder)
    inputfile = work / "input.json"
    export = work / "export.json"
    plain = json.loads(audit.read_bytes())
    plain["steps"][0]["use"] = "csv.export@1.0.0"
    export.write_text(json.dumps(plain), encoding="utf-8")

    def run(formula, params, reject=None):
        inputfile.write_text(json.dumps(params), encoding="utf-8")
        p = subprocess.run([cli, "run", formula, "--input", inputfile],
                           capture_output=True, timeout=15)
        if reject:
            assert p.returncode == 1 and not p.stdout
            assert json.loads(p.stderr)["code"] == reject
            return
        assert p.returncode == 0 and not p.stderr
        return json.loads(p.stdout)

    inspected = run(audit, data)
    assert inspected == golden
    projected = [data["columns"]] + [[row[k] for k in data["columns"]] for row in data["rows"]]
    written = list(csv.reader(StringIO(run(export, data)["locations"], newline="")))
    assert len(projected) == len(written) and all(len(a)==len(b) for a,b in zip(projected,written))
    changed = [{"row":i,"column":j} for i,(a,b) in enumerate(zip(projected,written))
               for j,(before,after) in enumerate(zip(a,b)) if before!=after]
    assert inspected["locations"] == changed
    bad = deepcopy(data)
    del bad["rows"][1]["=note"]
    run(audit,bad,reject="invalid_input")

print("CSV preflight: advisory coordinates match actual exporter, including header; no values or partial failure output.")
