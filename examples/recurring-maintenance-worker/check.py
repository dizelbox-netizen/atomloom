"""Verify an owner-local pinned maintenance job after losing its completion reply."""
import json
from pathlib import Path
import runpy
import subprocess
import sys
from tempfile import TemporaryDirectory

SOURCE = Path(__file__).resolve().parent.parent / "recurring-maintenance-assignment"
PLAN = "68f9c5aaa721b34953492ac05ea2d50622bf55a4626e1d54f0b7b0aab6a2cd1d"
TASK = "03d19ef516062a302db35a1e636e82fafb041ce6f2e3b9ac2f9e3e1f95f98729"
JOB = "maintenance_review"


def require(ok, message):
    if not ok:
        raise SystemExit(message)


def check(cli, work):
    def call(*args, error=None, discard_reply=False):
        r = subprocess.run([cli, *args], cwd=work, stdin=subprocess.DEVNULL,
                           stdout=subprocess.DEVNULL if discard_reply else subprocess.PIPE,
                           stderr=subprocess.PIPE, timeout=10)
        if error:
            require(r.returncode == 1 and not r.stdout and json.loads(r.stderr)["code"] == error,
                    f"Unexpected refusal: {args[0]}")
            return
        require(r.returncode == 0 and not r.stderr, f"Native step failed: {args[0]}")
        return None if discard_reply else json.loads(r.stdout)

    flow, sample = SOURCE / "flow.loom", SOURCE / "input.json"
    independent = runpy.run_path(str(SOURCE / "check.py"))["EXPECTED"]
    require(call("run-text", flow, "--input", sample) == independent, "Maintenance oracle differs")
    formula = call("compile-text", flow)
    inputs = json.loads(sample.read_bytes())
    payload = {"schema": 1, "id": JOB, "formula": formula, "inputs": inputs, "max_attempts": 2}
    reviewed = work / "job.json"
    reviewed.write_text(json.dumps(payload))
    changed = work / "changed.json"
    changed.write_text(json.dumps({**payload, "inputs": {**inputs, "holidays": []}}))
    identity = {"plan_sha256": PLAN, "task_sha256": TASK}
    require(call("queue-check-job", "--job", reviewed) == identity, "Reviewed identity drift")
    alternate = call("queue-check-job", "--job", changed)
    require(alternate["plan_sha256"] == PLAN and alternate["task_sha256"] != TASK, "Holiday did not alter task only")

    store = work / "queue"
    def queue(cmd, *args, **kwargs):
        return call(cmd, "--dir", store, *args, **kwargs)

    require(queue("queue-submit", "--job", reviewed, "--include-identity")
            == {"job": JOB, "status": "queued", "attempt": 0, **identity}, "Queue receipt differs")
    # The worker subprocess completes and exits; the coordinator intentionally learns no reply payload.
    queue("queue-run", "--node", "local-a", "--limit", "1", discard_reply=True)

    # Fresh stock processes inspect the durable committed state, not the lost stdout.
    good = {"job": JOB, "status": "succeeded", "result": independent}
    require(queue("queue-match-job", "--job", JOB, "--expect-plan", PLAN, "--expect-task", TASK)
            == {"status": "succeeded", "attempt": 1}, "Fresh identity reconciliation differs")
    require(queue("queue-result", "--job", JOB) == good, "Fresh result differs")
    settled = (store / "state.json").read_bytes()
    queue("queue-match-job", "--job", JOB, "--expect-plan", PLAN,
          "--expect-task", alternate["task_sha256"], error="conflict")
    queue("queue-submit", "--job", changed, error="conflict")
    queue("queue-submit", "--job", reviewed, error="conflict")
    require(queue("queue-run", "--node", "local-b", "--limit", "1")
            == {"processed": 0, "receipts": []}, "Settled job reran")
    require((store / "state.json").read_bytes() == settled and queue("queue-result", "--job", JOB) == good,
            "Reconciliation changed committed state")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    with TemporaryDirectory(prefix="atomloom-maintenance-worker-") as tmp:
        check(Path(sys.argv[1]).resolve(strict=True), Path(tmp))
    print("Pinned maintenance Worker: lost reply reconciled, changed holiday refused, no second run.")
