"""Independent acceptance of a Python-to-Studio synthetic review handoff."""

from hashlib import sha256
import json
import shutil
from pathlib import Path
import subprocess
import sys
import tempfile

binary, staged = (Path(arg).resolve(strict=True) for arg in sys.argv[1:])
demo = Path(__file__).resolve().with_name("demo.py")
with tempfile.TemporaryDirectory(prefix="atomloom-bridge-consumer-") as scratch:
    root = Path(scratch)
    workspace = root / "reviewed formula and inputs.json"
    command = [sys.executable, "-I", demo, "--binary", binary, "--examples", staged, "--out", workspace]
    first = subprocess.run(command, cwd=root, capture_output=True, timeout=25, check=True)
    report = json.loads(first.stdout)
    data = workspace.read_bytes()
    decoded = json.loads(data)
    assert report["state"] == "local_preview" and report["formula_id"] == "b-reviewed"
    assert report["workspace_sha256"] == sha256(data).hexdigest()
    assert decoded["format"] == "atomloom.studio.workspace" and decoded["version"] == 1
    assert decoded["formula"].startswith("loom 1;")
    assert json.loads(decoded["inputs"])["now"][0]["source_revision"] == 9223372036854775807
    expected = json.loads((staged / "evaluated-worker-handoff" / "job.json").read_bytes())["expected"]
    assert report["outputs"] == expected, report
    assert [r["source_revision"] for r in report["outputs"]["items"]] == [
        9223372036854775807, 9007199254740993,
    ], report
    same = subprocess.run(command, cwd=root, capture_output=True, timeout=10)
    assert same.returncode == 1 and json.loads(same.stdout) == {"state": "rejected", "code": "conflict"}
    assert workspace.read_bytes() == data
    for name in ("new-open-items", "evaluated-worker-handoff"):
        shutil.copytree(staged / name, root / name)
    edited_input = root / "evaluated-worker-handoff" / "job.json"
    edited_job = json.loads(edited_input.read_bytes())
    edited_job["input"]["now"][0]["source_revision"] -= 1
    edited_input.write_text(json.dumps(edited_job), encoding="utf-8")
    forbidden = root / "not-exported.json"
    changed = subprocess.run([*command, "--examples", root, "--out", forbidden], cwd=root,
                             capture_output=True, timeout=10)
    assert changed.returncode == 1 and json.loads(changed.stdout) == {"state": "rejected", "code": "conflict"}
    assert not forbidden.exists()
    print(json.dumps({"state": "bridge_verified", "count": 2, "exact_revisions": 2,
                      "workspace_plan_hash": report["plan_hash"], "overwrite_refused": True, "changed_task_refused": True}, sort_keys=True))
