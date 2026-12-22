"""Exercise a deliberate stock CLI event-result to pure Worker handoff offline."""
from concurrent.futures import ThreadPoolExecutor
import copy
from datetime import datetime, timedelta, timezone
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
from threading import Barrier

HERE = Path(__file__).resolve().parent
CLI = Path(sys.argv[1]).resolve(strict=True)
EVENT = HERE / "event.loom"
WORKER = HERE / "worker.loom"
SOURCE = "urn:synthetic:observation-worker-bridge"
TYPE = "observation.audit.v1"
EVENT_PIN = "e106cd068535ca192be72377660a24684aa148ac2849c2d2e132208798e93195"
WORKER_PIN = "8ef32f8fa43721ad0ecb6cfe5a4f67b2829ad2695a2feb8288517a3cd9e9d8b0"
RUN = "local-audit-001"
EVENT_ID = "local-observation-001"
# Fixed fixture correlation; not an authorization, routing rule, or generic trigger.
JOB = f"{RUN}-{EVENT_ID}-summary"


def raw_call(*args):
    return subprocess.run([CLI, *args], capture_output=True, timeout=15)


def checked(done, *, error=None):
    if error is not None:
        assert done.returncode != 0 and not done.stdout, done
        assert json.loads(done.stderr)["code"] == error, done.stderr
        return None
    assert done.returncode == 0 and not done.stderr, done.stderr
    return json.loads(done.stdout)


def load(name):
    return json.loads((HERE / name).read_bytes())


def stamp(t):
    return t.isoformat(timespec="microseconds").replace("+00:00", "Z")


assert checked(raw_call("contract-text", EVENT))["plan_hash"] == EVENT_PIN
assert checked(raw_call("contract-text", WORKER))["plan_hash"] == WORKER_PIN

