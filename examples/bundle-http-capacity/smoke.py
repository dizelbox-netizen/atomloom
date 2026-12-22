
"""Replay a formula-backed HTTP route with the built CLI; no network listener."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory


def main():
    binary = Path(sys.argv[1]).resolve(strict=True)
    source = Path(__file__).with_name("capacity.loom").resolve(strict=True)
    with TemporaryDirectory(prefix="atomloom-bundle-web-") as tmp:
        root = Path(tmp)

        def cli(*args):
            proc = subprocess.run([binary, *args], cwd=root, check=True, capture_output=True, timeout=20)
            return json.loads(proc.stdout)

        compiled = cli("compile-text", source)
        key = "demo.capacity_endpoint@1.0.0"
        app = root / "app.json"
        app.write_text(json.dumps({"schema": 1, "name": "capacity_app", "operations": {key: compiled},
                                  "routes": [{"method": "POST", "path": "/capacity", "use": key, "format": "json",
                                              "output": "result"}]}), encoding="utf-8")
        report = cli("check-app", app)
        assert list(report["operations"]) == [key]
        assert report["routes"][0]["plan"] == report["operations"][key]
        journal = root / "app.lock.json"
        journal.write_text(json.dumps(cli("app-lock", app)), encoding="utf-8")
        cases = root / "replay.json"
        examples = [(60, 3, 20), (61, 3, 20), (9223372036854775807, 1, 9223372036854775807)]
        cases.write_text(json.dumps({"schema": 1, "cases": [
            {"method": "POST", "target": "/capacity", "input": {"demand": d, "workers": w, "per_worker": p},
             "status": 200, "format": "json", "expected": {"capacity": w * p, "overloaded": d > w * p}}
            for d, w, p in examples
        ]}), encoding="utf-8")
        assert cli("replay-app", app, cases, "--lock", journal) == {"passed": True, "cases": 3, "mismatches": []}

        # Separate coordinator/worker invocations must carry the same bundle
        # through the durable queue, not serialize only the entry plan.
        queue = root / "queue"
        payload = {"schema": 1, "id": "capacity", "formula": compiled, "max_attempts": 1,
                   "inputs": {"demand": 9223372036854775807, "workers": 1, "per_worker": 9223372036854775807}}
        job = root / "job.json"
        job.write_text(json.dumps(payload), encoding="utf-8")
        assert cli("queue-submit", "--dir", queue, "--job", job)["status"] == "queued"
        receipts = cli("queue-run", "--dir", queue, "--node", "local-a", "--limit", "1")
        assert receipts["processed"] == 1 and receipts["receipts"][0]["status"] == "succeeded"
        expected = {"job": "capacity", "status": "succeeded",
                    "result": {"result": {"capacity": 9223372036854775807, "overloaded": False}}}
        assert cli("queue-result", "--dir", queue, "--job", "capacity") == expected
        raw = job.read_bytes()
        digest = hashlib.sha256(raw).hexdigest()
        plan = report["operations"][key]
        once = subprocess.run([binary, "worker-run-job", "--expect-plan", plan, "--sha256", digest],
                              cwd=root, check=True, capture_output=True, input=raw, timeout=20)
        assert json.loads(once.stdout) == {"job": "capacity", "sha256": digest, "plan_sha256": plan,
                                         "outputs": expected["result"]}
    print("Bundle HTTP application: locked route, three matching responses, preserved int64 through a durable queue and a pinned worker; no listener.")


if __name__ == "__main__":
    main()
