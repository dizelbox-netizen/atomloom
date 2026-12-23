"""Native stock CLI: durable same-store scheduler→Worker admission and replay."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
CLI = Path(sys.argv[1]).resolve(strict=True)
PLAN = HERE / "schedule.loom"
WORKER = HERE / "worker.loom"
EXPECTED = {"n": 9223372036854775807}


def call(*args, error=None, discard=False):
    r = subprocess.run([CLI, *args], stdin=subprocess.DEVNULL,
                       stdout=subprocess.DEVNULL if discard else subprocess.PIPE,
                       stderr=subprocess.PIPE, timeout=15)
    if error:
        assert r.returncode == 1 and not r.stdout, r
        assert json.loads(r.stderr)["code"] == error, r.stderr
        return
    assert r.returncode == 0 and not r.stderr, r.stderr
    return None if discard else json.loads(r.stdout)


with TemporaryDirectory(prefix="atomloom-scheduled-worker-") as private:
    root = Path(private)
    store = root / "same-store"
    initial = root / "initial.json"
    initial.write_text(json.dumps(EXPECTED))
    doc = root / "worker.json"
    doc.write_text(json.dumps(call("compile-text", WORKER)))
    sp = call("contract-text", PLAN)["plan_hash"]
    wp = call("contract-text", WORKER)["plan_hash"]
    prefix = ("watch", PLAN, "--state-dir", store, "--once", "--every", "720h",
              "--initial", initial, "--expect-plan", sp, "--enqueue-worker", doc)
    call(*prefix, "--expect-worker-plan", "0" * 64, "--worker-attempts", "2", error="invalid_version")
    assert not store.exists()
    args = (*prefix, "--expect-worker-plan", wp, "--worker-attempts", "2")
    commit = call(*args)
    assert commit["ran"] and commit["record"]["ticks"] == 1
    pin = commit["record"]["worker"]
    assert set(pin) == {"job", "plan_sha256", "task_sha256"} and pin["plan_sha256"] == wp
    query = ("--dir", store, "--job", pin["job"], "--expect-plan", wp,
             "--expect-task", pin["task_sha256"])
    before = (store / "state.json").read_bytes()
    assert call("queue-match-job", *query) == {"status": "queued", "attempt": 0}
    again = call(*args)
    assert not again["ran"] and again["record"]["worker"] == pin
    assert (store / "state.json").read_bytes() == before
    call(*prefix, "--expect-worker-plan", wp, "--worker-attempts", "3", error="conflict")
    assert (store / "state.json").read_bytes() == before
    # New stock coordinator process invokes the fixed pure Worker child.
    # Deliberately lose response bytes, not the durable completion.
    call("queue-run", "--dir", store, "--node", "local-a", "--limit", "1", discard=True)
    result = call("queue-result-pinned", *query)
    assert result == {"job": pin["job"], "status": "succeeded", "attempt": 1, "result": EXPECTED}
    final = (store / "state.json").read_bytes()
    assert call("queue-run", "--dir", store, "--node", "local-b", "--limit", "1") == {"processed": 0, "receipts": []}
    assert call("queue-result-pinned", *query) == result
    assert not call(*args)["ran"] and (store / "state.json").read_bytes() == final
    failing = root / "failing.loom"
    failing.write_text("""loom 1; formula failing_schedule; input state: object; input config: object;
input tick: int64; input scheduled_at: int64;
let missing = object.get_object@1.0.0(object=$inputs.state, field="missing");
output state=$inputs.state; output result=$steps.missing;""")
    fp = call("contract-text", failing)["plan_hash"]
    failed_store = root / "failed-store"
    failure = call("watch", failing, "--state-dir", failed_store, "--once", "--every", "720h",
                   "--initial", initial, "--expect-plan", fp, "--enqueue-worker", doc,
                   "--expect-worker-plan", wp, "--worker-attempts", "2")
    assert failure["ran"] and failure["record"]["failed"] == 1 and "error" in failure["record"]
    assert "worker" not in failure["record"]
    failed_bytes = (failed_store / "state.json").read_bytes()
    call("queue-status", "--dir", failed_store, error="source_unavailable")
    assert (failed_store / "state.json").read_bytes() == failed_bytes
print("Same-store scheduled pure Worker: exact MaxInt64, committed admission, lost completion reply, replay and failed-slot no-admission verified.")