with TemporaryDirectory(prefix="atomloom-observation-worker-") as private:
    root = Path(private)
    events, queue = root / "events", root / "queue"
    events.mkdir(mode=0o700)
    queue.mkdir(mode=0o700)
    now = datetime.now(timezone.utc)

    def event(op, *args, error=None):
        result = checked(raw_call(op, *args, "--store", events, "--id", RUN), error=error)
        if result is not None and op != "event-result":
            allowed = {"id", "status", "revision", "plan_sha256"}
            if op == "event-signal":
                allowed.add("accepted")
            assert result["id"] == RUN and set(result) == allowed
        return result

    def work(op, *args, error=None):
        return checked(raw_call(op, "--dir", queue, *args), error=error)

    def packet(path, obj):
        path.write_text(json.dumps(obj, ensure_ascii=False), encoding="utf-8")
        path.chmod(0o600)
        return path

    env = {"specversion": "1.0", "id": EVENT_ID, "source": SOURCE,
           "type": TYPE, "time": stamp(now), "data": load("input.json")}
    original = packet(root / "event.json", env)
    changed = copy.deepcopy(env)
    changed["data"]["reports"][0]["complete"] = False
    altered = packet(root / "replayed-with-different-content.json", changed)

    armed = event("event-arm", EVENT, "--source", SOURCE, "--type", TYPE,
                  "--not-before", stamp(now - timedelta(minutes=1)),
                  "--deadline", stamp(now + timedelta(minutes=5)))
    assert armed["status"] == "waiting" and armed["plan_sha256"] == EVENT_PIN
    event("event-result", error="conflict")
    accepted = event("event-signal", EVENT, "--revision", str(armed["revision"]), "--event", original)
    assert accepted["status"] == "queued" and accepted["accepted"] is True
    event("event-result", error="conflict")
    terminal = event("event-tick", EVENT, "--revision", str(accepted["revision"]))
    assert terminal["status"] == "succeeded"
    assert event("event-result") == load("expected-event.json")

    # Deliberate operator bridge: only committed event output from a fresh stock
    # process, correlated to a fixture job ID. No trigger or atomic two-store tx.
    handoff = event("event-result")
    spec = checked(raw_call("compile-text", WORKER))
    job = packet(root / "job.json", {
        "schema": 1, "id": JOB, "max_attempts": 2, "formula": spec, "inputs": handoff,
    })
    pins = checked(raw_call("queue-check-job", "--job", job))
    assert set(pins) == {"plan_sha256", "task_sha256"} and pins["plan_sha256"] == WORKER_PIN

    def match_args(dir):
        return ("queue-match-job", "--dir", dir, "--job", JOB,
                "--expect-plan", pins["plan_sha256"], "--expect-task", pins["task_sha256"])

    # A new process writes the intended job but the operator receives no
    # response body. This drops an acknowledgement, not the store commit.
    admission = subprocess.run([CLI, "queue-submit", "--dir", queue, "--job", job],
                               stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, timeout=15)
    assert admission.returncode == 0 and not admission.stderr
    admitted = (queue / "state.json").read_bytes()
    assert checked(raw_call(*match_args(queue))) == {"status": "queued", "attempt": 0}
    assert (queue / "state.json").read_bytes() == admitted

    # An independent store with the same ID and plan but a different input
    # must not be mistaken for our admission after a lost response.
    other_queue = root / "other-queue"
    other_queue.mkdir(mode=0o700)
    other_job = json.loads(job.read_bytes())
    other_job["inputs"]["review"] = other_job["inputs"]["review"][:-1]
    other = packet(root / "other-job.json", other_job)
    other_pins = checked(raw_call("queue-check-job", "--job", other))
    assert other_pins["plan_sha256"] == WORKER_PIN and other_pins["task_sha256"] != pins["task_sha256"]
    checked(raw_call("queue-submit", "--dir", other_queue, "--job", other))
    other_state = (other_queue / "state.json").read_bytes()
    checked(raw_call(*match_args(other_queue)), error="conflict")
    assert (other_queue / "state.json").read_bytes() == other_state

    # A new stock coordinator process handles each attempt, independent from
    # event and submit processes. The barrier coordinates admissions only.
    gate = Barrier(2)

    def race(node):
        gate.wait(timeout=5)
        return raw_call("queue-run", "--dir", queue, "--node", node, "--limit", "1")

    with ThreadPoolExecutor(max_workers=2) as pool:
        attempts = [pool.submit(race, name) for name in ("local-a", "local-b")]
        replies = [a.result(timeout=20) for a in attempts]
    winners = 0
    for r in replies:
        if r.returncode:
            checked(r, error="conflict")
            continue
        reply = checked(r)
        if reply == {"processed": 1, "receipts": [{"job": JOB, "attempt": 1, "status": "succeeded"}]}:
            winners += 1
        else:
            assert reply == {"processed": 0, "receipts": []}, reply
    assert winners == 1
    oracle = {"job": JOB, "status": "succeeded", "result": load("expected-worker.json")}
    assert work("queue-result", "--job", JOB) == oracle
    assert checked(raw_call(*match_args(queue))) == {"status": "succeeded", "attempt": 1}
    assert work("queue-job-status", "--job", JOB) == {"status":"succeeded","attempt":1,"max_attempts":2}
    before_event = (events / "state.json").read_bytes()
    before_queue = (queue / "state.json").read_bytes()
    replay = event("event-signal", EVENT, "--revision", str(armed["revision"]), "--event", original)
    assert replay == dict(terminal, accepted=False)
    event("event-signal", EVENT, "--revision", str(terminal["revision"]), "--event", altered, error="conflict")
    work("queue-submit", "--job", job, error="conflict")
    assert work("queue-run", "--node", "local-a", "--limit", "2") == {"processed":0,"receipts":[]}
    assert event("event-result") == load("expected-event.json")
    assert work("queue-result", "--job", JOB) == oracle
    assert (events / "state.json").read_bytes() == before_event
    assert (queue / "state.json").read_bytes() == before_queue

print("Stock event→Worker: lost reply recovered by exact identity, different task refused, one result and exact replay verified.")
