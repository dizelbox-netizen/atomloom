"""Run a synthetic one-shot observation audit across real native processes."""
import copy
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timedelta, timezone
import json
from pathlib import Path
import subprocess
import sys
from threading import Barrier
from tempfile import TemporaryDirectory

here = Path(__file__).resolve().parent
binary = Path(sys.argv[1]).resolve(strict=True)
text, portable = here / "flow.loom", here / "flow.loom.json"
payload = here / "input.json"
expected = json.loads((here / "expected.json").read_bytes())
source = "urn:synthetic:observation-audit"
kind = "observation.scoped-report.v1"
run_id = "synthetic-evidence-001"

def native(*args):
    return subprocess.check_output([binary, *args], timeout=12)


assert native("compile-text", text) == portable.read_bytes()
baseline = native("run-text", text, "--input", payload)
assert native("run", portable, "--input", payload) == baseline
assert json.loads(baseline) == expected

now = datetime.now(timezone.utc)
def stamp(t):
    return t.isoformat(timespec="microseconds").replace("+00:00", "Z")

with TemporaryDirectory(prefix="atomloom-observation-event-") as scratch:
    tmp = Path(scratch)
    store = tmp / "private"
    store.mkdir(mode=0o700)
    common = ["--store", store, "--id", run_id]
    event = {
        "specversion":"1.0", "id":"synthetic-report-001",
        "source":source, "type":kind, "time":stamp(now),
        "data":json.loads(payload.read_bytes()),
    }

    def write(name, value):
        path = tmp / name
        with path.open("x", encoding="utf-8") as handle:
            path.chmod(0o600)
            handle.write(json.dumps(value, ensure_ascii=False))
        return path

    good = write("event.json", event)
    wrong = write("unmatched-source.json", event | {"source":"urn:synthetic:other-audit"})
    edited = copy.deepcopy(event)
    edited["data"]["reports"][0]["complete"] = False
    changed = write("changed-replay.json", edited)

    def call(cmd, *args, error=None):
        result = subprocess.run([binary, cmd, *args, *common], capture_output=True, timeout=12)
        if error is not None:
            assert result.returncode != 0 and not result.stdout, result
            code = json.loads(result.stderr)
            assert code["code"] == error, code
            assert b"seen-a" not in result.stderr and b"9223372036854775807" not in result.stderr
            return
        assert result.returncode == 0 and not result.stderr, result
        report = json.loads(result.stdout)
        if cmd != "event-result":
            allowed = {"id","status","revision","plan_sha256"}
            if cmd == "event-signal":
                allowed.add("accepted")
            if cmd == "event-status" and "--at" in args:
                allowed.add("event_gate")
            assert set(report) == allowed and report["id"] == run_id, report
        return report

    armed = call("event-arm", text, "--source", source, "--type", kind,
                 "--not-before", stamp(now-timedelta(minutes=1)), "--deadline", stamp(now+timedelta(minutes=5)))
    assert armed["status"] == "waiting"
    status = call("event-status", "--at", stamp(now))
    assert status["status"] == "waiting" and status["event_gate"]["phase"] == "waiting"
    assert status["plan_sha256"] == armed["plan_sha256"] and status["revision"] == armed["revision"]
    original_revision = str(armed["revision"])
    call("event-result", error="conflict")
    call("event-signal", portable, "--revision", original_revision, "--event", wrong, error="policy_denied")
    assert call("event-status")["revision"] == armed["revision"]
    queued = call("event-signal", portable, "--revision", original_revision, "--event", good)
    assert queued["status"] == "queued" and queued["accepted"] is True
    assert queued["plan_sha256"] == armed["plan_sha256"]
    call("event-result", error="conflict")
    call("event-tick", portable, "--revision", original_revision, error="conflict")
    current_revision = str(queued["revision"])
    # The host-side barrier coordinates two process launches without private CLI
    # hooks or an assumption that both handlers execute simultaneously.
    barrier = Barrier(2)
    def contend(plan):
        barrier.wait(timeout=5)
        return subprocess.run(
            [binary, "event-tick", plan, "--revision", current_revision, *common],
            capture_output=True, timeout=12,
        )

    with ThreadPoolExecutor(max_workers=2) as pool:
        futures = [pool.submit(contend, plan) for plan in (text, portable)]
        attempts = [future.result(timeout=15) for future in futures]
    wins = [r for r in attempts if r.returncode == 0]
    losses = [r for r in attempts if r.returncode != 0]
    assert len(wins) == len(losses) == 1, attempts
    assert not losses[0].stdout and json.loads(losses[0].stderr)["code"] == "conflict", losses[0]
    assert b"seen-a" not in losses[0].stderr and b"9223372036854775807" not in losses[0].stderr
    assert not wins[0].stderr
    complete = json.loads(wins[0].stdout)
    assert complete["status"] == "succeeded" and complete["plan_sha256"] == armed["plan_sha256"]
    assert call("event-status") == complete
    assert call("event-result") == expected
    call("event-tick", portable, "--revision", current_revision, error="conflict")
    repeat = call("event-signal", portable, "--revision", original_revision, "--event", good)
    assert repeat == dict(complete, accepted=False)
    call("event-signal", portable, "--revision", str(complete["revision"]), "--event", changed, error="conflict")
    assert call("event-result") == expected

print("Durable observation audit: native parity, exact evidence, simultaneous admission fencing, and replay verified.")
