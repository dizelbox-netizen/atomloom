"""Actual native import and separate, intentional pure formula execution."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

ROOT = Path(__file__).resolve().parent
binary = Path(sys.argv[1]).resolve(strict=True)
workflow, source, mapping = (ROOT / (name + ".json") for name in ("workflow", "source", "mapping"))


def invoke(*args, reject=False):
    run = subprocess.run([binary, *args], capture_output=True, timeout=15)
    if reject:
        if not run.returncode or run.stdout or json.loads(run.stderr)["code"] != "invalid_input":
            raise ValueError("unexpected unsafe result")
        return None
    if run.returncode or run.stderr:
        raise ValueError("unexpected native failure")
    return json.loads(run.stdout)


report = invoke("import-arazzo", workflow, source, mapping, "--source-alias", "./fixture.json",
                "--workflow", "arithmetic")
assert report["status"] == "import_review_only"
for field, f in (("arazzo_sha256", workflow), ("source_sha256", source), ("mapping_sha256", mapping)):
    assert report[field] == hashlib.sha256(f.read_bytes()).hexdigest()
assert report["document"]["steps"][1]["depends_on"] == ["sum"]
with TemporaryDirectory(prefix="atomloom-arazzo-check-") as directory:
    d = Path(directory)
    formula, inputs = d / "flow.json", d / "input.json"
    formula.write_text(json.dumps(report["document"]))
    inputs.write_text('{"a":2}')
    assert invoke("explain", formula)["hash"] == report["plan_hash"]
    assert invoke("run", formula, "--input", inputs) == json.loads((ROOT / "expected.json").read_text())
    for bad in ("remote", "unsupported"):
        doc = json.loads(workflow.read_text())
        if bad == "remote":
            doc["sourceDescriptions"][0]["url"] = "https://example.invalid/spec.json"
        else:
            doc["workflows"][0]["steps"][0]["onSuccess"] = []
        changed = d / (bad + ".json")
        changed.write_text(json.dumps(doc))
        invoke("import-arazzo", changed, source, mapping, "--source-alias", "./fixture.json",
               "--workflow", "arithmetic", reject=True)
    invoke("import-arazzo", workflow, source, mapping, "--source-alias",
           "https://example.invalid/spec.json", "--workflow", "arithmetic", reject=True)
print("Arazzo import: review-only provenance, explicit pure result 10, remote and unsupported rejected.")
