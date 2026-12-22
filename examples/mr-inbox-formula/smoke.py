"""Preview the exact linked MR and abstain before any external action."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent
original = json.loads((here / "input.json").read_bytes())

with tempfile.TemporaryDirectory(prefix="atomloom-inbox-formula-") as tmp:
    path = Path(tmp) / "request.json"

    def run(value, deny=False):
        path.write_text(json.dumps(value), encoding="utf-8")
        p = subprocess.run([cli,"run-text",here/"flow.loom","--input",path],capture_output=True,timeout=20)
        if deny:
            assert p.returncode == 1 and not p.stdout, p
            assert json.loads(p.stderr)["code"]
            return
        assert p.returncode == 0 and not p.stderr, p.stderr
        return json.loads(p.stdout)

    assert run(original) == {"review":{"decision":"eligible","reason":"rule_matched"}}
    assert run(dict(original, current=dict(original["current"], head="2"*40))) == {
        "review":{"decision":"manual","reason":"head_not_current"}}
    assert run(dict(original, prior=dict(original["prior"], state="applied"))) == {
        "review":{"decision":"deny","reason":"already_applied"}}
    run(dict(original, resolved_project_path="other/project"), deny=True)
    run(dict(original, links=[]), deny=True)
    run(dict(original, links=original["links"]+["https://git.example.invalid/team/demo/-/merge_requests/3"]),deny=True)
    run(dict(original,links=["https://foreign.example.invalid/team/demo/-/merge_requests/2"]),deny=True)

print("Inbox formula: exact verified link gates policy, ambiguous and foreign links abstain, no approval operation.")
