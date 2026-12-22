"""Use different CLI processes to import five synthetic observations."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
fixtures = Path(__file__).resolve().parent


def run(*args, rejected=None):
    r = subprocess.run([cli, *args], capture_output=True, timeout=20)
    if rejected:
        assert r.returncode == 1 and not r.stdout, r
        assert json.loads(r.stderr)["code"] == rejected, r.stderr
        return None
    assert r.returncode == 0 and not r.stderr, r.stderr
    return json.loads(r.stdout)


expected = json.loads((fixtures / "expected.json").read_bytes())
events = json.loads((fixtures / "expected-events.json").read_bytes())

with tempfile.TemporaryDirectory(prefix="atomloom-registry-") as tmp:
    private = Path(tmp)
    store = private / "regional"
    import_scan = ("property-import", "--store", store, "--scan")
    status = ("property-status", "--store", store)
    run(*status, rejected="source_unavailable")
    assert not store.exists()

    statuses = ["active", "active", "missing", "active", "sold_confirmed"]
    for i, b_status in enumerate(statuses, 1):
        update = run(*import_scan, fixtures / f"scan-{i}.json")
        assert update["schema"] == 1 and update["imports"] == i and update["events"] == events[i-1]
        assert update["state"]["listings"][1]["status"] == b_status
        fresh = run(*status)
        assert fresh["state"] == update["state"] and len(fresh["history"]) == i
        assert fresh["history"][-1] == {"captured_at": 100 * i, "complete": i != 2, "events": events[i-1]}
        if i == 3:
            assert update["state"] == expected["omission"]["state"]
        if i == 5:
            assert update["state"] == expected["final"]["state"]

    stored = (store / "state.json").read_bytes()
    run(*import_scan, fixtures / "scan-4.json", rejected="conflict")
    other = json.loads((fixtures / "scan-5.json").read_bytes())
    other.update(scope="другой регион", captured_at=600)
    changed = private / "wrong-scope.json"
    changed.write_text(json.dumps(other), encoding="utf-8")
    run(*import_scan, changed, rejected="conflict")
    assert (store / "state.json").read_bytes() == stored

print("Regional registry: five separate imports, durable exact price history, partial scans safe, missing/reappeared/sold distinct.")
