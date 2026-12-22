"""Verify cross-listing isolation, exact replayed state and normal CLI parity."""
from copy import deepcopy
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import xml.etree.ElementTree as ET

ROOT = Path(__file__).resolve().parent
CLI = Path(sys.argv[1]).resolve()
HISTORY = Path(sys.argv[2]).resolve()
NS = {"s": "http://www.w3.org/2000/svg"}
A = "m2bomber:999980061"
B = "mirkvartir:999980062"
HIGH = 9223372036854775807


def run(*args, refuse=False):
    out = subprocess.run([CLI, *args], capture_output=True, timeout=10, check=False)
    if refuse:
        assert out.returncode != 0 and not out.stdout, out
        assert b"other-series-not-output" not in out.stderr, out
        code = json.loads(out.stderr)["code"]
        assert code in {"invalid_input", "conflict"}, out
        return code
    assert out.returncode == 0 and not out.stderr, out
    return out.stdout


assert subprocess.check_output(
    [sys.executable, "-I", "-B", ROOT / "make-input.py", CLI, HISTORY], timeout=15
) == (ROOT / "input.json").read_bytes()
assert run("compile-text", ROOT / "flow.loom") == (ROOT / "flow.loom.json").read_bytes()
sample = json.loads((ROOT / "input.json").read_bytes())
workspace = json.loads((ROOT / "workspace.json").read_bytes())
assert workspace["formula"] == (ROOT / "flow.loom").read_text()
assert workspace["inputs"] == (ROOT / "input.json").read_text()
plan = json.loads(run("check-workspace", ROOT / "workspace.json"))["plan_hash"]
assert run("run-workspace", ROOT / "workspace.json", "--expect-plan", plan) == run(
    "run-text", ROOT / "flow.loom", "--input", ROOT / "input.json"
)

with tempfile.TemporaryDirectory(prefix="atomloom-selected-chart-check-") as temp:
    path = Path(temp) / "sample.json"

    def apply(project, refuse=False):
        path.write_text(json.dumps(project), encoding="utf-8")
        one = run("run-text", ROOT / "flow.loom", "--input", path, refuse=refuse)
        two = run("run", ROOT / "flow.loom.json", "--input", path, refuse=refuse)
        assert one == two
        return one if refuse else json.loads(one)

    def expect(doc, listing, exact_points):
        assert set(doc) == {"points", "svg"}
        assert doc["points"] == exact_points
        tree = ET.fromstring(doc["svg"])
        assert tree.findtext("s:title", namespaces=NS).endswith(listing)
        assert len(tree.findall(".//s:circle", NS)) == len(exact_points)
        assert not any(s in doc["svg"] for s in ("other-series-not-output", "Учебная", "https://"))
        return tree

    own_points = [{"at": 100, "price_rub": 3600001}, {"at": 200, "price_rub": 3580001}]
    other_points = [{"at": 100, "price_rub": 2890001}]
    chart_a = apply(sample)
    expect(chart_a, A, own_points)
    assert B not in chart_a["svg"] and str(other_points[0]["price_rub"]) not in chart_a["svg"]
    chart_b = apply(dict(sample, listing_id=B))
    tree = expect(chart_b, B, other_points)
    only = tree.find(".//s:circle", NS)
    assert (only.get("cx"), only.get("cy")) == ("379", "163")
    assert A not in chart_b["svg"] and "3600001" not in chart_b["svg"]

    # The two providers can assign the same number to unrelated houses.
    # Construct the collision at the actual local capture boundary.
    first_capture = json.loads((HISTORY / "capture-1.json").read_bytes())
    number = A.split(":")[1]
    alien_number = B.split(":")[1]
    collision = "mirkvartir:" + number
    target, = [card for card in first_capture["cards"] if card["source"] == "mirkvartir"]
    for field in ("id", "url", "html"):
        assert alien_number in target[field]
        target[field] = target[field].replace(alien_number, number)
    path.write_text(json.dumps(first_capture), encoding="utf-8")
    initial = json.loads(run("run-text", HISTORY / "flow.loom", "--input", path))
    second_capture = json.loads((HISTORY / "capture-2.json").read_bytes())
    second_capture["state"] = initial["next_state"]
    path.write_text(json.dumps(second_capture), encoding="utf-8")
    updated = json.loads(run("run-text", HISTORY / "flow.loom", "--input", path))["next_state"]
    assert updated["price_history"] == {A: own_points, collision: other_points}
    ca = apply({"state": updated, "listing_id": A})
    cb = apply({"state": updated, "listing_id": collision})
    expect(ca, A, own_points)
    expect(cb, collision, other_points)
    assert collision not in ca["svg"] and "2890001" not in ca["svg"]
    assert A not in cb["svg"] and "3580001" not in cb["svg"]
    assert apply({"state": updated, "listing_id": number}, refuse=True) == "invalid_input"

    bad_id = "m2bomber:999999999"
    assert apply(dict(sample, listing_id=bad_id), refuse=True) == "invalid_input"
    assert apply(dict(sample, listing_id="m2bomber:not-a-number"), refuse=True) == "invalid_input"
    assert apply({"listing_id": A, "state": {"captured_at": 0, "price_history": {}}}, refuse=True)

    def run_mutated(points, refuse=True, stamp=200):
        altered = deepcopy(sample)
        altered["state"]["captured_at"] = stamp
        altered["state"]["price_history"][A] = points
        altered["state"]["price_history"][B] = [{"at": 123, "price_rub": "other-series-not-output"}]
        altered["state"]["snapshot"] = [{"title": "other-series-not-output"}]
        return apply(altered, refuse=refuse)

    run_mutated([])
    run_mutated([{"at": 2, "price_rub": 7}, {"at": 1, "price_rub": 8}])
    run_mutated([{"at": 2, "price_rub": 7}, {"at": 2, "price_rub": 8}])
    run_mutated([{"at": 0, "price_rub": 7}])
    run_mutated([{"at": 201, "price_rub": 7}])
    run_mutated([{"at": 1, "price_rub": 0}])
    run_mutated([{"at": 1, "price_rub": "6"}])
    run_mutated([{"at": 1}])
    run_mutated([{"at": i, "price_rub": 7} for i in range(1, 26)])
    huge = [{"at": HIGH, "price_rub": HIGH}]
    result = run_mutated([dict(huge[0], hidden="other-series-not-output")], refuse=False, stamp=HIGH)
    expect(result, A, huge)
    assert str(HIGH) in result["svg"]

print("Selected housing price chart: real synthetic handoff, same-number sources isolated, strict selected series, and text/portable/Workspace parity.")
