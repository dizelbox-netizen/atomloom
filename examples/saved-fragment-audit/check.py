"""Validate the authored saved-fragment signals with no network or input bodies."""
import json
from pathlib import Path
from subprocess import run
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
CLI = Path(sys.argv[1]).resolve(strict=True)
FLOW = HERE / "flow.loom"


def call(*args, refused=False):
    p = run([CLI, *args], capture_output=True, timeout=10)
    if refused:
        assert p.returncode != 0 and not p.stdout
        assert json.loads(p.stderr)["code"] in {"invalid_input", "limit", "policy_denied", "conflict"}
        return
    assert p.returncode == 0 and not p.stderr, p.stderr
    return p.stdout


sample = json.loads((HERE / "input.json").read_bytes())
want = json.loads((HERE / "expected.json").read_bytes())
assert [item["length_matches"] for item in want["lengths"]] == [True, False, True, True]
assert want["declared_internal_gaps"] == [{"start":18,"end":20,"duration":2}]
assert want["declared_overlaps"] == {"pair_count":1,"truncated":False,
    "witnesses":[{"left_id":"saved-a","right_id":"saved-b","start":13,"end":14}]}

with TemporaryDirectory(prefix="atomloom-fragment-audit-") as td:
    tmp = Path(td)
    portable, inputs = tmp/"flow.json", tmp/"input.json"
    portable.write_bytes(call("compile-text", FLOW))
    assert json.loads(call("contract-text", FLOW)) == json.loads(call("contract", portable))

    def both(rows, refused=False):
        inputs.write_text(json.dumps({"fragments":rows}),encoding="utf-8")
        a = call("run-text", FLOW, "--input", inputs, refused=refused)
        b = call("run", portable, "--input", inputs, refused=refused)
        assert a == b
        return None if refused else json.loads(a)

    rows = sample["fragments"]
    assert both(rows) == want
    assert both(rows[:1])["declared_internal_gaps"] == []
    assert both(rows[2:])["declared_overlaps"]["pair_count"] == 0
    assert both([])["lengths"] == []
    both(rows + rows[:1], refused=True)
    both(rows[:3] + [{**rows[3], "supplied_bytes":-1}], refused=True)
    both(rows[:3] + [{**rows[3], "values":["bytes */30"]}], refused=True)
    both(rows[:3] + [{**rows[3], "values":["bytes 9223372036854775807-9223372036854775807/*"]}], refused=True)
    both([{"id":f"cap-{i}","values":["bytes 0-0/*"],"supplied_bytes":1} for i in range(9)], refused=True)
print("Saved fragment audit: exact length match flags, internal gap, overlap, and fail-closed limits.")
