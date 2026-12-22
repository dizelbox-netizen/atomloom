"""Training, validation and frozen-candidate reproduction only; no holdout access."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

here = Path(__file__).resolve().parent
cli = Path(sys.argv[1]).resolve(strict=True)
goal, train, validation = (here / n for n in ("goal.json","train.json","validation.json"))
frozen = (here / "candidate.json").read_bytes()
reported = json.loads((here / "synthesis.json").read_bytes())
cases = json.loads(train.read_bytes()) + json.loads(validation.read_bytes())
for field in ("case_id", "family"):
    assert len({c[field] for c in cases}) == len(cases)
assert len({json.dumps(c["input"], sort_keys=True) for c in cases}) == len(cases)
assert reported["sha256"] == sha256(frozen).hexdigest() and reported["calls"] == 3
with TemporaryDirectory(prefix="atomloom-csv-readiness-") as tmp:
    for name in ("first.json","second.json"):
        path = Path(tmp) / name
        args = [cli,"synthesize-expression",goal,train,validation,"--out",path]
        proc = subprocess.run(args,capture_output=True,timeout=25)
        assert proc.returncode == 0 and not proc.stderr, proc.stderr
        assert json.loads(proc.stdout) == reported and path.read_bytes() == frozen
        again = subprocess.run(args,capture_output=True,timeout=25)
        assert again.returncode == 1 and not again.stdout and json.loads(again.stderr)["code"] == "conflict",again
        assert path.read_bytes() == frozen
print("Native CSV readiness: disjoint author training/validation and exact frozen candidate reproduction verified; no holdout read.")
