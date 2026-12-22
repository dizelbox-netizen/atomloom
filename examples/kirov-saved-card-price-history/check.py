"""Offline peer checks over three explicit state handoffs."""
from copy import deepcopy
import json
from pathlib import Path
import subprocess
import runpy
import sys
import tempfile


ROOT = Path(__file__).resolve().parent
CLI = Path(sys.argv[1]).resolve()
STOCK = Path(sys.argv[2])
FLOW, PORTABLE = ROOT / "flow.loom", ROOT / "flow.loom.json"
A, B = "m2bomber:999980061", "mirkvartir:999980062"


def run(*args, refuse=False):
    p = subprocess.run([CLI, *args], capture_output=True, timeout=10, check=False)
    if refuse:
        assert p.returncode != 0 and not p.stdout, p
        code = json.loads(p.stderr)["code"]
        assert code in {"invalid_input", "assertion_failed", "conflict", "limit"}, p
        return code
    assert p.returncode == 0 and not p.stderr, p
    return p.stdout


def load(name):
    return json.loads((ROOT / name).read_bytes())


assert runpy.run_path(str(ROOT / "emit.py"))["build"](json.loads(STOCK.read_bytes())["formula"]) == FLOW.read_text()
assert run("compile-text", FLOW) == PORTABLE.read_bytes()
assert load("workspace.json")["formula"] == FLOW.read_text()
assert load("workspace.json")["inputs"] == (ROOT / "capture-1.json").read_text()
plan = json.loads(run("check-workspace", ROOT / "workspace.json"))["plan_hash"]
assert run("run-workspace", ROOT / "workspace.json", "--expect-plan", plan) == run(
    "run-text", FLOW, "--input", ROOT / "capture-1.json"
)

with tempfile.TemporaryDirectory(prefix="atomloom-price-history-") as temp:
    path = Path(temp) / "capture.json"

    def apply(inputs, refuse=False):
        path.write_text(json.dumps(inputs), encoding="utf-8")
        text = run("run-text", FLOW, "--input", path, refuse=refuse)
        assert text == run("run", PORTABLE, "--input", path, refuse=refuse)
        return text if refuse else json.loads(text)

    def point(at, price):
        return {"at": at, "price_rub": price}

    first = apply(load("capture-1.json"))
    second_input = dict(load("capture-2.json"), state=first["next_state"])
    second = apply(second_input)
    third_input = dict(load("capture-3.json"), state=second["next_state"])
    third = apply(third_input)
    assert [r["next_state"]["captured_at"] for r in (first, second, third)] == [100, 200, 300]
    assert first["next_history"] == {A: [point(100, 3600001)], B: [point(100, 2890001)]}
    want_history = {A: [point(100, 3600001), point(200, 3580001)], B: [point(100, 2890001)]}
    for result in (second, third):
        assert result["next_history"] == want_history == result["next_state"]["price_history"]
        assert result["next_snapshot"] == result["next_state"]["snapshot"]
        assert len(result["next_snapshot"]) == 2
        assert result["coverage"] == "partial_saved_cards"
    assert [x["id"] for x in second["unobserved"]] == [B]
    assert second["price_changes"] == [
        {"id": A, "source": "m2bomber", "before_price_rub": 3600001, "after_price_rub": 3580001},
    ]
    assert third["unobserved"] == third["price_changes"] == []
    assert "sold" not in json.dumps([first, second, third])
    assert apply(dict(third_input, captured_at=200), refuse=True) == "invalid_input"
    assert apply(dict(third_input, captured_at=199), refuse=True) == "invalid_input"

    outside_input = deepcopy(third_input)
    b_html = outside_input["cards"][1]["html"]
    changed = b_html.replace("58.300", "60.300").replace("2890001", "2890002")
    if changed == b_html or "60.300" not in changed:
        # Canonical synthetic fixture stores numeric coordinates (e.g. 58.3).
        changed = b_html.replace("58.3", "60.3").replace("2890001", "2890002")
    assert changed != b_html and "60.3" in changed
    outside_input["cards"][1]["html"] = changed
    outside = apply(outside_input)
    assert outside["card_outcomes"][1] == {"id": B, "source": "mirkvartir", "state": "observed"}
    assert [x["id"] for x in outside["unobserved"]] == [B]
    assert outside["next_history"] == want_history

    def bad_state(mutate):
        candidate = deepcopy(third_input)
        mutate(candidate["state"])
        return apply(candidate, refuse=True)

    bad_state(lambda s: s.update(unexpected=True))
    bad_state(lambda s: s.update(captured_at=-1))
    bad_state(lambda s: s["price_history"].pop(B))
    bad_state(lambda s: s["price_history"].update({B: []}))
    bad_state(lambda s: s["price_history"].update({"m2bomber:123": [point(100, 1)]}))
    bad_state(lambda s: s["price_history"].update({A: [point(100, 3600001), point(100, 3580001)]}))
    bad_state(lambda s: s["price_history"].update({A: [point(200, 3600001), point(100, 3580001)]}))
    bad_state(lambda s: s["price_history"].update({A: [point(201, 3580001)]}))
    bad_state(lambda s: s["price_history"].update({A: [point(100, 0), point(200, 3580001)]}))
    bad_state(lambda s: s["price_history"].update({A: [dict(point(200, 3580001), extra=True)]}))
    bad_state(lambda s: s["price_history"].update({A: [point(200, 3580002)]}))
    bad_state(lambda s: s["price_history"].update({A: [point(i, 3580001) for i in range(1, 26)]}))
    bad_state(lambda s: s["snapshot"][0].update(lat_e6=61000000))

    # A full series drops only its oldest point when an actual price changes.
    full = deepcopy(third_input)
    full["cards"][0] = load("capture-1.json")["cards"][0]
    full["state"]["price_history"][A] = [point(i, 3580001 - (24 - i)) for i in range(1, 25)]
    updated = apply(full)["next_history"][A]
    assert len(updated) == 24 and updated[0]["at"] == 2
    assert updated[-1] == point(300, 3600001)

print("Price history: 3 explicit handoffs; A two points, B one; no false drop/point; guarded states; all CLI formats agree.")
