"""Verify stock import workspace transport separately, without executing it."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

ROOT = Path(__file__).resolve().parent
binary = Path(sys.argv[1]).resolve(strict=True)
command = [binary, "import-arazzo",
           *(ROOT / (name + ".json") for name in ("workflow", "source", "mapping")),
           "--source-alias", "./fixture.json", "--workflow", "arithmetic"]


def native(*args, error=None):
    run = subprocess.run(args, capture_output=True, timeout=20)
    if error:
        assert run.returncode and not run.stdout
        assert json.loads(run.stderr)["code"] == error
        assert b"private_sample" not in run.stderr
        return None
    if run.returncode or run.stderr:
        raise ValueError("unexpected local native diagnostic")
    return run.stdout


review = json.loads(native(*command))
assert review["status"] == "import_review_only" and "document" in review
pin = review["plan_hash"]
with TemporaryDirectory(prefix="atomloom-arazzo-workspace-") as temp:
    root = Path(temp)
    sample, out, absent = (root / name for name in ("sample.json", "review.json", "not-opened.json"))
    native(*command, "--expect-plan", "0" * 64, "--workspace-inputs", absent, error="conflict")
    typed = b'{\n "a":9223372036854775807\n}\n'
    sample.write_bytes(typed)
    workspace = native(*command, "--expect-plan", pin, "--workspace-inputs", sample)
    doc = json.loads(workspace)
    assert doc["format"] == "atomloom.studio.workspace" and doc["version"] == 1
    assert doc["inputs"].encode() == typed and json.loads(doc["formula"]) == review["document"]
    out.write_bytes(workspace)
    checked = json.loads(native(binary, "check-workspace", out,
                                "--expect-workspace", hashlib.sha256(workspace).hexdigest()))
    assert checked["plan_hash"] == pin
    # This sample would overflow the first operation if executed, so these
    # successful checks also distinguish compilation from actual execution.
    for malformed in (b'{"a":"private_sample"}', b'{"a":true}', b'{"a":1,"a":2}',
                      b'{"a":1,"private_sample":1}', b'{}', b'{"a":9223372036854775808}'):
        sample.write_bytes(malformed)
        native(*command, "--expect-plan", pin, "--workspace-inputs", sample, error="invalid_input")
print("Arazzo workspace: exact MaxInt64 sample, checked without execution, stale and invalid rejected.")
