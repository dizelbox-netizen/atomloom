"""Exercise retry exhaustion using a real stock pure archive lookup, not a timeout."""
from datetime import datetime, timedelta, timezone
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys
from tempfile import TemporaryDirectory
import time

FIXTURE = Path(__file__).resolve().parent.parent / "tar-inspection" / "input.json"
ARCHIVE_SHA = "19f36777fd5b5868b3f571c514c3bf13f7728b008ca314423953f33b4377e146"
FORMULA = {
    "schema": 1, "name": "lookup-archive-report",
    "inputs": {"data": "string", "path": "string"},
    "steps": [{"id": "item", "use": "archive.tar_read_text@1.0.0",
               "with": {"data": {"ref": "inputs.data"}, "path": {"ref": "inputs.path"}}}],
    "outputs": {"text": {"ref": "steps.item"}},
}
MISSING = "archive-missing-report"
PRESENT = "archive-present-report"


def before_and_epoch(deadline):
    match = re.fullmatch(r"(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d)(\.\d{1,9})?Z", deadline)
    assert match, "expected a UTC retry deadline"
    whole, fraction = match.groups()
    base = datetime.fromisoformat(whole).replace(tzinfo=timezone.utc)
    before = (base - timedelta(seconds=1)).strftime("%Y-%m-%dT%H:%M:%S") + (fraction or "") + "Z"
    nanos = int((fraction or ".0")[1:].ljust(9, "0"))
    return before, int(base.timestamp()) * 1_000_000_000 + nanos


def wait_due(epoch_ns):
    cap = time.monotonic() + 4
    while (remaining := epoch_ns - time.time_ns()) > 0:
        if time.monotonic() >= cap:
            raise AssertionError("local clock did not reach the committed retry deadline")
        time.sleep(min(0.05, remaining / 1e9))


def check(binary):
    with FIXTURE.open("rb") as source:
        raw = source.read(64 * 1024 + 1)
    assert len(raw) <= 64 * 1024 and hashlib.sha256(raw).hexdigest() == ARCHIVE_SHA
    archived = json.loads(raw)
    assert archived["path"] == "reports/summary.txt"

    with TemporaryDirectory(prefix="atomloom-queue-archive-") as tmp:
        scratch = Path(tmp)
        queue = scratch / "private-store"
        state_file = queue / "state.json"

        def call(op, *args, error=None):
            result = subprocess.run([binary, op, "--dir", queue, *args], capture_output=True, timeout=15)
            if error is not None:
                assert result.returncode == 1 and result.stdout == b"", op
                assert json.loads(result.stderr)["code"] == error, (op, result.stderr)
                return None
            assert result.returncode == 0 and result.stderr == b"", (op, result.stderr)
            return json.loads(result.stdout)

        def job(id, path):
            file = scratch / (id + ".json")
            file.write_text(json.dumps({"schema": 1, "id": id, "max_attempts": 2,
                                        "formula": FORMULA, "inputs": {"data": archived["data"], "path": path}}))
            return file

        def attempt(id, number, status, node, code=None):
            receipt = {"job": id, "attempt": number, "status": status}
            if code is not None:
                receipt["code"] = code
            assert call("queue-run", "--node", node, "--limit", "1") == {"processed": 1, "receipts": [receipt]}

        dead = job(MISSING, "reports/not-present.txt")
        assert call("queue-submit", "--job", dead) == {"job": MISSING, "attempt": 0, "status": "queued"}
        attempt(MISSING, 1, "retrying", "local-a", "source_unavailable")
        persisted = state_file.read_bytes()
        retry = call("queue-job-status", "--job", MISSING)
        retry_meta = {"status": "retrying", "attempt": 1, "max_attempts": 2, "code": "source_unavailable"}
        assert retry == {**retry_meta, "deadline": retry["deadline"]}
        deadline = retry["deadline"]
        before, epoch_ns = before_and_epoch(deadline)
        assert call("queue-job-status", "--job", MISSING, "--at", before) == {**retry, "timing": "retry_waiting"}
        assert call("queue-job-status", "--job", MISSING, "--at", deadline) == {**retry, "timing": "retry_due"}
        call("queue-result", "--job", MISSING, error="temporary")
        assert state_file.read_bytes() == persisted

        wait_due(epoch_ns)
        attempt(MISSING, 2, "rejected", "local-b", "limit")
        terminal = state_file.read_bytes()
        rejected = {"status": "rejected", "attempt": 2, "max_attempts": 2, "code": "limit"}
        assert call("queue-job-status", "--job", MISSING, "--at", deadline) == rejected
        call("queue-result", "--job", MISSING, error="source_unavailable")
        assert call("queue-run", "--node", "local-a", "--limit", "8") == {"processed": 0, "receipts": []}
        call("queue-submit", "--job", dead, error="conflict")
        assert state_file.read_bytes() == terminal

        good = job(PRESENT, archived["path"])
        assert call("queue-submit", "--job", good) == {"job": PRESENT, "attempt": 0, "status": "queued"}
        attempt(PRESENT, 1, "succeeded", "local-a")
        current = state_file.read_bytes()
        assert call("queue-result", "--job", PRESENT) == {
            "job": PRESENT, "status": "succeeded", "result": {"text": "Inspection ready\n"},
        }
        assert call("queue-job-status", "--job", MISSING) == rejected
        assert state_file.read_bytes() == current


if __name__ == "__main__":
    if not sys.platform.startswith(("darwin", "linux", "freebsd")):
        print("SKIP: native private queue store unavailable on this platform.")
    else:
        check(Path(sys.argv[1]).resolve(strict=True))
        print("Stock archive queue: source unavailable → retry → exhausted rejection; no third attempt; present report succeeds.")
