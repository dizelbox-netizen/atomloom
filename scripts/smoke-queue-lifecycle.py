"""Run trusted synthetic jobs through the built coordinator and its own subprocess."""
import json
from pathlib import Path
import subprocess
import sys

cli, fixture, scratch = map(Path, sys.argv[1:])
store = scratch / "queue-lifecycle"
bad_store = scratch / "queue-rejected"


def request(*args, error=None):
    done = subprocess.run([cli, *args], timeout=20, capture_output=True)
    if error:
        if done.returncode != 1 or done.stdout or json.loads(done.stderr)["code"] != error:
            raise SystemExit("Unexpected rejection shape")
        return None
    if done.returncode or done.stderr:
        raise SystemExit(f"Queue command failed: {args[0]} {done.stderr!r}")
    return json.loads(done.stdout)


def require(condition, note):
    if not condition:
        raise SystemExit(note)


request("queue-run", "--dir", store, "--node", "local-a", "--limit", "1", error="source_unavailable")
require(not store.exists(), "queue-run created a missing store")
bad = json.loads((fixture / "max-boundary.json").read_bytes())
bad["inputs"]["n"] = "not a number"
invalid = scratch / "invalid-queue-job.json"
invalid.write_text(json.dumps(bad))
request("queue-submit", "--dir", bad_store, "--job", invalid, error="invalid_input")
require(not bad_store.exists(), "invalid submission created state")
expected = {"max-boundary": 2**63-1, "min-boundary": -(2**63)}
for job in expected:
    queuing = request("queue-submit", "--dir", store, "--job", fixture / f"{job}.json")
    require(queuing == {"job": job, "attempt": 0, "status": "queued"}, "Unexpected submission metadata")
state_file = store / "state.json"
before_duplicate = state_file.read_bytes()
request("queue-result", "--dir", store, "--job", "max-boundary", error="temporary")
require(state_file.read_bytes() == before_duplicate, "Reading a pending result changed state")
request("queue-submit", "--dir", store, "--job", fixture / "max-boundary.json", error="conflict")
require(state_file.read_bytes() == before_duplicate, "Rejected duplicate changed persistent state")
for node, job in zip(("local-a", "local-b"), expected):
    done = request("queue-run", "--dir", store, "--node", node, "--limit", "1")
    require(done == {"processed": 1, "receipts": [{"job": job, "attempt": 1, "status": "succeeded"}]},
            "Unexpected completion metadata")
    entry = json.loads(state_file.read_bytes())["Body"]["Data"]["workerqueue/v1/job/" + job]
    value = entry["Result"]["result"]
    snapshot = state_file.read_bytes()
    result = request("queue-result", "--dir", store, "--job", job)
    require(result == {"job": job, "status": "succeeded", "result": {"result": expected[job]}}
            and type(result["result"]["result"]) is int, "Wrong exact result from read-only CLI")
    require(state_file.read_bytes() == snapshot, "Reading a success changed state")
    require(type(value) is int and value == expected[job], "Stored result did not preserve exact int64 type and value")
status = request("queue-status", "--dir", store)
require(status["counts"]["succeeded"] == 2 and status["counts"]["queued"] == 0,
        "Expected exactly two successful queued jobs")
before_empty = state_file.read_bytes()
require(request("queue-run", "--dir", store, "--node", "local-a", "--limit", "8")
        == {"processed": 0, "receipts": []}, "Completed jobs were executed again")
require(state_file.read_bytes() == before_empty, "Empty run changed persistent state")
print("Queued built self-worker: 2 exact int64 jobs, no duplicate execution or rejected-write side effects.")
