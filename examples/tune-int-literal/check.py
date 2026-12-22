"""Native tuning demo, followed by a separate native split check."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

ROOT = Path(__file__).resolve().parent
FILE = "542aed2e2be5e363e7a51ed3c861d8d57e28752ba8629cebdae6052cee59fbbf"
PLAN = "179a4f25fa7d7c246669bb045b6614574c7593ec7b80561e90dd2d899ee5979e"
binary = Path(sys.argv[1]).resolve(strict=True)


def native(*args):
    run = subprocess.run([binary, *args], capture_output=True, check=True, timeout=20)
    if run.stderr:
        raise ValueError("unexpected diagnostic")
    return json.loads(run.stdout)


incumbent = ROOT / "incumbent.json"
request = ROOT / "request.json"
draft = native("tune-int-literal", request, incumbent,
               "--expect-file", FILE, "--expect-incumbent", PLAN)
with TemporaryDirectory(prefix="atomloom-tuning-review-") as directory:
    scratch = Path(directory)
    contract, candidate = scratch / "contract.json", scratch / "candidate.json"
    contract.write_text(json.dumps(json.loads(request.read_text())["contract"]))
    candidate.write_text(json.dumps(draft["document"]))
    split = native("compare-drafts-split", contract, incumbent, candidate,
                   ROOT / "regression.json", ROOT / "fresh.json", "--expect-incumbent", PLAN)
expected = json.loads((ROOT / "expected.json").read_text())
actual = {"tuning_status": draft["status"], "selected_value": draft["selected"]["value"],
          "trial_count": draft["trial_count"], "split_status": split["status"]}
for suite in ("regression", "fresh"):
    report = split[suite]
    actual[suite] = {"cases": report["cases"], "incumbent_correct": report["incumbent"]["correct"],
                     "candidate_correct": report["candidate"]["correct"], "improvements": report["improvements"]}
if actual != expected or draft["trials"][-1]["value"] != 9223372036854775807:
    raise ValueError("native tuner or verification did not match the independent golden")
print("Native tuning: exact threshold 7, one known and one fresh case improved; review only.")
