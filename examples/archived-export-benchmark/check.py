"""Verify pinned archive replay and rejection using the trusted native CLI."""
import hashlib
import json
from pathlib import Path
import shutil
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
BINARY = Path(sys.argv[1]).resolve(strict=True)
REVIEW = "b48211dcf3312568ec8c00850ba4d0b075667e6ff8d539f871b79e928b5ed03f"
PLANS = ["f1902219b6b3536765a720b1af9a595ea843b1cf97841b4683ea3149fb6413d1",
         "28a36365865d98a58d99bc3d003f4b6a64584b79baacdbf0955911cf46acecd2"]


def invoke(archive, pin=REVIEW, error=None):
    result = subprocess.run([sys.executable, "-I", "-B", HERE / "run.py", "--atomloom", BINARY,
                             "--archive", archive, "--expect-review", pin], capture_output=True, timeout=18)
    if error:
        assert result.returncode == 1 and result.stdout == b"" and result.stderr == error.encode()+b"\n", result
        return
    assert result.returncode == 0 and result.stderr == b"", result
    for absent in (b"9223372036854775807", b"override_state", b"closed_confirmed", b"archived_batch"):
        assert absent not in result.stdout
    return json.loads(result.stdout)


archive = HERE / "archive"
report = invoke(archive)
old, new = report["candidates"]
assert report["status"] == "draft_benchmark" and report["cases"] == 1
assert [old["plan_hash"], new["plan_hash"]] == PLANS
assert [(row["correct"], row["wrong"], row["failed"], row["comparable"]) for row in (old, new)] == [
    (1, 0, 0, True), (0, 1, 0, True)]
invoke(archive, pin="0"*64, error="conflict")
with TemporaryDirectory(prefix="atomloom-archive-proof-") as temp:
    revision = Path(temp) / "archive"
    shutil.copytree(archive, revision)
    for name in ("before.json", "after.json", "profile.json", "oracle.jsonl", "candidate.loom"):
        path = revision / name
        raw = path.read_bytes()
        path.write_bytes(raw + b"\n")
        invoke(revision, error="conflict")
        path.write_bytes(raw)
    metadata_path = revision / "review.json"
    original = metadata_path.read_bytes()
    metadata = json.loads(original)
    metadata["plans"]["candidate.loom"] = "0"*64
    updated = json.dumps(metadata).encode()
    metadata_path.write_bytes(updated)
    invoke(revision, pin=hashlib.sha256(updated).hexdigest(), error="conflict")
    metadata = json.loads(original)
    oracle = revision / "oracle.jsonl"
    oracle.write_bytes(oracle.read_bytes().splitlines()[0] + b"\n")
    metadata["files"]["oracle.jsonl"] = hashlib.sha256(oracle.read_bytes()).hexdigest()
    updated = json.dumps(metadata).encode()
    metadata_path.write_bytes(updated)
    invoke(revision, pin=hashlib.sha256(updated).hexdigest(), error="invalid_input")
print("Archived export benchmark: baseline 1/1, reversed priority 0/1, stale archives and incomplete oracle rejected.")
