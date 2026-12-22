import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile

CLI = Path(sys.argv[1]).resolve(strict=True)
EXAMPLES = Path(sys.argv[2]).resolve(strict=True)
SQL = EXAMPLES / "sqlite-index-audit"
FOLD = EXAMPLES / "pure-fold"
SOURCE = SQL / "AtomLoom-Saved-SQLite-Index-Audit-Workspace.json"
SOURCE_SHA = "4a59f3ee7e3162635a05f89d2e79679b1ad6e12bb827471363d8fd9ce8c9d7f4"
PLAN = "ff94576aa44ad83fbef7be86582b9cc8501ce2acfff1fadf087027c00c21c66d"
BUNDLE_PLAN = "c432037a0e539cfb64e50764733f8bb2f969b989bc46b5882d1aae595ffe6488"
JOB = "sqlite-audit-review"


def native(*args, error=None):
    p = subprocess.run([CLI, *args], stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                       stdin=subprocess.DEVNULL, timeout=20, check=False)
    if error is not None:
        assert p.returncode and not p.stdout, args[0]
        assert json.loads(p.stderr)["code"] == error, (args[0], p.stderr)
        return None
    assert not p.returncode and not p.stderr, (args[0], p.stderr)
    return p.stdout


def read(*args):
    return json.loads(native(*args))


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def export(path, workspace, plan, error=None):
    return native("workspace-job", path, "--expect-workspace", workspace, "--expect-plan", plan,
                  "--id", JOB, "--max-attempts", "2", error=error)


with tempfile.TemporaryDirectory(prefix="atomloom-workspace-job-") as tmp:
    root = Path(tmp)
    store, job = root / "queue", root / "review.json"
    raw = export(SOURCE, SOURCE_SHA, PLAN)
    assert not any(root.iterdir()), "workspace-job must not contact a store"
    assert sha(SOURCE.read_bytes()) == SOURCE_SHA
    source = json.loads(SOURCE.read_bytes())
    sample = json.loads(source["inputs"])
    body = json.loads(raw)
    assert set(body) == {"schema", "id", "formula", "inputs", "max_attempts"}
    assert body["inputs"] == sample and body["id"] == JOB and body["max_attempts"] == 2
    job.write_bytes(raw)
    bound = read("queue-check-job", "--job", job)
    assert bound["plan_sha256"] == PLAN
    args = "--dir", store, "--job", JOB, "--expect-plan", PLAN, "--expect-task", bound["task_sha256"]
    assert not store.exists()
    assert read("queue-submit", "--dir", store, "--job", job, "--include-identity") == {
        "job": JOB, "status": "queued", "attempt": 0, **bound,
    }
    run = read("queue-run", "--dir", store, "--node", "local-a", "--limit", "1")
    assert run["processed"] == 1 and run["receipts"][0]["status"] == "succeeded"
    result = read("queue-result-pinned", *args)
    assert result["result"] == json.loads((SQL / "expected.json").read_bytes()), result.keys()
    assert result["result"] == read("run-workspace", SOURCE, "--expect-plan", PLAN)

    # Legitimate sample edit: same reviewed formula plan, intentionally different task.
    edited, new_job = root / "edited.json", root / "edited-job.json"
    typed = json.loads(source["inputs"])
    typed["after_columns"] = typed["before_columns"]
    typed["after_indexes"] = typed["before_indexes"]
    source["inputs"] = json.dumps(typed)
    edited.write_text(json.dumps(source))
    edited_pin = sha(edited.read_bytes())
    export(edited, SOURCE_SHA, PLAN, error="conflict")
    export(edited, edited_pin, "0" * 64, error="conflict")
    new_job.write_bytes(export(edited, edited_pin, PLAN))
    changed = read("queue-check-job", "--job", new_job)
    assert changed["plan_sha256"] == PLAN and changed["task_sha256"] != bound["task_sha256"]

    source["inputs"] = '{"unexpected":"never disclose"}'
    edited.write_text(json.dumps(source))
    export(edited, sha(edited.read_bytes()), PLAN, error="invalid_input")

    # The stock Worker already accepts portable bundles. Preserve definitions
    # and verify the plan + exact signed result independently.
    bundle = native("compile-text", FOLD / "stocktake.loom").decode()
    edited.write_text(json.dumps({
        "format": "atomloom.studio.workspace", "version": 1,
        "formula": bundle, "inputs": (FOLD / "input.json").read_text(),
    }))
    bundle_job = export(edited, sha(edited.read_bytes()), BUNDLE_PLAN)
    bundled = json.loads(bundle_job)
    assert set(bundled["formula"]) == {"schema", "entry", "definitions"}
    assert bundled["inputs"]["initial"] == 9223372036854775803
    second_store = root / "bundle-queue"
    new_job.write_bytes(bundle_job)
    bundle_pins = read("queue-check-job", "--job", new_job)
    assert bundle_pins["plan_sha256"] == BUNDLE_PLAN
    read("queue-submit", "--dir", second_store, "--job", new_job)
    read("queue-run", "--dir", second_store, "--node", "local-a", "--limit", "1")
    second = read("queue-result-pinned", "--dir", second_store, "--job", JOB,
                  "--expect-plan", BUNDLE_PLAN, "--expect-task", bundle_pins["task_sha256"])
    assert second["result"] == {"balance": 9223372036854775806}

    # Export an authored multi-formula Workspace directly, without a manual
    # conversion step. Compare independently generated portable definitions.
    historical = EXAMPLES / "two-revision-worker-replay"
    historical_ws = historical / "AtomLoom-Historical-Replay-Workspace.json"
    historical_pin = "f96245d1bfea709c9feaabd234559a53fa43255be4fe43f17f760146d67a0912"
    historical_plan = "1ad4694f999fb6cc3649e753ce300e99d1ee64aecc34d2c683666f2741c3d5d6"
    historical_golden = (historical / "historical-output.json").read_bytes()
    assert sha(historical_golden) == "e4f8b18cba582168bfe448d8ef8b7a569d35780324c84389e8c63ebc4d9a719e"
    third_store = root / "historical-queue"
    historical_job = export(historical_ws, historical_pin, historical_plan)
    assert not third_store.exists()
    assert json.loads(historical_job)["formula"] == read("compile-text", historical / "historical.loom")
    new_job.write_bytes(historical_job)
    historical_pins = read("queue-check-job", "--job", new_job)
    assert historical_pins["plan_sha256"] == historical_plan
    read("queue-submit", "--dir", third_store, "--job", new_job)
    third = read("queue-run", "--dir", third_store, "--node", "local-a", "--limit", "1")
    assert third["processed"] == 1 and third["receipts"][0]["status"] == "succeeded"
    actual = read("queue-result-pinned", "--dir", third_store, "--job", JOB, "--expect-plan",
                  historical_plan, "--expect-task", historical_pins["task_sha256"])
    assert actual["result"] == json.loads(historical_golden)

print("Workspace job export: exact SQLite, portable-bundle and authored-bundle queue results; changed sample changed task")
